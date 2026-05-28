package metrics

import (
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

	// MatchingLatencyHistogram tracks matching execution duration
	MatchingLatencyHistogram = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "exchange_matching_latency_seconds",
			Help:    "Duration of order matching logic in seconds.",
			Buckets: prometheus.DefBuckets, // default: 0.005s to 10s
		},
		[]string{"symbol"},
	)

	// ActiveOrdersGauge tracks active orders in-memory
	ActiveOrdersGauge = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "exchange_active_orders",
			Help: "Current number of active orders in the limit order book.",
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

// TrackMatchingLatency helper to record timing in Prometheus
func TrackMatchingLatency(symbol string, start time.Time) {
	elapsed := time.Since(start).Seconds()
	MatchingLatencyHistogram.WithLabelValues(symbol).Observe(elapsed)
}

// ReportOrderPlaced increments placement metrics
func ReportOrderPlaced(symbol, side, orderType string) {
	OrderPlacementCounter.WithLabelValues(symbol, side, orderType).Inc()
}

// ReportTradeExecuted increments executed trades
func ReportTradeExecuted(symbol string) {
	TradeExecutionCounter.WithLabelValues(symbol).Inc()
}
