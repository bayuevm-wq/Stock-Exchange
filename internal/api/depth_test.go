package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

func TestOrderBookDepth(t *testing.T) {
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	h := NewAPIHandler(coord, pm, testConfig())
	pm.AddUser(&model.User{ID: 1, BalanceCents: 100_000_000})
	pm.GrantShares(1, "AAPL", 25, 25)
	h.StartEventConsumer(events)
	coord.Start()
	defer coord.Stop()
	for i := range 25 {
		coord.PlaceOrder(&model.Order{ID: fmt.Sprint("B", i), UserID: 1, Symbol: "AAPL",
			Side: model.SideBuy, Type: model.OrderTypeLimit, PriceCents: int64(10000 - 100*i), Quantity: 1})
		coord.PlaceOrder(&model.Order{ID: fmt.Sprint("S", i), UserID: 1, Symbol: "AAPL",
			Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: int64(10100 + 100*i), Quantity: 1})
	}

	for query, want := range map[string]int{"": 20, "?depth=3": 3, "?depth=100": 20, "?depth=0": 1, "?depth=-5": 1, "?depth=x": 20} {
		req := httptest.NewRequest(http.MethodGet, "/api/market/orderbook/AAPL"+query, nil)
		req.SetPathValue("symbol", "AAPL")
		rec := httptest.NewRecorder()
		h.HandleGetOrderBook(rec, req)
		var snap model.OrderBookSnapshot
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatal(err)
		}
		if len(snap.Bids) != want || len(snap.Asks) != want {
			t.Errorf("%q: %d bid dan %d ask, seharusnya %d", query, len(snap.Bids), len(snap.Asks), want)
		}
	}
}
