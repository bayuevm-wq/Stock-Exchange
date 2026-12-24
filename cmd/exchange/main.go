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
	"github.com/antigravity/exchange/internal/config"
	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/metrics"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
	"github.com/antigravity/exchange/internal/simulation"
	"github.com/antigravity/exchange/internal/websocket"
)

func main() {
	log.Println("Starting Real-Time Stock Exchange Simulator...")

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		log.Fatalf("Konfigurasi ditolak: %v", err)
	}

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
	hub.Symbols = symbols

	// API Gateway handler
	apiHandler := api.NewAPIHandler(coordinator, portfolioManager, cfg)

	// Siaran WebSocket boleh dibuang kalau antrean hub penuh.
	apiHandler.Publish = func(event *matching.EngineEvent) {
		select {
		case hub.Broadcast <- event:
		default:
		}
	}
	hub.Tickers = apiHandler.Tickers
	connectHub(hub, apiHandler, cfg)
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

	// 6. Setup HTTP API Router
	handler := newHandler(apiHandler, hub, cfg)

	// 7. Start HTTP Server
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server := newServer(":"+port, handler)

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
