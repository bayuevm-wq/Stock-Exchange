package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

// server menyalakan engine AAPL dengan satu pengguna terdaftar, ID 1001, yang
// punya 10 lembar berbiaya $100.
func server(t *testing.T) (*APIHandler, *matching.EngineCoordinator, func(http.HandlerFunc, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	h := NewAPIHandler(coord, pm, testConfig())
	h.StartEventConsumer(events)
	coord.Start()
	t.Cleanup(coord.Stop)

	call := func(handler http.HandlerFunc, orderID, body string) *httptest.ResponseRecorder {
		method := http.MethodPost
		if body == "" {
			method = http.MethodGet
		} else if orderID != "" {
			method = http.MethodPut
		}
		req := httptest.NewRequest(method, "/", strings.NewReader(body))
		req.SetPathValue("symbol", "AAPL")
		req.SetPathValue("id", orderID)
		req = req.WithContext(context.WithValue(req.Context(), UserContextKey, UserInfo{UserID: 1001, Username: "budi"}))
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}
	call(h.HandleRegister, "", `{"username":"budi","password":"rahasia-tes"}`)
	pm.ProcessTradeUpdates(&model.Trade{BuyerID: 1001, Symbol: "AAPL", PriceCents: 1000, Quantity: 10})
	pm.AddUser(&model.User{ID: 1}) // penjual untuk tes
	pm.GrantShares(1, "AAPL", 100, 100)
	return h, coord, call
}

func wantBadRequest(t *testing.T, rec *httptest.ResponseRecorder, body, mention string) {
	t.Helper()
	var res struct{ Error string }
	if rec.Code != http.StatusBadRequest {
		t.Errorf("%s: status %d, seharusnya 400 (%s)", body, rec.Code, rec.Body)
	} else if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !strings.Contains(res.Error, mention) {
		t.Errorf("%s: pesan %q tidak menyebut %q", body, rec.Body, mention)
	}
}

func TestOrderRejectsInvalidAmountsAndUnknownFields(t *testing.T) {
	h, _, call := server(t)
	const head = `{"symbol":"AAPL","side":"BUY","type":"LIMIT",`
	for body, mention := range map[string]string{
		head + `"price_cents":100,"quantity":1.5}`:     "quantity",
		head + `"price_cents":100.5,"quantity":1}`:     "price_cents",
		head + `"price":1.00,"quantity":1}`:            `"price"`, // klien lama
		head + `"price_cents":100,"quantity":1,"x":1}`: `"x"`,
		head + `"price_cents":100,"quantity":0}`:       "quantity",
		head + `"price_cents":100,"quantity":1000001}`: "quantity",
		head + `"price_cents":0,"quantity":1}`:         "price",
		head + `"price_cents":100000001,"quantity":1}`: "price",
		head + `"price_cents":1e30,"quantity":1}`:      "price_cents",
	} {
		wantBadRequest(t, call(h.HandlePlaceOrder, "", body), body, mention)
	}
}

func TestModifyRejectsInvalidAmountsAndKeepsOrder(t *testing.T) {
	h, coord, call := server(t)
	rec := call(h.HandlePlaceOrder, "", `{"symbol":"AAPL","side":"BUY","type":"LIMIT","price_cents":100,"quantity":2}`)
	var order model.Order
	if err := json.Unmarshal(rec.Body.Bytes(), &order); err != nil || order.ID == "" {
		t.Fatalf("order ditolak: %s", rec.Body)
	}
	for body, mention := range map[string]string{
		`{"price_cents":100,"quantity":-1}`:  "quantity",
		`{"price_cents":100,"quantity":1.5}`: "quantity",
		`{"price_cents":0,"quantity":2}`:     "price",
		`{"price":1.00,"quantity":2}`:        `"price"`,
	} {
		wantBadRequest(t, call(h.HandleModifyOrder, order.ID, body), body, mention)
	}
	snap, err := coord.GetSnapshot("AAPL", 1)
	if err != nil || len(snap.Bids) != 1 || snap.Bids[0].PriceCents != 100 || snap.Bids[0].Quantity != 2 {
		t.Errorf("order asli berubah: %+v", snap.Bids)
	}
}

// sampleHistory mengisi riwayat tanpa database.
type sampleHistory struct{}

func (sampleHistory) OrderHistory(context.Context, int64, int64, int) ([]model.HistoryOrder, error) {
	return []model.HistoryOrder{{Order: model.Order{PriceCents: 1155, StopPriceCents: 5}, ClosedSeq: 1}}, nil
}

func (sampleHistory) TradeHistory(context.Context, int64, int64, int) ([]model.UserTrade, error) {
	return []model.UserTrade{{Seq: 1, PriceCents: 1155, Quantity: 3, ValueCents: 3465}}, nil
}

// Semua kolom uang berakhiran _cents dan berupa bilangan bulat.
func TestMoneyFieldsAreIntegerCents(t *testing.T) {
	h, coord, call := server(t)
	coord.PlaceOrder(&model.Order{ID: "M1", UserID: 1, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 1155, Quantity: 5})
	for _, body := range []string{
		`{"symbol":"AAPL","side":"BUY","type":"LIMIT","price_cents":1155,"quantity":3}`,
		`{"symbol":"AAPL","side":"BUY","type":"LIMIT","price_cents":29,"quantity":1}`,
		`{"symbol":"AAPL","side":"SELL","type":"STOP","price_cents":0,"stop_price_cents":5,"quantity":1}`,
	} {
		if rec := call(h.HandlePlaceOrder, "", body); rec.Code != http.StatusAccepted {
			t.Fatalf("%s: %s", body, rec.Body)
		}
	}
	time.Sleep(50 * time.Millisecond)
	h.History = sampleHistory{}

	old := map[string]bool{"price": true, "stop_price": true, "balance": true, "average_entry_price": true,
		"realized_pnl": true, "unrealized_pnl": true, "total_equity": true, "portfolio_value": true,
		"open": true, "high": true, "low": true, "close": true, "last_price": true, "price_change": true}
	seen := map[string]bool{}
	var walk func(endpoint string, value any)
	walk = func(endpoint string, value any) {
		switch v := value.(type) {
		case []any:
			for _, item := range v {
				walk(endpoint, item)
			}
		case map[string]any:
			for key, item := range v {
				if old[key] {
					t.Errorf("%s: kolom uang %q tanpa _cents", endpoint, key)
				}
				if strings.HasSuffix(key, "_cents") {
					seen[key] = true
					if n, ok := item.(json.Number); !ok || strings.ContainsAny(n.String(), ".eE") {
						t.Errorf("%s: %s = %v, bukan bilangan bulat", endpoint, key, item)
					}
				}
				walk(endpoint, item)
			}
		}
	}
	login := `{"username":"budi","password":"rahasia-tes"}`
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"register":    call(h.HandleRegister, "", `{"username":"siti","password":"rahasia-tes"}`),
		"login":       call(h.HandleLogin, "", login),
		"portfolio":   call(h.HandleGetPortfolio, "", ""),
		"open":        call(h.HandleGetOpenOrders, "", ""),
		"history":     call(h.HandleGetOrderHistory, "", ""),
		"my trades":   call(h.HandleGetTradeHistory, "", ""),
		"orderbook":   call(h.HandleGetOrderBook, "", ""),
		"ticker":      call(h.HandleGetTicker, "", ""),
		"candles":     call(h.HandleGetCandles, "", ""),
		"trades":      call(h.HandleGetTrades, "", ""),
		"leaderboard": call(h.HandleGetLeaderboard, "", ""),
	} {
		var value any
		decoder := json.NewDecoder(rec.Body)
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		walk(name, value)
	}
	for _, key := range []string{"price_cents", "stop_price_cents", "balance_cents", "cost_basis_cents",
		"realized_pnl_cents", "unrealized_pnl_cents", "total_equity_cents", "portfolio_value_cents",
		"value_cents", "open_cents", "high_cents", "low_cents", "close_cents", "last_price_cents", "price_change_cents"} {
		if !seen[key] {
			t.Errorf("%s tidak muncul di balasan mana pun", key)
		}
	}
}
