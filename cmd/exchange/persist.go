package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/antigravity/exchange/internal/api"
	"github.com/antigravity/exchange/internal/risk"
	"github.com/antigravity/exchange/internal/simulation"
	"github.com/antigravity/exchange/internal/store"
)

const startupTimeout = 30 * time.Second

// openDatabase mengambil database, menjalankan migrasi, dan memuat isinya.
func openDatabase(databaseURL string, apiHandler *api.APIHandler) (*store.Store, *store.State, error) {
	ctx, cancel := context.WithTimeout(context.Background(), startupTimeout)
	defer cancel()

	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return nil, nil, err
	}
	if err := db.SyncSystemUsers(ctx, simulation.Bots(), apiHandler.AdminUser()); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("akun sistem tidak bisa disiapkan: %s", store.Describe(err))
	}
	// Sebelum dimuat, supaya yang kedaluwarsa selagi server mati tidak tampil.
	if _, err := db.PruneCandles(ctx); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("candle lama tidak bisa dihapus: %s", store.Describe(err))
	}
	state, err := db.Load(ctx)
	if err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("data tidak bisa dimuat: %s", store.Describe(err))
	}
	return db, state, nil
}

// restoreAccounts mengisi akun, posisi, kuncian, dan cache API, sebelum engine
// berjalan. Kuncian dihitung ulang dari order aktif.
func restoreAccounts(state *store.State, pm *risk.PortfolioManager, apiHandler *api.APIHandler) error {
	apiHandler.Restore(api.Saved{Users: state.Users, OpenOrders: state.Active, Trades: state.Trades,
		Candles: state.Candles})
	for _, position := range state.Positions {
		if err := pm.RestorePosition(position); err != nil {
			return err
		}
	}
	for symbol, price := range state.LastPrices {
		pm.RestoreLastPrice(symbol, price)
	}
	for _, order := range state.Active {
		if err := pm.RestoreReservation(order); err != nil {
			return err
		}
	}
	log.Printf("Dipulihkan: %d akun, %d posisi, %d order aktif.", len(state.Users), len(state.Positions), len(state.Active))
	return nil
}
