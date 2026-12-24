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
	if err := json.Unmarshal(rec.Body.Bytes(), &ticker); err != nil {
		t.Fatal(err)
	}
	return ticker
}

func TestTickerComesFromTrades(t *testing.T) {
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"})
	h := NewAPIHandler(coord, risk.NewPortfolioManager())
	h.StartEventConsumer(events)
	coord.Start()
	defer coord.Stop()
	place := func(id string, side model.Side, price, qty float64) {
		coord.PlaceOrder(&model.Order{ID: id, UserID: 1, Symbol: "AAPL", Side: side,
			Type: model.OrderTypeLimit, Price: price, Quantity: qty})
	}

	// Belum ada transaksi: semua angka null, bukan 0 atau harga bid/ask.
	place("A", model.SideSell, 500, 1)
	place("B", model.SideBuy, 5, 1)
	time.Sleep(50 * time.Millisecond)
	empty := getTicker(t, h)
	for _, field := range []string{"last_price", "price_change", "percent_change", "high", "low", "volume"} {
		if empty[field] != nil {
			t.Errorf("tanpa transaksi, %s = %v, seharusnya null", field, empty[field])
		}
	}

	for i, trade := range []struct{ price, qty float64 }{{100, 2}, {110, 1}, {105, 4}} {
		place("S"+string(rune('0'+i)), model.SideSell, trade.price, trade.qty)
		place("B"+string(rune('0'+i)), model.SideBuy, trade.price, trade.qty)
	}
	time.Sleep(50 * time.Millisecond)
	got := getTicker(t, h)
	want := map[string]float64{"last_price": 105, "price_change": 5, "percent_change": 5, "high": 110, "low": 100, "volume": 7}
	for field, value := range want {
		if got[field] != value {
			t.Errorf("%s = %v, seharusnya %v", field, got[field], value)
		}
	}
}
