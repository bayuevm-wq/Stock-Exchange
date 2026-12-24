package simulation

import (
	crand "crypto/rand"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

// botSymbol: order dilacak per bot dan per saham, supaya pembatalan di satu
// saham tidak melupakan order saham lain.
type botSymbol struct {
	userID int64
	symbol string
}

// Harga awal dalam sen.
var startPrices = map[string]int64{
	"AAPL": 17500,
	"MSFT": 41500,
	"GOOG": 17000,
	"AMZN": 18000,
	"TSLA": 17500,
}

// Indeks botUsers.
const (
	botMaker = iota // market maker: satu akun untuk bid dan ask
	botNoise
	botTrend
	botShock
	botCount
)

// Modal awal tiap bot: uang, dan saham untuk semua simbol.
const (
	botCashCents = 100_000_000_000 // $1 miliar
	botShares    = 10_000_000      // lembar per saham
)

// referenceMoveDivisor membatasi perubahan harga acuan per langkah:
// 1/200 = 0,5%, paling sedikit 1 sen supaya saham murah tidak macet.
const referenceMoveDivisor = 200

// pullDivisor mengatur tarikan harga acuan ke harga awal. Tiap langkah market
// maker, harga acuan bergeser (1 - acuan/awal) / pullDivisor dari harganya:
// hampir tidak terasa di dekat harga awal, makin kuat makin jauh. Tanpa ini
// harga acuan bergerak acak tanpa batas.
const pullDivisor = 5000

const (
	makerLevels = 8 // level per sisi milik market maker

	// Jarak antarlevel, dalam per sepuluh ribu dari harga acuan.
	minLevelGap = 1
	maxLevelGap = 4
	trendOffset = 3
)

// minPriceCents adalah harga terendah yang boleh dipasang bot.
const minPriceCents = 1

func startPrice(symbol string) int64 {
	if price, ok := startPrices[symbol]; ok {
		return price
	}
	return 10000
}

// quote mengembalikan harga bid dan ask di sekitar harga acuan. offset minimal
// 1 sen, jadi bid selalu di bawah ask.
func quote(reference, offset int64) (bid, ask int64) {
	offset = max(offset, 1)
	return max(reference-offset, minPriceCents), reference + offset
}

// proportion adalah perTenThousand/10.000 dari harga, paling sedikit 1 sen.
func proportion(priceCents, perTenThousand int64) int64 {
	return max(priceCents*perTenThousand/10_000, 1)
}

// between mengembalikan bilangan acak low..high, termasuk keduanya.
func (s *Simulator) between(low, high int64) int64 {
	return low + s.intN(high-low+1)
}

// ladder mengembalikan harga bid dan ask di makerLevels level berbeda, dari
// yang terdekat dengan harga acuan. Bid berhenti di 1 sen, jadi saham yang
// sangat murah punya level bid lebih sedikit.
func (s *Simulator) ladder(reference int64) (bids, asks []int64) {
	var offset int64
	for range makerLevels {
		offset += proportion(reference, s.between(minLevelGap, maxLevelGap))
		bid, ask := quote(reference, offset)
		asks = append(asks, ask)
		if len(bids) == 0 || bid < bids[len(bids)-1] {
			bids = append(bids, bid)
		}
	}
	return bids, asks
}

type Simulator struct {
	coordinator *matching.EngineCoordinator
	portfolio   *risk.PortfolioManager
	symbols     []string
	running     bool
	wg          sync.WaitGroup
	stopChan    chan struct{}

	// Pre-registered bot users
	botUsers []*model.User

	// Order tracking for cancellations
	botOrders map[botSymbol][]string // order yang mungkin masih menunggu di book
	orderMu   sync.Mutex

	rejected atomic.Int64 // order bot yang ditolak selain karena tidak ada ask

	// Harga acuan bot per saham. Sengaja tidak diambil dari order book, supaya
	// order pengguna tidak bisa menggeser harga bot.
	reference map[string]int64
	pullRest  map[string]int64 // sisa tarikan yang belum genap 1 sen
	refMu     sync.Mutex

	// Paused true menghentikan order bot sementara. Diisi sebelum Start.
	Paused func() bool

	// intN mengembalikan bilangan acak 0..n-1. Tes menggantinya dengan sumber
	// ber-seed; bawaannya aman dipanggil dari banyak goroutine.
	intN func(n int64) int64
}

func NewSimulator(coord *matching.EngineCoordinator, pm *risk.PortfolioManager, symbols []string) *Simulator {
	sim := &Simulator{
		coordinator: coord,
		portfolio:   pm,
		symbols:     symbols,
		stopChan:    make(chan struct{}),
		reference:   make(map[string]int64),
		pullRest:    make(map[string]int64),
		intN:        rand.Int64N,
		botOrders:   make(map[botSymbol][]string),
	}

	// Bot mengikuti aturan risiko yang sama, jadi perlu modal uang dan saham.
	for _, user := range Bots() {
		bot := &user
		pm.AddUser(bot)
		for _, symbol := range symbols {
			pm.GrantShares(bot.ID, symbol, botShares, botShares*startPrice(symbol))
		}
		sim.botUsers = append(sim.botUsers, bot)
	}

	return sim
}

// Bots adalah akun bot, dengan ID tetap di bawah ID pengguna.
func Bots() []model.User {
	bots := make([]model.User, botCount)
	for i := range bots {
		bots[i] = model.User{
			ID:           int64(200 + i),
			Username:     fmt.Sprintf("sim_bot_%d", i),
			BalanceCents: botCashCents,
			IsBot:        true,
		}
	}
	return bots
}

// SetReference memulai harga acuan sebuah saham dari harga terakhir tersimpan,
// supaya nilai portofolio tidak meloncat sesudah menyala ulang. Dipanggil sebelum
// Start.
func (s *Simulator) SetReference(symbol string, priceCents int64) {
	s.refMu.Lock()
	defer s.refMu.Unlock()
	s.reference[symbol] = priceCents
}

func (s *Simulator) paused() bool { return s.Paused != nil && s.Paused() }

func (s *Simulator) Start() {
	s.running = true
	s.stopChan = make(chan struct{})

	// Initialize market order book depth with starting orders
	s.seedInitialLiquidity()

	// Start bot loops
	for _, symbol := range s.symbols {
		s.wg.Add(3)
		go s.runMarketMakerBot(symbol)
		go s.runNoiseTraderBot(symbol)
		go s.runTrendFollowerBot(symbol)
	}

	s.wg.Add(1)
	go s.runShockGenerator()
}

func (s *Simulator) Stop() {
	if !s.running {
		return
	}
	s.running = false
	close(s.stopChan)
	s.wg.Wait()
}

func (s *Simulator) seedInitialLiquidity() {
	for _, symbol := range s.symbols {
		price := s.referencePrice(symbol)
		bot := s.botUsers[botMaker].ID

		// Dilacak, supaya langkah market maker pertama membersihkannya.
		s.placeLadder(bot, symbol, price, 100, 999)
	}
}

// place mengirim satu order bot. Harga 0 berarti order MARKET.
func (s *Simulator) place(orderID string, userID int64, symbol string, side model.Side, priceCents, qty int64) {
	orderType := model.OrderTypeLimit
	if priceCents == 0 {
		orderType = model.OrderTypeMarket
	}
	_, err := s.coordinator.PlaceOrder(&model.Order{ID: orderID, UserID: userID, Symbol: symbol,
		Side: side, Type: orderType, PriceCents: priceCents, Quantity: qty})
	// Tidak ada ask sesaat sesudah guncangan itu wajar; penolakan lain tidak.
	if err != nil && !errors.Is(err, risk.ErrNoLiquidity) && s.rejected.Add(1) == 1 {
		log.Printf("[MARKET SIMULATOR] order bot %d di %s ditolak: %v", userID, symbol, err)
	}
}

// placeTracked memasang order LIMIT yang akan dibatalkan di langkah berikutnya.
func (s *Simulator) placeTracked(userID int64, symbol string, side model.Side, priceCents, qty int64) {
	orderID := crand.Text()
	s.trackOrder(userID, symbol, orderID)
	s.place(orderID, userID, symbol, side, priceCents, qty)
}

func (s *Simulator) trackOrder(userID int64, symbol, orderID string) {
	s.orderMu.Lock()
	defer s.orderMu.Unlock()
	key := botSymbol{userID, symbol}
	s.botOrders[key] = append(s.botOrders[key], orderID)
}

func (s *Simulator) clearBotOrders(userID int64, symbol string) {
	s.orderMu.Lock()
	key := botSymbol{userID, symbol}
	orders := s.botOrders[key]
	delete(s.botOrders, key)
	s.orderMu.Unlock()

	for _, orderID := range orders {
		s.coordinator.CancelOrder(symbol, orderID, userID)
	}
}

// placeLadder memasang order beli dan jual di semua level sekitar harga acuan.
func (s *Simulator) placeLadder(userID int64, symbol string, reference, minQty, maxQty int64) {
	bids, asks := s.ladder(reference)
	for _, price := range bids {
		s.placeTracked(userID, symbol, model.SideBuy, price, s.between(minQty, maxQty))
	}
	for _, price := range asks {
		s.placeTracked(userID, symbol, model.SideSell, price, s.between(minQty, maxQty))
	}
}

// referencePrice mengembalikan harga acuan saat ini.
func (s *Simulator) referencePrice(symbol string) int64 {
	s.refMu.Lock()
	defer s.refMu.Unlock()
	if price, ok := s.reference[symbol]; ok {
		return price
	}
	return startPrice(symbol)
}

// advanceReference mendekatkan harga acuan ke harga transaksi terakhir, paling
// banyak maxReferenceMove per langkah.
func (s *Simulator) advanceReference(symbol string) int64 {
	price := s.referencePrice(symbol)
	if last := s.coordinator.LastTradePrice(symbol); last > 0 {
		limit := max(price/referenceMoveDivisor, 1)
		price = max(price+max(-limit, min(limit, last-price)), minPriceCents)
	}
	s.refMu.Lock()
	defer s.refMu.Unlock()
	s.reference[symbol] = price
	return price
}

// pullTowardStart menarik harga acuan sedikit ke harga awal. Pecahan sen
// dikumpulkan sampai genap, supaya tarikan kecil tidak hilang dibulatkan.
func (s *Simulator) pullTowardStart(symbol string, price int64) int64 {
	start := startPrice(symbol)
	s.refMu.Lock()
	defer s.refMu.Unlock()
	pull := s.pullRest[symbol] + price*(start-price)
	unit := start * pullDivisor
	s.pullRest[symbol] = pull % unit
	price = max(price+pull/unit, minPriceCents)
	s.reference[symbol] = price
	return price
}

func (s *Simulator) runMarketMakerBot(symbol string) {
	defer s.wg.Done()

	ticker := time.NewTicker(800 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			s.marketMakerStep(symbol)
		}
	}
}

