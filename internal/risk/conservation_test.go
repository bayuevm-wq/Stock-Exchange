package risk_test

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

// Setelah ribuan transaksi antar-pengguna, total uang dan total lembar tiap
// saham sama persis dengan awal, dan tidak ada sen yang hilang di biaya posisi.
func TestRandomTradingConservesMoneyAndShares(t *testing.T) {
	const users, rounds, steps = 8, 40, 200
	// Cukup besar supaya tidak ada yang menjual melebihi miliknya; penguncian
	// saham baru ada di tahap 4.
	const startShares, startCash = 100_000, 1_000_000_000
	symbols := []string{"AAPL", "MSFT"}
	random := rand.New(rand.NewPCG(1, 2))
	between := func(low, high int64) int64 { return low + random.Int64N(high-low+1) }

	coord, events := matching.NewEngineCoordinator(symbols)
	coord.Start()
	defer coord.Stop()

	pm := risk.NewPortfolioManager()
	for id := int64(1); id <= users; id++ {
		pm.AddUser(&model.User{ID: id, BalanceCents: startCash})
		for _, symbol := range symbols {
			// Penjualnya tidak terdaftar, jadi ini hanya mengisi posisi awal
			// dengan biaya yang tidak habis dibagi.
			pm.ProcessTradeUpdates(&model.Trade{BuyerID: id, Symbol: symbol,
				PriceCents: between(1, 97), Quantity: startShares})
		}
	}

	type totals struct {
		cash   int64
		shares map[string]int64
		basis  [users + 1]int64 // saldo + total biaya - laba, per pengguna
	}
	count := func() totals {
		sum := totals{shares: map[string]int64{}}
		for id := int64(1); id <= users; id++ {
			balance, positions, _, err := pm.GetPortfolio(id)
			if err != nil {
				t.Fatal(err)
			}
			sum.cash += balance
			sum.basis[id] = balance
			for _, p := range positions {
				sum.shares[p.Symbol] += p.Quantity
				sum.basis[id] += p.CostBasisCents - p.RealizedPnLCents
			}
		}
		return sum
	}
	start := count()

	type placed struct{ symbol, id string }
	var open []placed
	trades, next := 0, 0
	for round := range rounds {
		for range steps {
			symbol := symbols[random.IntN(len(symbols))]
			switch action := random.IntN(10); {
			case action == 0 && len(open) > 0:
				o := open[random.IntN(len(open))]
				coord.CancelOrder(o.symbol, o.id)
			case action == 1 && len(open) > 0:
				o := open[random.IntN(len(open))]
				coord.ModifyOrder(o.symbol, o.id, between(9_900, 10_100), between(1, 50))
			default:
				next++
				order := &model.Order{ID: fmt.Sprint("O", next), UserID: between(1, users), Symbol: symbol,
					Side: model.SideBuy, Type: model.OrderTypeLimit,
					PriceCents: between(9_900, 10_100), Quantity: between(1, 50)}
				if random.IntN(2) == 0 {
					order.Side = model.SideSell
				}
				switch {
				case action == 2:
					order.Type, order.PriceCents = model.OrderTypeMarket, 0
				case action == 3:
					order.Type, order.StopPriceCents = model.OrderTypeStop, between(9_900, 10_100)
				}
				coord.PlaceOrder(order)
				open = append(open, placed{symbol, order.ID})
			}
		}

		// Semua perintah sudah dijawab, jadi event-nya sudah ada di antrean.
		for len(events) > 0 {
			if ev := <-events; ev.Type == matching.EventTrade {
				pm.ProcessTradeUpdates(ev.Data.(*model.Trade))
				trades++
			}
		}

		got := count()
		if got.cash != start.cash {
			t.Fatalf("putaran %d: total uang %d, awalnya %d", round, got.cash, start.cash)
		}
		for _, symbol := range symbols {
			if got.shares[symbol] != start.shares[symbol] {
				t.Fatalf("putaran %d: lembar %s %d, awalnya %d", round, symbol, got.shares[symbol], start.shares[symbol])
			}
		}
		if got.basis != start.basis {
			t.Fatalf("putaran %d: ada sen yang hilang: %v, awalnya %v", round, got.basis, start.basis)
		}
	}
	if trades < 3000 {
		t.Fatalf("hanya %d transaksi", trades)
	}
	t.Logf("%d transaksi", trades)
}
