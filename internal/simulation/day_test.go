package simulation

import (
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/risk"
)

// Semua langkah bot selama simulatedDay, sesuai selang aslinya tetapi tanpa menunggu:
// bid dan ask selalu ada dan tidak ada order bot yang ditolak karena modalnya.
func TestBotsSurviveADay(t *testing.T) {
	symbols := []string{"AAPL", "MSFT", "GOOG", "AMZN", "TSLA"}
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator(symbols, pm)
	coord.Start()
	drained := make(chan struct{})
	go func() {
		for range events {
		}
		close(drained)
	}()
	defer func() {
		coord.Stop()
		<-drained
	}()
	sim := NewSimulator(coord, pm, symbols)
	sim.seedInitialLiquidity()

	const tick = 100 * time.Millisecond
	prev := map[string]*int64{}
	for _, symbol := range symbols {
		prev[symbol] = new(int64)
	}
	for now := tick; now <= simulatedDay; now += tick {
		for _, symbol := range symbols {
			if now%(300*time.Millisecond) == 0 {
				sim.noiseStep(symbol)
			}
			if now%(1500*time.Millisecond) == 0 {
				sim.trendStep(symbol, prev[symbol])
			}
			if now%(800*time.Millisecond) != 0 {
				continue
			}
			sim.marketMakerStep(symbol)
			snap, err := coord.GetSnapshot(symbol, 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(snap.Bids) == 0 || len(snap.Asks) == 0 {
				t.Fatalf("%v: %s kehilangan bid atau ask: %+v", now, symbol, snap)
			}
		}
		if now%(15*time.Second) == 0 {
			if symbol, side, ok := sim.rollShock(); ok {
				for range 5 {
					sim.shockStep(symbol, side)
				}
			}
		}
		if n := sim.rejected.Load(); n != 0 {
			t.Fatalf("%v: %d order bot ditolak (lihat log)", now, n)
		}
	}

	for _, bot := range sim.botUsers {
		account, err := pm.GetAccount(bot.ID)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: saldo %d sen, terkunci %d sen", bot.Username, account.BalanceCents, account.ReservedCents)
		for _, p := range account.Positions {
			t.Logf("  %s: %d lembar", p.Symbol, p.Quantity)
		}
	}
}
