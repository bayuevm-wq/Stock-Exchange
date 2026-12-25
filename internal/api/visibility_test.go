package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/simulation"
)

// Data pasar publik tidak boleh membocorkan siapa yang bertransaksi. Siaran
// market.trades memakai encoding JSON yang sama.
func TestPublicTradesHideUsersAndOrders(t *testing.T) {
	w := newWeb(t)
	buyer, seller := w.signUp("pembeli", 0), w.signUp("penjual", 1)
	seller.order("SELL", "LIMIT", 1000, 1)
	buyer.order("BUY", "LIMIT", 1000, 1)
	settle()

	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	req.SetPathValue("symbol", "AAPL")
	rec := httptest.NewRecorder()
	w.h.HandleGetTrades(rec, req)
	broadcast, _ := json.Marshal(&model.Trade{BuyerID: 1, SellerID: 2, BuyerOrderID: "a", SellerOrderID: "b"})
	for name, body := range map[string]string{"GET /api/market/trades": rec.Body.String(), "market.trades": string(broadcast)} {
		if !strings.Contains(body, "price_cents") {
			t.Fatalf("%s: tidak ada transaksi: %s", name, body)
		}
		for _, field := range []string{"buyer_id", "seller_id", "buyer_order_id", "seller_order_id"} {
			if strings.Contains(body, field) {
				t.Errorf("%s membocorkan %s", name, field)
			}
		}
	}
}

type orderRecorder struct {
	mu     sync.Mutex
	orders []model.OrderState
}

func (r *orderRecorder) Append(c model.Change) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.orders = append(r.orders, c.Orders...)
}
func (r *orderRecorder) SetPrice(string, int64) {}

// Order bot tidak disimpan, dan bot serta admin tidak ikut peringkat.
func TestBotsStayOutOfHistoryAndLeaderboard(t *testing.T) {
	w := newWeb(t)
	w.signUp("budi", 0)
	journal := &orderRecorder{}
	w.pm.SetJournal(journal, 0)
	sim := simulation.NewSimulator(w.h.coordinator, w.pm, []string{"AAPL"})
	sim.Start()
	time.Sleep(2500 * time.Millisecond)
	sim.Stop()
	settle()

	w.h.mu.RLock()
	for user, orders := range w.h.openOrders {
		if user != 1001 && len(orders) > 0 {
			t.Errorf("%d order aktif bot %d disimpan", len(orders), user)
		}
	}
	w.h.mu.RUnlock()
	// Riwayat dibaca dari database, jadi yang diperiksa adalah yang disimpan.
	journal.mu.Lock()
	for _, order := range journal.orders {
		if order.UserID != 1001 {
			t.Errorf("order bot %d disimpan ke riwayat", order.UserID)
		}
	}
	journal.mu.Unlock()

	entries := w.pm.GetLeaderboard()
	if len(entries) != 1 || entries[0].Username != "budi" {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Username)
		}
		t.Errorf("leaderboard = %v, seharusnya hanya budi", names)
	}
}

// Begitu balasan order diterima, saham yang dibeli sudah bisa dijual. Konsumen
// event ditahan, supaya jelas penyelesaian transaksi tidak menunggunya.
func TestBuyThenImmediatelySell(t *testing.T) {
	w := newWeb(t)
	trader, maker := w.signUp("cepat", 0), w.signUp("pemasok", 100)
	maker.order("SELL", "LIMIT", 1000, 100)
	settle()

	// Langsung ke handler: lewat middleware, autentikasi ikut tertahan.
	place := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/orders", strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), UserContextKey, UserInfo{UserID: trader.id}))
		rec := httptest.NewRecorder()
		w.h.HandlePlaceOrder(rec, req)
		return rec.Code
	}
	w.h.mu.Lock()
	defer w.h.mu.Unlock()
	for i := range 50 {
		if code := place(`{"symbol":"AAPL","side":"BUY","type":"MARKET","quantity":1}`); code != http.StatusAccepted {
			t.Fatalf("beli ke-%d: status %d", i+1, code)
		}
		if code := place(`{"symbol":"AAPL","side":"SELL","type":"MARKET","quantity":1}`); code != http.StatusAccepted {
			t.Fatalf("jual ke-%d langsung sesudah beli: status %d", i+1, code)
		}
	}
}
