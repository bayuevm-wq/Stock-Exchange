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

// between mengembalikan bilangan acak low..high, termasuk keduanya.
func between(low, high int64) int64 {
	return low + rand.Int64N(high-low+1)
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
	refMu     sync.Mutex
}

func NewSimulator(coord *matching.EngineCoordinator, pm *risk.PortfolioManager, symbols []string) *Simulator {
	sim := &Simulator{
		coordinator: coord,
		portfolio:   pm,
		symbols:     symbols,
		stopChan:    make(chan struct{}),
		reference:   make(map[string]int64),
		botOrders:   make(map[botSymbol][]string),
	}

	// Bot mengikuti aturan risiko yang sama, jadi perlu modal uang dan saham.
	for i := range botCount {
		bot := &model.User{
			ID:           int64(200 + i),
			Username:     fmt.Sprintf("sim_bot_%d", i),
			BalanceCents: botCashCents,
			IsBot:        true,
		}
		pm.AddUser(bot)
		for _, symbol := range symbols {
			pm.GrantShares(bot.ID, symbol, botShares, botShares*startPrice(symbol))
		}
		sim.botUsers = append(sim.botUsers, bot)
	}

	return sim
}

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
		price := startPrice(symbol)
		bot := s.botUsers[botMaker].ID

		// Seed 10 bid levels and 10 ask levels. Dilacak, supaya langkah market
		// maker pertama membersihkannya.
		for i := 1; i <= 10; i++ {
			bidPrice, askPrice := quote(price, int64(i)*10)
			qty := between(100, 999)
			s.placeTracked(bot, symbol, model.SideBuy, bidPrice, qty)
			s.placeTracked(bot, symbol, model.SideSell, askPrice, qty)
		}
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
	bot := s.botUsers[botMaker].ID

	// Cancel old MM orders
	s.clearBotOrders(bot, symbol)

	midPrice := s.advanceReference(symbol)

	// Place new layered bids/asks around the reference price
	for i := 1; i <= 5; i++ {
		bidPrice, askPrice := quote(midPrice, int64(i)*between(5, 15))
		qty := between(10, 209)
		s.placeTracked(bot, symbol, model.SideBuy, bidPrice, qty)
		s.placeTracked(bot, symbol, model.SideSell, askPrice, qty)
	}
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
	// Execute a random market buy or sell order
	side := model.SideBuy
	if rand.IntN(2) == 0 {
		side = model.SideSell
	}
	s.place(crand.Text(), s.botUsers[botNoise].ID, symbol, side, 0, between(1, 50))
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

	qty := between(50, 199)
	bidPrice, askPrice := quote(midPrice, 10)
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
	if rand.IntN(100) >= 15 {
		return "", "", false
	}
	// Pick a random symbol
	symbol := s.symbols[rand.IntN(len(s.symbols))]
	if rand.IntN(2) == 0 {
		return symbol, model.SideBuy, true
	}
	return symbol, model.SideSell, true
}

func (s *Simulator) shockStep(symbol string, side model.Side) {
	s.place(crand.Text(), s.botUsers[botShock].ID, symbol, side, 0, between(500, 1999))
}
