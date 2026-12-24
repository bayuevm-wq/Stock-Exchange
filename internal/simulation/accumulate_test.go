package simulation

import (
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/risk"
)

func newTestSimulator(t *testing.T, symbols []string) (*Simulator, *matching.EngineCoordinator, chan *matching.EngineEvent) {
	t.Helper()
	coord, events := matching.NewEngineCoordinator(symbols)
	coord.Start()
	t.Cleanup(coord.Stop)
	return NewSimulator(coord, risk.NewPortfolioManager(), symbols), coord, events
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

	// 20 order awal + 10 order market maker + 1 order trend per saham.
	const limit = 31
	prev := map[string]*float64{"AAPL": new(float64), "MSFT": new(float64)}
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
