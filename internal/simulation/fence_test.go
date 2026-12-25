package simulation

import (
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

// Order pengguna yang jauh dari pasar tidak boleh tersapu bot. Di semua saham ada
// bid $1 dan ask $10.000, lalu semua langkah bot selama simulatedDay dijalankan,
// termasuk guncangan. Keduanya tidak pernah terisi. Bid 3% di bawah harga hanya
// terisi kalau harga acuan memang turun mendekatinya.
func TestFarOrdersStayUnfilledForADay(t *testing.T) {
	const (
		cheapBuyer = 901 // bid $1
		dearSeller = 902 // ask $10.000
		nearBuyer  = 903 // bid 3% di bawah harga
		farShares  = 9000
	)
	symbols := []string{"AAPL", "MSFT", "GOOG", "AMZN", "TSLA"}
	pm := risk.NewPortfolioManager()
	for _, id := range []int64{cheapBuyer, dearSeller, nearBuyer} {
		pm.AddUser(&model.User{ID: id, BalanceCents: 100_000_000_000})
		for _, symbol := range symbols {
			pm.GrantShares(id, symbol, farShares, farShares)
		}
	}
	coord, events := matching.NewEngineCoordinator(symbols, pm)
	var clock atomic.Int64
	coord.SetClock(func() time.Time { return time.Unix(0, clock.Load()) })
	coord.Start()
	defer coord.Stop()
	sim := NewSimulator(coord, pm, symbols)
	seed := envNumber(t, "SIM_SEED", rand.Uint64())
	sim.intN = rand.New(rand.NewPCG(seed, 0)).Int64N
	t.Logf("SIM_SEED=%d, sehari = %v", seed, simulatedDay)

	place := func(id string, user int64, symbol string, side model.Side, price, quantity int64) {
		t.Helper()
		if _, err := coord.PlaceOrder(&model.Order{ID: id, UserID: user, Symbol: symbol, Side: side,
			Type: model.OrderTypeLimit, PriceCents: price, Quantity: quantity}); err != nil {
			t.Fatal(err)
		}
	}
	sim.seedInitialLiquidity()
	for _, symbol := range symbols {
		place("murah-"+symbol, cheapBuyer, symbol, model.SideBuy, 100, farShares)
		place("mahal-"+symbol, dearSeller, symbol, model.SideSell, 1_000_000, farShares)
	}

	nearID, nearSeq, nearFills := map[string]string{}, 0, map[string]int{}
	moveNearBid := func(symbol string) {
		if id := nearID[symbol]; id != "" {
			coord.CancelOrder(symbol, id, nearBuyer)
		}
		nearSeq++
		nearID[symbol] = fmt.Sprintf("dekat-%d", nearSeq)
		place(nearID[symbol], nearBuyer, symbol, model.SideBuy, sim.referencePrice(symbol)*97/100, 20)
	}
	// check memeriksa semua transaksi sejak pemeriksaan sebelumnya.
	check := func(now time.Duration) {
		t.Helper()
		for _, ev := range drain(events) {
			trade, ok := ev.Data.(*model.Trade)
			if !ok {
				continue
			}
			switch {
			case trade.BuyerID == cheapBuyer:
				t.Fatalf("%v: bid $1 %s terisi %d lembar oleh pengguna %d", now, trade.Symbol, trade.Quantity, trade.SellerID)
			case trade.SellerID == dearSeller:
				t.Fatalf("%v: ask $10.000 %s terisi %d lembar oleh pengguna %d", now, trade.Symbol, trade.Quantity, trade.BuyerID)
			case trade.BuyerID == nearBuyer:
				reference := sim.referencePrice(trade.Symbol)
				if abs(trade.PriceCents-reference) > reference/100 {
					t.Fatalf("%v: bid 3%% di bawah harga %s terisi di %d sen padahal harga acuan %d", now, trade.Symbol, trade.PriceCents, reference)
				}
				nearFills[trade.Symbol]++
			}
		}
	}

	const tick = 100 * time.Millisecond
	prev := map[string]*int64{}
	for _, symbol := range symbols {
		prev[symbol] = new(int64)
		moveNearBid(symbol)
	}
	for now := tick; now <= simulatedDay; now += tick {
		clock.Store(int64(now))
		for _, symbol := range symbols {
			if now%(300*time.Millisecond) == 0 {
				sim.noiseStep(symbol)
				check(now)
			}
			if now%(1500*time.Millisecond) == 0 {
				sim.trendStep(symbol, prev[symbol])
				check(now)
			}
			if now%(800*time.Millisecond) == 0 {
				sim.marketMakerStep(symbol)
				check(now)
			}
			// Dipasang ulang tiap 10 menit, supaya tetap 3% di bawah harga sekarang.
			if now%(10*time.Minute) == 0 {
				moveNearBid(symbol)
				check(now)
			}
		}
		if now%(15*time.Second) == 0 {
			if symbol, side, ok := sim.rollShock(); ok {
				for range 5 {
					sim.shockStep(symbol, side)
					check(now)
				}
			}
		}
	}
	t.Logf("transaksi bid 3%% di bawah harga: %v", nearFills)
}

// Penggantian kuotasi market maker tidak boleh terlihat setengah jalan: perintah
// lain selalu melihat delapan bid dan delapan ask.
func TestQuotesAreReplacedAtomically(t *testing.T) {
	sim, coord, events := newTestSimulator(t, []string{"MSFT"})
	sim.marketMakerStep("MSFT")

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			case <-events:
			}
		}
	}()
	var bad string
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			orders, err := coord.ActiveOrders("MSFT")
			snap, snapErr := coord.GetSnapshot("MSFT", 20)
			if err != nil || snapErr != nil {
				bad = fmt.Sprint(err, snapErr)
				return
			}
			bids, asks := 0, 0
			for _, o := range orders {
				if o.Side == model.SideBuy {
					bids++
				} else {
					asks++
				}
			}
			if bids != makerLevels || asks != makerLevels || len(snap.Bids) != makerLevels || len(snap.Asks) != makerLevels {
				bad = fmt.Sprintf("book: %d bid %d ask, snapshot: %d bid %d ask", bids, asks, len(snap.Bids), len(snap.Asks))
				return
			}
		}
	}()
	for range 2000 {
		sim.marketMakerStep("MSFT")
	}
	close(stop)
	wg.Wait()
	if bad != "" {
		t.Error("terlihat di tengah penggantian kuotasi: " + bad)
	}
}

// Bot selain market maker tidak boleh terisi lebih dari 1% dari harga acuan,
// juga kalau di book hanya ada order pengguna yang jauh.
func TestBotsIgnoreOrdersFarFromReference(t *testing.T) {
	for name, price := range map[string]int64{"1,5% di bawah": 40877, "1,5% di atas": 42123} {
		t.Run(name, func(t *testing.T) {
			sim, coord, events := newTestSimulator(t, []string{"MSFT"})
			side := model.SideBuy
			if price > 41500 {
				side = model.SideSell
			}
			userOrder(coord, "U1", side, price)
			previous := int64(1)
			for range 200 {
				sim.noiseStep("MSFT")
				sim.shockStep("MSFT", model.SideBuy)
				sim.shockStep("MSFT", model.SideSell)
				sim.trendStep("MSFT", &previous)
				previous = 1
			}
			for _, ev := range drain(events) {
				if trade, ok := ev.Data.(*model.Trade); ok {
					t.Fatalf("bot terisi di %d sen, harga acuan 41500", trade.PriceCents)
				}
			}
		})
	}
}
