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
	open, high, low, close, volume float64
}

type series struct {
	buckets []bucket
	last    float64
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
	s.last, s.lastAt = trade.Price, trade.ExecutedAt

	minute := trade.ExecutedAt.Truncate(time.Minute)
	if n := len(s.buckets); n > 0 && !minute.After(s.buckets[n-1].minute) {
		b := &s.buckets[n-1]
		b.high, b.low = max(b.high, trade.Price), min(b.low, trade.Price)
		b.close = trade.Price
		b.volume += trade.Quantity
	} else {
		s.buckets = append(s.buckets, bucket{minute, trade.Price, trade.Price, trade.Price, trade.Price, trade.Quantity})
	}
	return t.ticker(trade.Symbol)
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

	last, lastAt, volume := s.last, s.lastAt, 0.0
	ticker.LastPrice, ticker.Timestamp, ticker.Volume = &last, &lastAt, &volume
	if len(s.buckets) == 0 {
		return ticker // tidak ada transaksi dalam rentang: volume memang 0
	}

	open, high, low := s.buckets[0].open, s.buckets[0].high, s.buckets[0].low
	for _, b := range s.buckets {
		high, low = max(high, b.high), min(low, b.low)
		volume += b.volume
	}
	change := last - open
	percent := change / open * 100
	ticker.PriceChange, ticker.PercentChange = &change, &percent
	ticker.High, ticker.Low = &high, &low
	return ticker
}
