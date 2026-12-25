package matching

import (
	"github.com/antigravity/exchange/internal/hrtime"
	"github.com/antigravity/exchange/internal/metrics"
	"github.com/antigravity/exchange/internal/model"
	"github.com/prometheus/client_golang/prometheus"
)

// engineMetrics adalah deret metrik milik satu engine, disiapkan sekali supaya
// jalur order tidak mencari label tiap kali.
type engineMetrics struct {
	place, cancel, modify, quote prometheus.Observer
	bids, asks                   prometheus.Gauge
}

func newEngineMetrics(symbol string) *engineMetrics {
	latency := func(operation string) prometheus.Observer {
		return metrics.MatchingLatencyHistogram.WithLabelValues(symbol, operation)
	}
	m := &engineMetrics{
		place: latency("place"), cancel: latency("cancel"), modify: latency("modify"), quote: latency("quote"),
		bids: metrics.ActiveOrdersGauge.WithLabelValues(symbol, string(model.SideBuy)),
		asks: metrics.ActiveOrdersGauge.WithLabelValues(symbol, string(model.SideSell)),
	}
	m.bids.Set(0)
	m.asks.Set(0)
	return m
}

// timed menjalankan run dan mencatat lamanya. e.metrics nil berarti pencatatan
// dimatikan, dipakai benchmark untuk mengukur biayanya.
func (e *Engine) timed(pick func(*engineMetrics) prometheus.Observer, run func()) {
	if e.metrics == nil {
		run()
		return
	}
	start := hrtime.Now()
	run()
	pick(e.metrics).Observe((hrtime.Now() - start).Seconds())
}

func placeLatency(m *engineMetrics) prometheus.Observer  { return m.place }
func cancelLatency(m *engineMetrics) prometheus.Observer { return m.cancel }
func modifyLatency(m *engineMetrics) prometheus.Observer { return m.modify }
func quoteLatency(m *engineMetrics) prometheus.Observer  { return m.quote }

// reportBook menyamakan gauge order aktif dengan isi book.
func (e *Engine) reportBook() {
	if e.metrics == nil {
		return
	}
	bids, asks := e.OrderBook.Counts()
	e.metrics.bids.Set(float64(bids))
	e.metrics.asks.Set(float64(asks))
}
