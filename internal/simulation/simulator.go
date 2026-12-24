package simulation

import (
	"fmt"
	"math/rand"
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

var startPrices = map[string]float64{
	"AAPL": 175.0,
	"MSFT": 415.0,
	"GOOG": 170.0,
	"AMZN": 180.0,
	"TSLA": 175.0,
}

// maxReferenceMove membatasi perubahan harga acuan per langkah (0,5%).
const maxReferenceMove = 0.005

func startPrice(symbol string) float64 {
	if price, ok := startPrices[symbol]; ok {
		return price
	}
	return 100.0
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
	botOrders  map[botSymbol][]string // order yang mungkin masih menunggu di book
	orderMu    sync.Mutex
	orderIDGen int64

	// Harga acuan bot per saham. Sengaja tidak diambil dari order book, supaya
	// order pengguna tidak bisa menggeser harga bot.
	reference map[string]float64
	refMu     sync.Mutex
}

func NewSimulator(coord *matching.EngineCoordinator, pm *risk.PortfolioManager, symbols []string) *Simulator {
	sim := &Simulator{
		coordinator: coord,
		portfolio:   pm,
		symbols:     symbols,
		stopChan:    make(chan struct{}),
		reference:   make(map[string]float64),
		botOrders:   make(map[botSymbol][]string),
	}

	// Register 5 simulation bots with huge balances
	for i := 0; i < 5; i++ {
		bot := &model.User{
			ID:       int64(200 + i),
			Username: fmt.Sprintf("sim_bot_%d", i),
			Balance:  1000000000.0, // $1 Billion virtual cash
		}
		pm.AddUser(bot)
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

		bot := s.botUsers[0] // MM bot

		// Seed 10 bid levels and 10 ask levels
		for i := 1; i <= 10; i++ {
			offset := float64(i) * 0.10
			qty := 100.0 + rand.Float64()*900.0

			// Bid
			bidOrder := &model.Order{
				ID:        fmt.Sprintf("SIM-SEED-B-%d-%s", atomic.AddInt64(&s.orderIDGen, 1), symbol),
				UserID:    bot.ID,
				Symbol:    symbol,
				Side:      model.SideBuy,
				Type:      model.OrderTypeLimit,
				Price:     price - offset,
				Quantity:  qty,
				CreatedAt: time.Now(),
			}
			s.coordinator.PlaceOrder(bidOrder)

			// Ask
			askOrder := &model.Order{
				ID:        fmt.Sprintf("SIM-SEED-S-%d-%s", atomic.AddInt64(&s.orderIDGen, 1), symbol),
				UserID:    bot.ID,
				Symbol:    symbol,
				Side:      model.SideSell,
				Type:      model.OrderTypeLimit,
				Price:     price + offset,
				Quantity:  qty,
				CreatedAt: time.Now(),
			}
			s.coordinator.PlaceOrder(askOrder)
		}
	}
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
		s.coordinator.CancelOrder(symbol, orderID)
	}
}

// referencePrice mengembalikan harga acuan saat ini.
func (s *Simulator) referencePrice(symbol string) float64 {
	s.refMu.Lock()
	defer s.refMu.Unlock()
	if price, ok := s.reference[symbol]; ok {
		return price
	}
	return startPrice(symbol)
}

