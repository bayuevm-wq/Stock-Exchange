package metrics

import (
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	// OrderPlacementCounter tracks total placed orders
	OrderPlacementCounter = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "exchange_order_placements_total",
			Help: "Total number of stock orders placed.",
		},
		[]string{"symbol", "side", "type"},
	)

	// TradeExecutionCounter tracks total executed trades
	TradeExecutionCounter = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "exchange_trade_executions_total",
			Help: "Total number of executed trades.",
		},
		[]string{"symbol"},
	)

	// MatchingLatencyHistogram mencatat lama engine memproses satu order atau
	// perintah, tanpa waktu menunggu di antrean engine. operation: place, cancel,
	// modify, atau quote (satu kuotasi market maker).
	MatchingLatencyHistogram = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name: "exchange_matching_latency_seconds",
			Help: "Time the matching engine spends on one order or command, excluding queueing.",
			Buckets: []float64{1e-6, 2.5e-6, 5e-6, 10e-6, 25e-6, 50e-6, 100e-6, 250e-6, 500e-6,
				1e-3, 2.5e-3, 5e-3, 10e-3, 25e-3, 50e-3, 100e-3, 250e-3, 1},
		},
		[]string{"symbol", "operation"},
	)

	// ActiveOrdersGauge tracks active orders in-memory
	ActiveOrdersGauge = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "exchange_active_orders",
			Help: "Orders resting in the limit order book. Untriggered stop orders are not in the book.",
		},
		[]string{"symbol", "side"},
	)

	// ActiveConnectionsGauge tracks active WebSocket clients
	ActiveConnectionsGauge = prometheus.NewGauge(
		prometheus.GaugeOpts{
			Name: "exchange_websocket_connections",
			Help: "Current number of active WebSocket connections.",
		},
	)
)

func init() {
	// Register metrics with Prometheus default registry
	prometheus.MustRegister(OrderPlacementCounter)
	prometheus.MustRegister(TradeExecutionCounter)
	prometheus.MustRegister(MatchingLatencyHistogram)
	prometheus.MustRegister(ActiveOrdersGauge)
	prometheus.MustRegister(ActiveConnectionsGauge)
}

// writeQueue membaca antrean tulis database saat metrik diambil.
type writeQueue struct {
	length func() int
	age    func() time.Duration
}

var queue atomic.Pointer[writeQueue]

// WatchWriteQueue memberi sumber panjang antrean tulis dan usia perubahan
// tertuanya. Tanpa database keduanya bernilai nol.
func WatchWriteQueue(length func() int, age func() time.Duration) {
	queue.Store(&writeQueue{length, age})
}

func queueValue(read func(*writeQueue) float64) func() float64 {
	return func() float64 {
		if q := queue.Load(); q != nil {
			return read(q)
		}
		return 0
	}
}

func init() {
	prometheus.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "exchange_db_write_queue_length",
		Help: "Changes waiting to be written to the database.",
	}, queueValue(func(q *writeQueue) float64 { return float64(q.length()) })))
	prometheus.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "exchange_db_write_queue_oldest_age_seconds",
		Help: "Age of the oldest change not yet written to the database.",
	}, queueValue(func(q *writeQueue) float64 { return q.age().Seconds() })))
}

// ReportOrderPlaced increments placement metrics
func ReportOrderPlaced(symbol, side, orderType string) {
	OrderPlacementCounter.WithLabelValues(symbol, side, orderType).Inc()
}

// ReportTradeExecuted increments executed trades
func ReportTradeExecuted(symbol string) {
	TradeExecutionCounter.WithLabelValues(symbol).Inc()
}