// marketMakerStep mengganti order market maker di satu saham. Bid selalu di
// bawah harga acuan dan ask di atasnya, jadi satu akun tidak bertemu sendiri.
func (s *Simulator) marketMakerStep(symbol string) {
	if s.paused() {
		return
	}
	bot := s.botUsers[botMaker].ID

	// Cancel old MM orders
	s.clearBotOrders(bot, symbol)

	midPrice := s.pullTowardStart(symbol, s.advanceReference(symbol))

	// Place new layered bids/asks around the reference price
	s.placeLadder(bot, symbol, midPrice, 10, 209)
}

func (s *Simulator) runNoiseTraderBot(symbol string) {
	defer s.wg.Done()

	ticker := time.NewTicker(300 * time.Millisecond) // high frequency random execution
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			s.noiseStep(symbol)
		}
	}
}

func (s *Simulator) noiseStep(symbol string) {
	if s.paused() {
		return
	}
	// Execute a random market buy or sell order
	side := model.SideBuy
	if s.intN(2) == 0 {
		side = model.SideSell
	}
	s.place(crand.Text(), s.botUsers[botNoise].ID, symbol, side, 0, s.between(1, 50))
}

func (s *Simulator) runTrendFollowerBot(symbol string) {
	defer s.wg.Done()

	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

	var prevPrice int64

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			s.trendStep(symbol, &prevPrice)
		}
	}
}

