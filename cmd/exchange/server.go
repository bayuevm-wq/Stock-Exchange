package main

import (
	"net/http"
	"time"

	"github.com/antigravity/exchange/internal/api"
	"github.com/antigravity/exchange/internal/config"
	"github.com/antigravity/exchange/internal/metrics"
	"github.com/antigravity/exchange/internal/websocket"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Batas waktu server. Sengaja tanpa ReadTimeout dan WriteTimeout, yang akan
// memotong permintaan panjang; koneksi WebSocket lepas dari batas waktu server
// begitu di-upgrade.
const (
	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 60 * time.Second
)

func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}
}

// connectHub memberi hub cara memeriksa token dan asal. Dipanggil sebelum Run.
func connectHub(hub *websocket.Hub, apiHandler *api.APIHandler, cfg config.Config) {
	hub.Tickers = apiHandler.Tickers
	hub.Authenticate = func(token string) (int64, error) {
		user, err := apiHandler.Authenticate(token)
		return user.UserID, err
	}
	hub.CheckOrigin = func(r *http.Request) bool { return api.OriginAllowed(r, cfg.AllowedOrigins) }
}

func newHandler(apiHandler *api.APIHandler, hub *websocket.Hub, cfg config.Config) http.Handler {
	mux := http.NewServeMux()

	// Auth Public routes
	mux.HandleFunc("POST /api/register", apiHandler.HandleRegister)
	mux.HandleFunc("POST /api/login", apiHandler.HandleLogin)

	mux.HandleFunc("GET /healthz", apiHandler.HandleHealth)

	// Public Market Data
	mux.HandleFunc("GET /api/market/orderbook/{symbol}", apiHandler.HandleGetOrderBook)
	mux.HandleFunc("GET /api/market/ticker/{symbol}", apiHandler.HandleGetTicker)
	mux.HandleFunc("GET /api/market/candles/{symbol}", apiHandler.HandleGetCandles)
	mux.HandleFunc("GET /api/market/trades/{symbol}", apiHandler.HandleGetTrades)

	// Private Trading & Portfolio routes (need JWT auth)
	tradingMux := http.NewServeMux()
	tradingMux.HandleFunc("POST /api/orders", apiHandler.HandlePlaceOrder)
	tradingMux.HandleFunc("DELETE /api/orders/{symbol}/{id}", apiHandler.HandleCancelOrder)
	tradingMux.HandleFunc("PUT /api/orders/{symbol}/{id}", apiHandler.HandleModifyOrder)
	tradingMux.HandleFunc("GET /api/orders/open", apiHandler.HandleGetOpenOrders)
	tradingMux.HandleFunc("GET /api/orders/history", apiHandler.HandleGetOrderHistory)
	tradingMux.HandleFunc("GET /api/trades/history", apiHandler.HandleGetTradeHistory)
	tradingMux.HandleFunc("GET /api/portfolio", apiHandler.HandleGetPortfolio)

	// Leaderboard
	mux.HandleFunc("GET /api/leaderboard", apiHandler.HandleGetLeaderboard)

	// Mount authenticated routes under JWTMiddleware
	mux.Handle("/api/orders", apiHandler.AuthMiddleware(tradingMux))
	mux.Handle("/api/orders/", apiHandler.AuthMiddleware(tradingMux))
	mux.Handle("/api/trades/", apiHandler.AuthMiddleware(tradingMux))
	mux.Handle("/api/portfolio", apiHandler.AuthMiddleware(tradingMux))

	// WebSocket: login lewat pesan pertama, token di alamat tidak dibaca.
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		// Track connections metric
		metrics.ActiveConnectionsGauge.Inc()
		defer metrics.ActiveConnectionsGauge.Dec()

		websocket.ServeWS(hub, w, r)
	})

	// Prometheus Metrics
	mux.Handle("/metrics", promhttp.Handler())

	// Apply global middleware: CORS + Rate Limiting + batas isi
	// Limiter: 100 requests capacity, 50 requests/sec refill
	limiter := api.NewRateLimiter(100.0, 50.0)
	return api.CORSMiddleware(cfg.AllowedOrigins, limiter.LimitMiddleware(api.BodyLimit(mux)))
}
