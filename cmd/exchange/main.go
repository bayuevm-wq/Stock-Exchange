package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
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

	// Database: server berhenti di sini kalau tidak bisa dihubungi atau sedang
	// dipakai server lain.
	db, saved, err := openDatabase(cfg.DatabaseURL, apiHandler)
	if err != nil {
		log.Fatalf("Server tidak dinyalakan: %v", err)
	}
	if err := restoreAccounts(saved, portfolioManager, apiHandler); err != nil {
		log.Fatalf("Server tidak dinyalakan: data tersimpan tidak konsisten: %v", err)
	}
	writer := db.NewWriter(func(err error) { log.Fatalf("[DATABASE] server dimatikan: %v", err) })
	portfolioManager.SetJournal(writer, saved.Seq)
	var stopping atomic.Bool
	ready := func() bool { return !stopping.Load() && writer.Healthy() }
	apiHandler.Accounts, apiHandler.Ready = db, ready
	apiHandler.History, apiHandler.Saved = db, writer.WaitSaved
	apiHandler.Health = func(ctx context.Context) error {
		if !ready() {
			return errors.New("sedang dimatikan, atau penulisan tertinggal")
		}
		if err := db.CheckWrite(ctx); err != nil {
			return err
		}
		return coordinator.Ping(ctx)
	}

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
	writer.Start()
	stopPruning := db.StartPruning()
	// Order aktif dipasang lagi sebelum bot dan permintaan apa pun.
	if err := coordinator.Restore(saved.Active, saved.LastPrices, saved.Candles); err != nil {
		log.Fatalf("Server tidak dinyalakan: %v", err)
	}
	log.Println("Matching engines online.")

	// 5. Start Market Simulator Bots
	var simulator *simulation.Simulator
	simEnabled := os.Getenv("SIMULATION_ENABLED") != "false"
	if simEnabled {
		simulator = simulation.NewSimulator(coordinator, portfolioManager, symbols)
		simulator.Paused = func() bool { return !ready() }
		for symbol := range saved.LastPrices {
			simulator.SetReference(symbol, coordinator.MarketPrice(symbol))
		}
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
	// HOST kosong berarti semua antarmuka. Isi 127.0.0.1 untuk hanya komputer ini.
	server := newServer(net.JoinHostPort(os.Getenv("HOST"), port), handler)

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
	// Urutannya: tolak order baru, hentikan bot, selesaikan permintaan yang
	// sedang berjalan, habiskan antrean tulis, baru keluar.
	stopping.Store(true)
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

	stopPruning()
	log.Println("Saving remaining changes...")
	flushCtx, cancelFlush := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelFlush()
	if err := writer.Close(flushCtx); err != nil {
		log.Fatalf("[DATABASE] %v", err)
	}
	db.Close()

	log.Println("Exchange system offline.")
}
