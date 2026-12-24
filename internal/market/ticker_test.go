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
	trade := func(priceCents, qty int64) {
		tracker.Add(model.Trade{Symbol: "AAPL", PriceCents: priceCents, Quantity: qty, ExecutedAt: now})
	}

	trade(10000, 1)
	now = start.Add(23 * time.Hour)
	trade(12000, 2)
	got := tracker.Ticker("AAPL")
	if *got.Volume != 3 || *got.LowCents != 10000 || *got.PriceChangeCents != 2000 {
		t.Errorf("dalam 24 jam: volume=%v low=%v change=%v", *got.Volume, *got.LowCents, *got.PriceChangeCents)
	}

	now = start.Add(25 * time.Hour)
	got = tracker.Ticker("AAPL")
	if *got.Volume != 2 || *got.LowCents != 12000 || *got.PriceChangeCents != 0 {
		t.Errorf("transaksi lama harus keluar: volume=%v low=%v change=%v", *got.Volume, *got.LowCents, *got.PriceChangeCents)
	}

	now = start.Add(72 * time.Hour)
	got = tracker.Ticker("AAPL")
	if *got.LastPriceCents != 12000 || *got.Volume != 0 || got.HighCents != nil || got.PercentChange != nil {
		t.Errorf("tanpa transaksi 24 jam: %+v", got)
	}
	if never := tracker.Ticker("MSFT"); never.LastPriceCents != nil || never.Volume != nil {
		t.Errorf("saham tanpa transaksi harus kosong: %+v", never)
	}
}
