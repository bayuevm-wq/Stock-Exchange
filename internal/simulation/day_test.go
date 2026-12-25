package simulation

import (
	"math/rand/v2"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/risk"
)

// Semua langkah bot selama simulatedDay, sesuai selang aslinya tetapi tanpa menunggu:
// bid dan ask selalu ada, tidak ada order bot yang ditolak karena modalnya, dan
// harga tiap saham tetap di antara 50% dan 200% harga awal. Dalam sehari penuh
// harganya juga harus bergerak minimal 1% dari harga awal.
//
// SIM_DAYS menjalankan beberapa hari, SIM_SEED mengulang satu jalannya pasar.
func TestBotsSurviveADay(t *testing.T) {
	symbols := []string{"AAPL", "MSFT", "GOOG", "AMZN", "TSLA"}
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator(symbols, pm)
	var clock atomic.Int64
	coord.SetClock(func() time.Time { return time.Unix(0, clock.Load()) })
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
	seed := envNumber(t, "SIM_SEED", rand.Uint64())
	days := time.Duration(envNumber(t, "SIM_DAYS", 1))
	sim.intN = rand.New(rand.NewPCG(seed, 0)).Int64N
	t.Logf("SIM_SEED=%d SIM_DAYS=%d, sehari = %v", seed, days, simulatedDay)
	sim.seedInitialLiquidity()

	type span struct{ low, high int64 }
	total, today := map[string]*span{}, map[string]*span{}
	record := func(symbol string) {
		price := coord.LastTradePrice(symbol)
		if price == 0 {
			return
		}
		start := startPrice(symbol)
		if price < start/2 || price > start*2 {
			t.Fatalf("seed %d: %s diperdagangkan di %d sen, di luar 50%%-200%% dari %d", seed, symbol, price, start)
		}
		for _, spans := range []map[string]*span{total, today} {
			if s := spans[symbol]; s == nil {
				spans[symbol] = &span{price, price}
			} else {
				s.low, s.high = min(s.low, price), max(s.high, price)
			}
		}
	}

	const tick = 100 * time.Millisecond
	prev := map[string]*int64{}
	for _, symbol := range symbols {
		prev[symbol] = new(int64)
	}
	for now := tick; now <= days*simulatedDay; now += tick {
		clock.Store(int64(now))
		for _, symbol := range symbols {
			if now%(300*time.Millisecond) == 0 {
				sim.noiseStep(symbol)
			}
			if now%(1500*time.Millisecond) == 0 {
				sim.trendStep(symbol, prev[symbol])
			}
			record(symbol)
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
					record(symbol)
				}
			}
		}
		// Sehari penuh selesai. Di bawah -race sehari hanya satu jam, terlalu
		// pendek untuk menuntut gerakan.
		if now%simulatedDay == 0 {
			for _, symbol := range symbols {
				day, start := today[symbol], startPrice(symbol)
				if day == nil || (simulatedDay >= 24*time.Hour && day.high-day.low < start/100) {
					t.Fatalf("seed %d: %s hampir tidak bergerak dalam sehari: %+v", seed, symbol, day)
				}
			}
			clear(today)
		}
		if n := sim.rejected.Load(); n != 0 {
			t.Fatalf("%v: %d order bot ditolak (lihat log)", now, n)
		}
	}

	for _, symbol := range symbols {
		s, start := total[symbol], startPrice(symbol)
		t.Logf("%s: awal %d, terendah %d (%.1f%%), tertinggi %d (%.1f%%) sen", symbol, start,
			s.low, 100*float64(s.low)/float64(start), s.high, 100*float64(s.high)/float64(start))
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

// envNumber membaca angka dari environment variable, untuk menjalankan tes
// lebih lama atau mengulang seed tertentu.
func envNumber(t *testing.T, name string, fallback uint64) uint64 {
	t.Helper()
	raw := os.Getenv(name)
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		t.Fatalf("%s bukan angka: %v", name, err)
	}
	return value
}
