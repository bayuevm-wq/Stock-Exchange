// Package risk menyimpan saldo, posisi, dan kuncian dana serta saham.
//
// Setiap order aktif punya satu kuncian: order beli mengunci dana sebesar batas
// harganya kali sisa lembar, order jual mengunci sisa lembarnya. Pemeriksaan dan
// penguncian terjadi di bawah satu lock, dan engine memanggilnya langsung, jadi
// saldo sudah final saat order dibalas.
package risk

import (
	"errors"
	"fmt"
	"math/bits"
	"sort"
	"sync"

	"github.com/antigravity/exchange/internal/model"
)

var (
	ErrInsufficientBalance  = errors.New("insufficient cash balance for buy order")
	ErrInsufficientPosition = errors.New("insufficient position quantity for sell order")
	ErrOrderExceedsLimit    = errors.New("order quantity exceeds maximum allowed limit")
	ErrInvalidOrderPrice    = errors.New("order price must be between $0.01 and $1,000,000.00")
	ErrInvalidQuantity      = errors.New("order quantity must be at least 1 share")
	ErrInvalidSide          = errors.New("side must be BUY or SELL")
	ErrInvalidType          = errors.New("type must be LIMIT, MARKET, or STOP")
	ErrMarketPrice          = errors.New("market order must not carry a price; price_cents must be 0")
	ErrNoLiquidity          = errors.New("cannot place market buy order; no ask liquidity available")
	ErrUnknownUser          = errors.New("user not found")
	ErrReservation          = errors.New("order reservation is missing or already exists")
)

// Batas order. Hasil kali keduanya (1e14 sen) jauh di bawah batas int64.
const (
	MaxOrderQuantity = 1_000_000   // lembar per order
	MaxPriceCents    = 100_000_000 // $1.000.000
)

// ValidateOrder memeriksa bentuk order baru, tanpa melihat saldo.
func ValidateOrder(order *model.Order) error {
	if order.Side != model.SideBuy && order.Side != model.SideSell {
		return ErrInvalidSide
	}
	switch order.Type {
	case model.OrderTypeLimit, model.OrderTypeStop:
	case model.OrderTypeMarket:
		if order.PriceCents != 0 {
			return ErrMarketPrice
		}
	default:
		return ErrInvalidType
	}
	return ValidateAmounts(order.Type, order.Quantity, order.PriceCents, order.StopPriceCents)
}

// ValidateAmounts memeriksa jumlah dan harga sebuah order baru atau perubahan.
// Harga 0 berarti tidak diisi, dan hanya sah bila harganya memang tidak wajib.
func ValidateAmounts(orderType model.OrderType, quantity, priceCents, stopPriceCents int64) error {
	if quantity < 1 {
		return ErrInvalidQuantity
	}
	if quantity > MaxOrderQuantity {
		return ErrOrderExceedsLimit
	}
	valid := func(cents int64, required bool) bool {
		return (cents >= 1 && cents <= MaxPriceCents) || (cents == 0 && !required)
	}
	if !valid(priceCents, orderType == model.OrderTypeLimit) || !valid(stopPriceCents, orderType == model.OrderTypeStop) {
		return ErrInvalidOrderPrice
	}
	return nil
}

// capAbove adalah reference ditambah 5%, dibulatkan ke atas.
func capAbove(reference int64) int64 { return (reference*105 + 99) / 100 }

// buyLimit adalah harga per lembar tertinggi yang boleh dibayar order beli,
// sekaligus harga yang dananya dikunci.
func buyLimit(order *model.Order, bestAskCents int64) (int64, error) {
	switch {
	case order.PriceCents > 0: // LIMIT, atau STOP dengan harga limit
		return order.PriceCents, nil
	case order.Type == model.OrderTypeStop:
		return capAbove(order.StopPriceCents), nil
	case bestAskCents <= 0:
		return 0, ErrNoLiquidity
	default:
		return capAbove(bestAskCents), nil
	}
}

// releasedCost adalah bagian total biaya yang keluar saat sold dari held lembar
// dijual, dibulatkan ke bawah. Penjualan terakhir membawa seluruh sisanya.
// Hasil kali antaranya bisa melampaui int64, jadi dihitung 128 bit.
func releasedCost(costBasisCents, sold, held int64) int64 {
	if sold >= held {
		return costBasisCents
	}
	hi, lo := bits.Mul64(uint64(costBasisCents), uint64(sold))
	quotient, _ := bits.Div64(hi, lo, uint64(held))
	return int64(quotient)
}