// advanceReference mendekatkan harga acuan ke harga transaksi terakhir, paling
// banyak maxReferenceMove per langkah.
func (s *Simulator) advanceReference(symbol string) float64 {
	price := s.referencePrice(symbol)
	if last := s.coordinator.LastTradePrice(symbol); last > 0 {
		limit := price * maxReferenceMove
		price += max(-limit, min(limit, last-price))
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

// marketMakerStep mengganti order market maker di satu saham. MM memakai dua
// akun bot: satu untuk bid, satu untuk ask.
func (s *Simulator) marketMakerStep(symbol string) {
	bot1 := s.botUsers[0]
	bot2 := s.botUsers[1]

	// Cancel old MM orders
	s.clearBotOrders(bot1.ID, symbol)
	s.clearBotOrders(bot2.ID, symbol)

	midPrice := s.advanceReference(symbol)

	// Place new layered bids/asks around the reference price
	for i := 1; i <= 5; i++ {
		offset := float64(i) * (0.05 + rand.Float64()*0.10)
		qty := 10.0 + rand.Float64()*200.0

		// Place bids (bot1)
		bidID := fmt.Sprintf("SIM-MM-B-%d-%s", atomic.AddInt64(&s.orderIDGen, 1), symbol)
		s.trackOrder(bot1.ID, symbol, bidID)
		s.coordinator.PlaceOrder(&model.Order{
			ID:        bidID,
			UserID:    bot1.ID,
			Symbol:    symbol,
			Side:      model.SideBuy,
			Type:      model.OrderTypeLimit,
			Price:     midPrice - offset,
			Quantity:  qty,
			CreatedAt: time.Now(),
		})

		// Place asks (bot2)
		askID := fmt.Sprintf("SIM-MM-S-%d-%s", atomic.AddInt64(&s.orderIDGen, 1), symbol)
		s.trackOrder(bot2.ID, symbol, askID)
		s.coordinator.PlaceOrder(&model.Order{
			ID:        askID,
			UserID:    bot2.ID,
			Symbol:    symbol,
			Side:      model.SideSell,
			Type:      model.OrderTypeLimit,
			Price:     midPrice + offset,
			Quantity:  qty,
			CreatedAt: time.Now(),
		})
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
	bot := s.botUsers[2] // Noise Bot

	// Execute a random market buy or sell order
	side := model.SideBuy
	if rand.Float64() > 0.5 {
		side = model.SideSell
	}

	// Random qty
	qty := 1.0 + rand.Float64()*49.0 // 1 to 50 shares

	orderID := fmt.Sprintf("SIM-NOISE-%d-%s", atomic.AddInt64(&s.orderIDGen, 1), symbol)
	s.coordinator.PlaceOrder(&model.Order{
		ID:        orderID,
		UserID:    bot.ID,
		Symbol:    symbol,
		Side:      side,
		Type:      model.OrderTypeMarket,
		Quantity:  qty,
		CreatedAt: time.Now(),
	})
}

func (s *Simulator) runTrendFollowerBot(symbol string) {
	defer s.wg.Done()

	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

	var prevPrice float64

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
func (s *Simulator) trendStep(symbol string, prevPrice *float64) {
	bot := s.botUsers[3] // Trend follower bot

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

	qty := 50.0 + rand.Float64()*150.0
	side := model.SideBuy
	price := midPrice + 0.10 // aggressive buy limit
	if priceDiff < 0 {
		side = model.SideSell
		price = midPrice - 0.10 // aggressive sell limit
	}

	orderID := fmt.Sprintf("SIM-TREND-%d-%s", atomic.AddInt64(&s.orderIDGen, 1), symbol)
	s.trackOrder(bot.ID, symbol, orderID)
	s.coordinator.PlaceOrder(&model.Order{
		ID:        orderID,
		UserID:    bot.ID,
		Symbol:    symbol,
		Side:      side,
		Type:      model.OrderTypeLimit,
		Price:     price,
		Quantity:  qty,
		CreatedAt: time.Now(),
	})
}

func (s *Simulator) runShockGenerator() {
	defer s.wg.Done()

	bot := s.botUsers[4]                       // Shock Generator bot
	ticker := time.NewTicker(15 * time.Second) // Check for shocks periodically
	defer ticker.Stop()

	for {
		select {
		case <-s.stopChan:
			return
		case <-ticker.C:
			// 10% chance to trigger a shock
			if rand.Float64() > 0.15 {
				continue
			}

			// Pick a random symbol
			symbol := s.symbols[rand.Intn(len(s.symbols))]
			shockType := "CRASH"
			if rand.Float64() > 0.5 {
				shockType = "SPIKE"
			}

			fmt.Printf("[MARKET SIMULATOR] Triggering market shock: %s for %s\n", shockType, symbol)

			// Place a series of massive market orders to trigger panic/rally
			for i := 0; i < 5; i++ {
				side := model.SideSell
				if shockType == "SPIKE" {
					side = model.SideBuy
				}

				qty := 500.0 + rand.Float64()*1500.0
				orderID := fmt.Sprintf("SIM-SHOCK-%d-%s", atomic.AddInt64(&s.orderIDGen, 1), symbol)

				s.coordinator.PlaceOrder(&model.Order{
					ID:        orderID,
					UserID:    bot.ID,
					Symbol:    symbol,
					Side:      side,
					Type:      model.OrderTypeMarket,
					Quantity:  qty,
					CreatedAt: time.Now(),
				})

				time.Sleep(100 * time.Millisecond)
			}
		}
	}
}
