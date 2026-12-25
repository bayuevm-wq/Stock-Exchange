// Package market merangkum transaksi menjadi ticker per saham.
package market

import (
	"sort"
	"sync"
	"time"

	"github.com/antigravity/exchange/internal/model"
)

// window adalah rentang ticker. Sebelum server menyala selama itu, rentangnya
// otomatis sejak server menyala karena belum ada data yang lebih tua.
const window = 24 * time.Hour

// bucket merangkum transaksi satu menit, jadi ketelitian rentang satu menit.
type bucket struct {
	minute                         time.Time
	open, high, low, close, volume int64
}

type series struct {
	buckets []bucket
	last    int64
	lastAt  time.Time
}

type Tracker struct {
	mu     sync.Mutex
	series map[string]*series
	now    func() time.Time
}

func NewTracker() *Tracker {
	return &Tracker{series: make(map[string]*series), now: time.Now}
}

// Add mencatat satu transaksi dan mengembalikan ticker terbaru saham itu.
func (t *Tracker) Add(trade model.Trade) model.MarketTicker {
	t.mu.Lock()
	defer t.mu.Unlock()

	s := t.series[trade.Symbol]
	if s == nil {
		s = &series{}
		t.series[trade.Symbol] = s
	}
	s.last, s.lastAt = trade.PriceCents, trade.ExecutedAt

	minute := trade.ExecutedAt.Truncate(time.Minute)
	if n := len(s.buckets); n > 0 && !minute.After(s.buckets[n-1].minute) {
		b := &s.buckets[n-1]
		b.high, b.low = max(b.high, trade.PriceCents), min(b.low, trade.PriceCents)
		b.close = trade.PriceCents
		b.volume += trade.Quantity
	} else {
		s.buckets = append(s.buckets, bucket{minute, trade.PriceCents, trade.PriceCents, trade.PriceCents, trade.PriceCents, trade.Quantity})
	}
	return t.ticker(trade.Symbol)
}

// Restore mengisi rentang ticker dari candle tersimpan, urut naik per saham.
// Dipanggil sebelum ada transaksi.
func (t *Tracker) Restore(candles []model.Candlestick) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, c := range candles {
		s := t.series[c.Symbol]
		if s == nil {
			s = &series{}
			t.series[c.Symbol] = s
		}
		s.buckets = append(s.buckets, bucket{c.Timestamp, c.OpenCents, c.HighCents, c.LowCents, c.CloseCents, c.Volume})
		s.last, s.lastAt = c.CloseCents, c.Timestamp
	}
}

// Ticker mengembalikan ticker satu saham. Kolom yang belum punya data bernilai nil.
func (t *Tracker) Ticker(symbol string) model.MarketTicker {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ticker(symbol)
}

// All mengembalikan ticker semua saham yang sudah pernah bertransaksi.
func (t *Tracker) All() []model.MarketTicker {
	t.mu.Lock()
	defer t.mu.Unlock()
	symbols := make([]string, 0, len(t.series))
	for symbol := range t.series {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)
	all := make([]model.MarketTicker, 0, len(symbols))
	for _, symbol := range symbols {
		all = append(all, t.ticker(symbol))
	}
	return all
}

func (t *Tracker) ticker(symbol string) model.MarketTicker {
	ticker := model.MarketTicker{Symbol: symbol}
	s := t.series[symbol]
	if s == nil {
		return ticker
	}

	cutoff := t.now().Add(-window).Truncate(time.Minute)
	old := 0
	for old < len(s.buckets) && s.buckets[old].minute.Before(cutoff) {
		old++
	}
	s.buckets = s.buckets[old:]

	last, lastAt, volume := s.last, s.lastAt, int64(0)
	ticker.LastPriceCents, ticker.Timestamp, ticker.Volume = &last, &lastAt, &volume
	if len(s.buckets) == 0 {
		return ticker // tidak ada transaksi dalam rentang: volume memang 0
	}

	open, high, low := s.buckets[0].open, s.buckets[0].high, s.buckets[0].low
	for _, b := range s.buckets {
		high, low = max(high, b.high), min(low, b.low)
		volume += b.volume
	}
	change := last - open
	percent := float64(change) / float64(open) * 100
	ticker.PriceChangeCents, ticker.PercentChange = &change, &percent
	ticker.HighCents, ticker.LowCents = &high, &low
	return ticker
}
