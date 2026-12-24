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
)

// Batas order. Hasil kali keduanya (1e14 sen) jauh di bawah batas int64.
const (
	MaxOrderQuantity = 1_000_000   // lembar per order
	MaxPriceCents    = 100_000_000 // $1.000.000
)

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

type PortfolioManager struct {
	users      map[int64]*model.User
	positions  map[int64]map[string]*model.Position
	lastPrices map[string]int64
	mu         sync.RWMutex
}

func NewPortfolioManager() *PortfolioManager {
	return &PortfolioManager{
		users:      make(map[int64]*model.User),
		positions:  make(map[int64]map[string]*model.Position),
		lastPrices: make(map[string]int64),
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

func (pm *PortfolioManager) UpdateLastPrice(symbol string, priceCents int64) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.lastPrices[symbol] = priceCents
}

func (pm *PortfolioManager) GetPortfolio(userID int64) (int64, []*model.Position, int64, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	user, exists := pm.users[userID]
	if !exists {
		return 0, nil, 0, fmt.Errorf("user not found: %d", userID)
	}

	positionsMap, hasPos := pm.positions[userID]
	var positions []*model.Position
	portfolioVal := int64(0)

	if hasPos {
		for _, pos := range positionsMap {
			// Hitung di salinan: hanya read lock yang dipegang.
			copyPos := *pos
			value := pm.marketValue(pos)
			copyPos.UnrealizedPnLCents = value - pos.CostBasisCents
			portfolioVal += value
			positions = append(positions, &copyPos)
		}
	}

	totalEquity := user.BalanceCents + portfolioVal
	return user.BalanceCents, positions, totalEquity, nil
}

// marketValue menilai posisi pada harga transaksi terakhir. Tanpa transaksi,
// nilainya sebesar biayanya. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) marketValue(pos *model.Position) int64 {
	if last, ok := pm.lastPrices[pos.Symbol]; ok {
		return pos.Quantity * last
	}
	return pos.CostBasisCents
}

// PreTradeCheck validates that the user can place this order.
// For BUY limit orders, we check if they have enough balance: price * quantity.
// For SELL limit/market orders, we check if they have enough shares in their position.
func (pm *PortfolioManager) PreTradeCheck(order *model.Order, bestAskCents int64) error {
	if err := ValidateAmounts(order.Type, order.Quantity, order.PriceCents, order.StopPriceCents); err != nil {
		return err
	}

	pm.mu.RLock()
	defer pm.mu.RUnlock()

	user, exists := pm.users[order.UserID]
	if !exists {
		return fmt.Errorf("user not found: %d", order.UserID)
	}

	if order.Side == model.SideBuy {
		price := order.PriceCents
		if order.Type != model.OrderTypeLimit && price == 0 {
			// Market Buy requires estimated cash based on the best ask price
			price = bestAskCents
			if price <= 0 {
				return errors.New("cannot place market buy order; no ask liquidity available")
			}
		}
		requiredCash := price * order.Quantity

		if user.BalanceCents < requiredCash {
			return fmt.Errorf("%w (has: %s, needs: %s)", ErrInsufficientBalance,
				model.FormatCents(user.BalanceCents), model.FormatCents(requiredCash))
		}
	} else {
		// Sell Order checks positions
		userPositions, hasPos := pm.positions[order.UserID]
		if !hasPos {
			return ErrInsufficientPosition
		}

		pos, exists := userPositions[order.Symbol]
		if !exists || pos.Quantity < order.Quantity {
			hasQty := int64(0)
			if exists {
				hasQty = pos.Quantity
			}
			return fmt.Errorf("%w (has: %d, needs: %d)", ErrInsufficientPosition, hasQty, order.Quantity)
		}
	}

	return nil
}

// ProcessTradeUpdates updates balances, position quantities, cost basis, and realized PnL.
func (pm *PortfolioManager) ProcessTradeUpdates(trade *model.Trade) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	// Update last price
	pm.lastPrices[trade.Symbol] = trade.PriceCents
	tradeValue := trade.PriceCents * trade.Quantity

	// 1. Process Buyer
	buyer, hasBuyer := pm.users[trade.BuyerID]
	if hasBuyer {
		buyer.BalanceCents -= tradeValue

		buyerPosMap := pm.positions[trade.BuyerID]
		pos, exists := buyerPosMap[trade.Symbol]
		if !exists {
			pos = &model.Position{UserID: trade.BuyerID, Symbol: trade.Symbol}
			buyerPosMap[trade.Symbol] = pos
		}

		pos.Quantity += trade.Quantity
		pos.CostBasisCents += tradeValue
	}

	// 2. Process Seller
	seller, hasSeller := pm.users[trade.SellerID]
	if hasSeller {
		seller.BalanceCents += tradeValue

		sellerPosMap := pm.positions[trade.SellerID]
		pos, exists := sellerPosMap[trade.Symbol]
		if exists {
			// Laba terealisasi = hasil jual dikurangi biaya yang keluar.
			released := releasedCost(pos.CostBasisCents, trade.Quantity, pos.Quantity)
			pos.RealizedPnLCents += tradeValue - released
			pos.CostBasisCents -= released
			pos.Quantity = max(pos.Quantity-trade.Quantity, 0)
		}
	}
}

// GetLeaderboard calculates real-time equity (Balance + PortfolioValue) and returns rankings.
func (pm *PortfolioManager) GetLeaderboard() []LeaderboardEntry {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	var entries []LeaderboardEntry

	for id, u := range pm.users {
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
