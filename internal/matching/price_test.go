package matching

import (
	"math"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/model"
)

func TestMarketPriceIsVolumeWeightedOverFiveMinutes(t *testing.T) {
	start := time.Unix(1_000_000, 0)
	var p marketPrice
	at := func(after time.Duration, want int64) {
		t.Helper()
		if got := p.at(start.Add(after)); got != want {
			t.Errorf("sesudah %v: %d, seharusnya %d", after, got, want)
		}
	}
	at(0, 0)
	p.add(start, 100, 3)
	p.add(start.Add(time.Minute), 200, 1)
	at(time.Minute, 125)
	at(5*time.Minute-time.Second, 125)
	at(5*time.Minute, 200) // transaksi pertama keluar dari jendela
	// Tidak ada transaksi selama 5 menit: nilai terakhir saat bertransaksi.
	at(time.Hour, 125)
	p.add(start.Add(2*time.Hour), 90, 1)
	at(2*time.Hour, 90)
}

// Jumlah harga kali lembar melampaui int64.
func TestMarketPriceDoesNotOverflow(t *testing.T) {
	var p marketPrice
	now := time.Unix(1_000_000, 0)
	const price, quantity = 100_000_000, math.MaxInt64 / 1_000_000
	for i := range 1000 {
		p.add(now.Add(time.Duration(i%3)*time.Second), price, quantity/1000)
	}
	if got := p.at(now.Add(2 * time.Second)); got != price {
		t.Errorf("harga pasar %d, seharusnya %d", got, price)
	}
}

func TestMarketPriceRestoredFromCandles(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	candle := func(ago time.Duration, closeCents, vwap, volume int64) model.Candlestick {
		return model.Candlestick{Symbol: "AAPL", Timestamp: now.Add(-ago), OpenCents: closeCents, HighCents: closeCents,
			LowCents: closeCents, CloseCents: closeCents, Volume: volume, VWAPCents: vwap}
	}
	for name, c := range map[string]struct {
		candles []model.Candlestick
		last    int64
		want    int64
	}{
		"tanpa candle": {nil, 1234, 1234},
		// Candle 30 menit lalu di luar rentang candle terakhir.
		"rentang candle terakhir": {[]model.Candlestick{candle(30*time.Minute, 9000, 9000, 100),
			candle(2*time.Minute, 150, 100, 3), candle(time.Minute, 250, 200, 1)}, 250, 125},
		"candle lama": {[]model.Candlestick{candle(3*time.Hour, 500, 400, 2)}, 500, 400},
		"tanpa vwap":  {[]model.Candlestick{candle(time.Minute, 700, 0, 2)}, 700, 700},
	} {
		coord, events := NewEngineCoordinator([]string{"AAPL"}, noRisk{})
		coord.Start()
		go func() {
			for range events {
			}
		}()
		if err := coord.Restore(nil, map[string]int64{"AAPL": c.last}, c.candles); err != nil {
			t.Fatal(err)
		}
		if got := coord.MarketPrice("AAPL"); got != c.want {
			t.Errorf("%s: harga pasar %d, seharusnya %d", name, got, c.want)
		}
		coord.Stop()
	}
}
