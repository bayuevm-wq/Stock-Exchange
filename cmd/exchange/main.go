package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/antigravity/exchange/internal/api"
	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/metrics"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
	"github.com/antigravity/exchange/internal/simulation"
	"github.com/antigravity/exchange/internal/websocket"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	log.Println("Starting Real-Time Stock Exchange Simulator...")

	// 1. Symbols configured in our exchange
	symbols := []string{"AAPL", "MSFT", "GOOG", "AMZN", "TSLA"}

	// 2. Initialize Core Components
	// Portfolio and Risk Manager
	portfolioManager := risk.NewPortfolioManager()

	// Engine Coordinator and event channel. Engine menyelesaikan transaksi
	// langsung ke portfolio manager.
	coordinator, eventChan := matching.NewEngineCoordinator(symbols, portfolioManager)

	// WebSocket Hub
	hub := websocket.NewHub()

	// API Gateway handler
	apiHandler := api.NewAPIHandler(coordinator, portfolioManager)

	// Siaran WebSocket boleh dibuang kalau antrean hub penuh.
	apiHandler.Publish = func(event *matching.EngineEvent) {
		select {
		case hub.Broadcast <- event:
		default:
		}
	}
	hub.Tickers = apiHandler.Tickers
	go hub.Run()

	// Separate channel for API handler to process events asynchronously
	apiEventChan := make(chan *matching.EngineEvent, 100000)
	apiHandler.StartEventConsumer(apiEventChan)

	// 3. Start Event Distributor
	// Decouples matching engine events from websocket broadcast and API processing
	go func() {
		for event := range eventChan {
			// Record timing metrics for match operations
			// (Since matching is fast, latency is updated inside engine.go,
			// but we can update counters and gauges here)
			switch event.Type {
			case matching.EventTrade:
				metrics.ReportTradeExecuted(event.Symbol)
			case matching.EventOrderAccepted:
				o := event.Data.(*model.Order)
				metrics.ReportOrderPlaced(event.Symbol, string(o.Side), string(o.Type))
			}

			// Forward to API Handler, which then forwards to the WS hub. Event ini memengaruhi saldo dan status
			// order, jadi tidak boleh dibuang: tunggu kalau antreannya penuh.
			apiEventChan <- event
		}
		close(apiEventChan)
	}()

	// 4. Start the Matching Engines
	coordinator.Start()
	log.Println("Matching engines online.")

	// 5. Start Market Simulator Bots
	var simulator *simulation.Simulator
	simEnabled := os.Getenv("SIMULATION_ENABLED") != "false"
	if simEnabled {
		simulator = simulation.NewSimulator(coordinator, portfolioManager, symbols)
		simulator.Start()
		log.Println("Market simulator active with trading bots.")
	}

	// 6. Setup HTTP API Router (Go 1.22+ ServeMux routing)
	mux := http.NewServeMux()

	// Auth Public routes
	mux.HandleFunc("POST /api/register", apiHandler.HandleRegister)
	mux.HandleFunc("POST /api/login", apiHandler.HandleLogin)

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
	tradingMux.HandleFunc("GET /api/portfolio", apiHandler.HandleGetPortfolio)

	// Leaderboard
	mux.HandleFunc("GET /api/leaderboard", apiHandler.HandleGetLeaderboard)

	// Mount authenticated routes under JWTMiddleware
	mux.Handle("/api/orders", apiHandler.AuthMiddleware(tradingMux))
	mux.Handle("/api/orders/", apiHandler.AuthMiddleware(tradingMux))
	mux.Handle("/api/portfolio", apiHandler.AuthMiddleware(tradingMux))

	// WebSocket handler (Auth via token query parameter)
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		var userID int64 = 0
		if token != "" {
			user, err := apiHandler.Authenticate(token)
			if err == nil {
				userID = user.UserID
			}
		}
		// Track connections metric
		metrics.ActiveConnectionsGauge.Inc()
		defer metrics.ActiveConnectionsGauge.Dec()

		websocket.ServeWS(hub, w, r, userID)
	})

	// Prometheus Metrics
	mux.Handle("/metrics", promhttp.Handler())

	// Apply global middleware: CORS + Rate Limiting
	// Limiter: 100 requests capacity, 50 requests/sec refill
	limiter := api.NewRateLimiter(100.0, 50.0)
	globalHandler := api.CORSMiddleware(limiter.LimitMiddleware(mux))

	// 7. Start HTTP Server
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server := &http.Server{
		Addr:    ":" + port,
		Handler: globalHandler,
	}

	go func() {
		log.Printf("REST and WebSocket Gateway running on port %s", port)
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatalf("Gateway server error: %v", err)
		}
	}()

	// 8. Graceful Shutdown Handling
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down exchange services gracefully...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if simulator != nil {
		log.Println("Stopping market simulator...")
		simulator.Stop()
	}

	log.Println("Stopping HTTP gateway...")
	server.Shutdown(ctx)

	log.Println("Stopping matching engines...")
	coordinator.Stop()

	log.Println("Exchange system offline.")
}