type LeaderboardEntry struct {
	UserID              int64  `json:"user_id"`
	Username            string `json:"username"`
	BalanceCents        int64  `json:"balance_cents"`
	PortfolioValueCents int64  `json:"portfolio_value_cents"`
	TotalEquityCents    int64  `json:"total_equity_cents"`
	RealizedPnLCents    int64  `json:"realized_pnl_cents"`
	UnrealizedPnLCents  int64  `json:"unrealized_pnl_cents"`
}

// Account adalah keadaan satu pengguna pada satu saat.
type Account struct {
	BalanceCents     int64 // total, termasuk yang terkunci
	ReservedCents    int64
	TotalEquityCents int64
	Positions        []*model.Position
}

// reservation adalah kuncian milik satu order aktif.
type reservation struct {
	userID    int64
	symbol    string
	side      model.Side
	unitCents int64 // dana terkunci per lembar; hanya untuk beli
	quantity  int64 // sisa lembar yang masih terkunci
}

type PortfolioManager struct {
	users        map[int64]*model.User
	positions    map[int64]map[string]*model.Position
	lastPrices   map[string]int64
	reservations map[string]*reservation // ID order -> kuncian
	journal      model.Journal           // nil berarti tidak ada yang disimpan
	seq          int64                   // nomor urut antrean terakhir
	mu           sync.RWMutex
}

func NewPortfolioManager() *PortfolioManager {
	return &PortfolioManager{
		users:        make(map[int64]*model.User),
		positions:    make(map[int64]map[string]*model.Position),
		lastPrices:   make(map[string]int64),
		reservations: make(map[string]*reservation),
	}
}

func (pm *PortfolioManager) AddUser(user *model.User) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.users[user.ID] = user
	if _, exists := pm.positions[user.ID]; !exists {
		pm.positions[user.ID] = make(map[string]*model.Position)
	}
}

func (pm *PortfolioManager) GetUser(userID int64) (*model.User, bool) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	u, exists := pm.users[userID]
	if !exists {
		return nil, false
	}
	// Return a copy to avoid external concurrent writes
	copyUser := *u
	return &copyUser, true
}

// IsBot menandai pengguna buatan simulator.
func (pm *PortfolioManager) IsBot(userID int64) bool {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	u, exists := pm.users[userID]
	return exists && u.IsBot
}

// position mengembalikan posisi pengguna, membuatnya bila belum ada. Pemanggil
// memegang pm.mu dan sudah memastikan penggunanya ada.
func (pm *PortfolioManager) position(userID int64, symbol string) *model.Position {
	pos, exists := pm.positions[userID][symbol]
	if !exists {
		pos = &model.Position{UserID: userID, Symbol: symbol}
		pm.positions[userID][symbol] = pos
	}
	return pos
}

// GrantShares memberi modal saham di luar bursa. Ini bukan transaksi, jadi saldo
// dan harga terakhir tidak berubah.
func (pm *PortfolioManager) GrantShares(userID int64, symbol string, quantity, costCents int64) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if _, exists := pm.users[userID]; !exists {
		return
	}
	pos := pm.position(userID, symbol)
	pos.Quantity += quantity
	pos.CostBasisCents += costCents
}

// available memeriksa bahwa dana atau saham yang belum terkunci cukup untuk
// kuncian r. released adalah kuncian lama yang akan digantikan, bila ada.
// Pemanggil memegang pm.mu.
func (pm *PortfolioManager) available(r reservation, released reservation) error {
	user := pm.users[r.userID]
	if r.side == model.SideBuy {
		free := user.BalanceCents - user.ReservedCents + released.unitCents*released.quantity
		if need := r.unitCents * r.quantity; free < need {
			return fmt.Errorf("%w (has: %s, needs: %s)", ErrInsufficientBalance,
				model.FormatCents(free), model.FormatCents(need))
		}
		return nil
	}
	free := released.quantity
	if pos, exists := pm.positions[r.userID][r.symbol]; exists {
		free += pos.Quantity - pos.ReservedQuantity
	}
	if free < r.quantity {
		return fmt.Errorf("%w (has: %d, needs: %d)", ErrInsufficientPosition, free, r.quantity)
	}
	return nil
}

// lock menambah (atau, bila quantity negatif, mengurangi) angka terkunci milik
// kuncian r. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) lock(r *reservation, quantity int64) {
	if r.side == model.SideBuy {
		pm.users[r.userID].ReservedCents += r.unitCents * quantity
	} else {
		pm.position(r.userID, r.symbol).ReservedQuantity += quantity
	}
}

