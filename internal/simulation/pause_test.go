package simulation

import (
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

// Selagi dijeda (database putus), tidak ada bot yang memasang atau mencabut order.
func TestPausedBotsDoNothing(t *testing.T) {
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	coord.Start()
	defer coord.Stop()
	sim := NewSimulator(coord, pm, []string{"AAPL"})
	sim.seedInitialLiquidity()
	for len(events) > 0 {
		<-events
	}

	sim.Paused = func() bool { return true }
	previous := int64(1)
	sim.marketMakerStep("AAPL")
	sim.noiseStep("AAPL")
	sim.trendStep("AAPL", &previous)
	sim.shockStep("AAPL", model.SideBuy)
	if n := len(events); n != 0 {
		t.Errorf("%d event dari bot yang dijeda", n)
	}

	sim.Paused = func() bool { return false }
	sim.noiseStep("AAPL")
	if len(events) == 0 {
		t.Error("bot tidak jalan lagi sesudah jeda")
	}
}
