package simulation

import (
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

func newTestSimulator(t *testing.T, symbols []string) (*Simulator, *matching.EngineCoordinator, chan *matching.EngineEvent) {
	t.Helper()
	pm := risk.NewPortfolioManager()
	for _, id := range []int64{userID, sellerID} {
		pm.AddUser(&model.User{ID: id, BalanceCents: 100_000_000})
		for _, symbol := range symbols {
			pm.GrantShares(id, symbol, 100, 100)
		}
	}
	coord, events := matching.NewEngineCoordinator(symbols, pm)
	coord.Start()
	t.Cleanup(coord.Stop)
	return NewSimulator(coord, pm, symbols), coord, events
}

func drain(events chan *matching.EngineEvent) []*matching.EngineEvent {
	var all []*matching.EngineEvent
	for {
		select {
		case ev := <-events:
			all = append(all, ev)
		default:
			return all
		}
	}
}

func TestBotOrdersDoNotAccumulate(t *testing.T) {
	symbols := []string{"AAPL", "MSFT"}
	sim, coord, events := newTestSimulator(t, symbols)
	sim.seedInitialLiquidity()

	// 16 order market maker + 1 order trend per saham; order awal dibersihkan
	// langkah pertama.
	const limit = 2*makerLevels + 1
	prev := map[string]*int64{"AAPL": new(int64), "MSFT": new(int64)}
	for step := range 200 {
		for _, symbol := range symbols {
			sim.marketMakerStep(symbol)
			sim.noiseStep(symbol)
			sim.trendStep(symbol, prev[symbol])
		}
		drain(events)

		for _, symbol := range symbols {
			counts, err := coord.OrdersByUser(symbol)
			if err != nil {
				t.Fatal(err)
			}
			total := 0
			for _, bot := range sim.botUsers {
				total += counts[bot.ID]
			}
			if total > limit {
				t.Fatalf("langkah %d: %s punya %d order bot, maksimum %d", step, symbol, total, limit)
			}
		}
	}
}