// Reserve memeriksa order baru lalu mengunci dana atau sahamnya sekaligus, dan
// mengisi order.LimitCents untuk order beli.
func (pm *PortfolioManager) Reserve(order *model.Order, bestAskCents int64) error {
	if err := ValidateOrder(order); err != nil {
		return err
	}
	r := reservation{userID: order.UserID, symbol: order.Symbol, side: order.Side, quantity: order.Quantity}
	if order.Side == model.SideBuy {
		limit, err := buyLimit(order, bestAskCents)
		if err != nil {
			return err
		}
		r.unitCents = limit
	}

	pm.mu.Lock()
	defer pm.mu.Unlock()
	if _, exists := pm.users[order.UserID]; !exists {
		return fmt.Errorf("%w: %d", ErrUnknownUser, order.UserID)
	}
	if _, exists := pm.reservations[order.ID]; exists {
		return ErrReservation
	}
	if err := pm.available(r, reservation{}); err != nil {
		return err
	}
	pm.lock(&r, r.quantity)
	pm.reservations[order.ID] = &r
	order.LimitCents = r.unitCents
	order.Seq = pm.nextSeq()
	var change model.Change
	state := *order
	state.Status = model.StatusPending
	pm.addOrder(&change, &state)
	pm.record(change)
	return nil
}

// Replace menukar kuncian sebuah order LIMIT dengan kuncian untuk harga dan
// jumlah barunya. Bila tidak cukup, kuncian lama tidak berubah.
// states, bila diberikan, adalah order lama (sudah dibatalkan) dan penggantinya.
// Pengganti diberi nomor urut baru, karena antre dari belakang.
func (pm *PortfolioManager) Replace(orderID string, priceCents, quantity int64, states ...*model.Order) error {
	if err := ValidateAmounts(model.OrderTypeLimit, quantity, priceCents, 0); err != nil {
		return err
	}

	pm.mu.Lock()
	defer pm.mu.Unlock()
	old, exists := pm.reservations[orderID]
	if !exists {
		return ErrReservation
	}
	next := *old
	next.quantity = quantity
	if next.side == model.SideBuy {
		next.unitCents = priceCents
	}
	if err := pm.available(next, *old); err != nil {
		return err
	}
	pm.lock(old, -old.quantity)
	pm.lock(&next, next.quantity)
	*old = next
	if len(states) == 2 {
		states[1].Seq = pm.nextSeq()
		var change model.Change
		pm.addOrder(&change, states[0])
		pm.addOrder(&change, states[1])
		pm.record(change)
	}
	return nil
}

// Release melepas sisa kuncian sebuah order. Aman dipanggil lebih dari sekali:
// kuncian hanya dilepas satu kali. state, bila diberikan, adalah keadaan akhir
// ordernya.
func (pm *PortfolioManager) Release(orderID string, state ...*model.Order) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if r, exists := pm.reservations[orderID]; exists {
		pm.lock(r, -r.quantity)
		delete(pm.reservations, orderID)
		var change model.Change
		for _, order := range state {
			pm.addOrder(&change, order)
		}
		pm.record(change)
	}
}

// consume melepas kuncian sebanyak lembar yang baru terisi. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) consume(orderID string, userID int64, side model.Side, quantity int64) {
	r, exists := pm.reservations[orderID]
	if !exists || r.userID != userID || r.side != side {
		return
	}
	quantity = min(quantity, r.quantity)
	pm.lock(r, -quantity)
	r.quantity -= quantity
	if r.quantity == 0 {
		delete(pm.reservations, orderID)
	}
}

func (pm *PortfolioManager) GetPortfolio(userID int64) (int64, []*model.Position, int64, error) {
	account, err := pm.GetAccount(userID)
	return account.BalanceCents, account.Positions, account.TotalEquityCents, err
}

// GetAccount membaca saldo, kuncian, dan posisi di bawah satu lock.
func (pm *PortfolioManager) GetAccount(userID int64) (Account, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	user, exists := pm.users[userID]
	if !exists {
		return Account{}, fmt.Errorf("%w: %d", ErrUnknownUser, userID)
	}

	account := Account{BalanceCents: user.BalanceCents, ReservedCents: user.ReservedCents,
		TotalEquityCents: user.BalanceCents}
	for _, pos := range pm.positions[userID] {
		// Hitung di salinan: hanya read lock yang dipegang.
		copyPos := *pos
		value := pm.marketValue(pos)
		copyPos.UnrealizedPnLCents = value - pos.CostBasisCents
		account.TotalEquityCents += value
		account.Positions = append(account.Positions, &copyPos)
	}
	return account, nil
}

