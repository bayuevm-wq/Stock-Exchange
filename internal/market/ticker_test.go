package market

import (
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/model"
)

func TestWindowIs24Hours(t *testing.T) {
	start := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	now := start
	tracker := NewTracker()
	tracker.now = func() time.Time { return now }
	trade := func(price, qty float64) {
		tracker.Add(model.Trade{Symbol: "AAPL", Price: price, Quantity: qty, ExecutedAt: now})
	}

	trade(100, 1)
	now = start.Add(23 * time.Hour)
	trade(120, 2)
	got := tracker.Ticker("AAPL")
	if *got.Volume != 3 || *got.Low != 100 || *got.PriceChange != 20 {
		t.Errorf("dalam 24 jam: volume=%v low=%v change=%v", *got.Volume, *got.Low, *got.PriceChange)
	}

	now = start.Add(25 * time.Hour)
	got = tracker.Ticker("AAPL")
	if *got.Volume != 2 || *got.Low != 120 || *got.PriceChange != 0 {
		t.Errorf("transaksi lama harus keluar: volume=%v low=%v change=%v", *got.Volume, *got.Low, *got.PriceChange)
	}

	now = start.Add(72 * time.Hour)
	got = tracker.Ticker("AAPL")
	if *got.LastPrice != 120 || *got.Volume != 0 || got.High != nil || got.PercentChange != nil {
		t.Errorf("tanpa transaksi 24 jam: %+v", got)
	}
	if never := tracker.Ticker("MSFT"); never.LastPrice != nil || never.Volume != nil {
		t.Errorf("saham tanpa transaksi harus kosong: %+v", never)
	}
}