// trendStep mengikuti perubahan harga sejak langkah sebelumnya.
func (s *Simulator) trendStep(symbol string, prevPrice *int64) {
	if s.paused() {
		return
	}
	bot := s.botUsers[botTrend]

	// Batalkan sisa order langkah sebelumnya.
	s.clearBotOrders(bot.ID, symbol)

	midPrice := s.referencePrice(symbol)
	if *prevPrice == 0 {
		*prevPrice = midPrice
		return
	}

	// Follow the price change
	priceDiff := midPrice - *prevPrice
	*prevPrice = midPrice

	if priceDiff == 0 {
		return
	}

	qty := s.between(50, 199)
	bidPrice, askPrice := quote(midPrice, proportion(midPrice, trendOffset))
	side := model.SideBuy
	price := askPrice // aggressive buy limit
	if priceDiff < 0 {
		side = model.SideSell
		price = bidPrice // aggressive sell limit
	}

	s.placeTracked(bot.ID, symbol, side, price, qty)
}

func (s *Simulator) runShockGenerator() {
	defer s.wg.Done()

	ticker := time.NewTicker(15 * time.Second) // Check for shocks periodically
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			symbol, side, ok := s.rollShock()
			if !ok {
				continue
			}

			fmt.Printf("[MARKET SIMULATOR] Triggering market shock: %s for %s\n", side, symbol)

			// Place a series of massive market orders to trigger panic/rally
			for i := 0; i < 5; i++ {
				s.shockStep(symbol, side)
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
}

// rollShock memutuskan apakah ada guncangan kali ini, di saham dan arah mana.
func (s *Simulator) rollShock() (string, model.Side, bool) {
	// 15% chance to trigger a shock
	if s.intN(100) >= 15 {
		return "", "", false
	}
	// Pick a random symbol
	symbol := s.symbols[s.intN(int64(len(s.symbols)))]
	if s.intN(2) == 0 {
		return symbol, model.SideBuy, true
	}
	return symbol, model.SideSell, true
}

func (s *Simulator) shockStep(symbol string, side model.Side) {
	if s.paused() {
		return
	}
	s.place(crand.Text(), s.botUsers[botShock].ID, symbol, side, 0, s.between(500, 1999))
}