// marketValue menilai posisi pada harga transaksi terakhir. Tanpa transaksi,
// nilainya sebesar biayanya. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) marketValue(pos *model.Position) int64 {
	if last, ok := pm.lastPrices[pos.Symbol]; ok {
		return pos.Quantity * last
	}
	return pos.CostBasisCents
}

// ProcessTradeUpdates menyelesaikan satu transaksi: kuncian kedua order dilepas
// sebanyak yang terisi, lalu saldo, posisi, biaya, dan harga terakhir diubah.
// Order beli yang terisi lebih murah dari batasnya mendapat selisihnya kembali,
// karena yang dilepas adalah batas harga dan yang dibayar harga transaksi.
// orders adalah keadaan maker dan taker sesudah transaksi ini.
func (pm *PortfolioManager) ProcessTradeUpdates(trade *model.Trade, orders ...*model.Order) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	pm.consume(trade.BuyerOrderID, trade.BuyerID, model.SideBuy, trade.Quantity)
	pm.consume(trade.SellerOrderID, trade.SellerID, model.SideSell, trade.Quantity)

	// Update last price
	pm.lastPrices[trade.Symbol] = trade.PriceCents
	tradeValue := trade.PriceCents * trade.Quantity

	// 1. Process Buyer
	if buyer, ok := pm.users[trade.BuyerID]; ok {
		buyer.BalanceCents -= tradeValue
		pos := pm.position(trade.BuyerID, trade.Symbol)
		pos.Quantity += trade.Quantity
		pos.CostBasisCents += tradeValue
	}

	// 2. Process Seller
	if seller, ok := pm.users[trade.SellerID]; ok {
		seller.BalanceCents += tradeValue
		if pos, exists := pm.positions[trade.SellerID][trade.Symbol]; exists {
			// Laba terealisasi = hasil jual dikurangi biaya yang keluar.
			released := releasedCost(pos.CostBasisCents, trade.Quantity, pos.Quantity)
			pos.RealizedPnLCents += tradeValue - released
			pos.CostBasisCents -= released
			pos.Quantity = max(pos.Quantity-trade.Quantity, 0)
		}
	}

	pm.recordTrade(trade, orders)
}

// recordTrade mencatat keadaan akhir kedua pihak. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) recordTrade(trade *model.Trade, orders []*model.Order) {
	if pm.journal == nil {
		return
	}
	pm.journal.SetPrice(trade.Symbol, trade.PriceCents)

	var change model.Change
	// Candle dicatat juga untuk transaksi antar-bot.
	if trade.Candle != nil {
		change.Candles = []model.Candlestick{*trade.Candle}
	}
	for _, userID := range []int64{trade.BuyerID, trade.SellerID} {
		if !pm.persisted(userID) {
			continue
		}
		change.Balances = append(change.Balances, model.Balance{UserID: userID, BalanceCents: pm.users[userID].BalanceCents})
		if pos, exists := pm.positions[userID][trade.Symbol]; exists {
			change.Positions = append(change.Positions, *pos)
		}
	}
	if len(change.Balances) > 0 {
		copyTrade := *trade
		change.Trade, change.TradeSeq = &copyTrade, pm.nextSeq()
	}
	for _, order := range orders {
		pm.addOrder(&change, order)
	}
	pm.record(change)
}

// GetLeaderboard calculates real-time equity (Balance + PortfolioValue) and returns rankings.
// Bot dan admin tidak ikut.
func (pm *PortfolioManager) GetLeaderboard() []LeaderboardEntry {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	entries := []LeaderboardEntry{}

	for id, u := range pm.users {
		if u.IsBot || u.IsAdmin {
			continue
		}
		var portfolioVal, unrealizedPnL, realizedPnL int64

		for _, pos := range pm.positions[id] {
			value := pm.marketValue(pos)
			portfolioVal += value
			unrealizedPnL += value - pos.CostBasisCents
			realizedPnL += pos.RealizedPnLCents
		}

		entries = append(entries, LeaderboardEntry{
			UserID:              u.ID,
			Username:            u.Username,
			BalanceCents:        u.BalanceCents,
			PortfolioValueCents: portfolioVal,
			TotalEquityCents:    u.BalanceCents + portfolioVal,
			RealizedPnLCents:    realizedPnL,
			UnrealizedPnLCents:  unrealizedPnL,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].TotalEquityCents > entries[j].TotalEquityCents
	})

	return entries
}
