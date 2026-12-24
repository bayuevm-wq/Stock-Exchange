package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

func getTicker(t *testing.T, h *APIHandler) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/market/ticker/AAPL", nil)
	req.SetPathValue("symbol", "AAPL")
	rec := httptest.NewRecorder()
	h.HandleGetTicker(rec, req)
	var ticker map[string]any
	decoder := json.NewDecoder(rec.Body)
	decoder.UseNumber()
	if err := decoder.Decode(&ticker); err != nil {
		t.Fatal(err)
	}
	return ticker
}

func TestTickerComesFromTrades(t *testing.T) {
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	h := NewAPIHandler(coord, pm, testConfig())
	// Dua pengguna: order yang bertemu order sendiri dibatalkan.
	for _, id := range []int64{2, 3} {
		pm.AddUser(&model.User{ID: id, BalanceCents: 1_000_000})
		pm.GrantShares(id, "AAPL", 100, 100)
	}
	h.StartEventConsumer(events)
	coord.Start()
	defer coord.Stop()
	place := func(id string, side model.Side, priceCents, qty int64) {
		user := int64(2) // pembeli
		if side == model.SideSell {
			user = 3
		}
		coord.PlaceOrder(&model.Order{ID: id, UserID: user, Symbol: "AAPL", Side: side,
			Type: model.OrderTypeLimit, PriceCents: priceCents, Quantity: qty})
	}

	// Belum ada transaksi: semua angka null, bukan 0 atau harga bid/ask.
	place("A", model.SideSell, 50000, 1)
	place("B", model.SideBuy, 500, 1)
	time.Sleep(50 * time.Millisecond)
	empty := getTicker(t, h)
	for _, field := range []string{"last_price_cents", "price_change_cents", "percent_change", "high_cents", "low_cents", "volume"} {
		if empty[field] != nil {
			t.Errorf("tanpa transaksi, %s = %v, seharusnya null", field, empty[field])
		}
	}

	for i, trade := range []struct{ price, qty int64 }{{10000, 2}, {11000, 1}, {10500, 4}} {
		place("S"+string(rune('0'+i)), model.SideSell, trade.price, trade.qty)
		place("B"+string(rune('0'+i)), model.SideBuy, trade.price, trade.qty)
	}
	time.Sleep(50 * time.Millisecond)
	got := getTicker(t, h)
	want := map[string]json.Number{"last_price_cents": "10500", "price_change_cents": "500", "percent_change": "5", "high_cents": "11000", "low_cents": "10000", "volume": "7"}
	for field, value := range want {
		if got[field] != value {
			t.Errorf("%s = %v, seharusnya %v", field, got[field], value)
		}
	}
}
