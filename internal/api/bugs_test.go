package api

// Satu tes per baris di tabel bug Tahap 4 (docs/RENCANA.md), lewat HTTP.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

type web struct {
	t   *testing.T
	url string
	h   *APIHandler
	pm  *risk.PortfolioManager
}

type client struct {
	web   *web
	id    int64
	token string
}

type portfolio struct {
	Balance   int64            `json:"balance_cents"`
	Equity    int64            `json:"total_equity_cents"`
	Positions []model.Position `json:"positions"`
}

func (p portfolio) shares() (total int64) {
	for _, pos := range p.Positions {
		total += pos.Quantity
	}
	return total
}

func newWeb(t *testing.T) *web {
	h, pm := newExchange(t)
	private := http.NewServeMux()
	private.HandleFunc("POST /api/orders", h.HandlePlaceOrder)
	private.HandleFunc("DELETE /api/orders/{symbol}/{id}", h.HandleCancelOrder)
	private.HandleFunc("PUT /api/orders/{symbol}/{id}", h.HandleModifyOrder)
	private.HandleFunc("GET /api/orders/open", h.HandleGetOpenOrders)
	private.HandleFunc("GET /api/portfolio", h.HandleGetPortfolio)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/register", h.HandleRegister)
	mux.HandleFunc("POST /api/login", h.HandleLogin)
	mux.Handle("/api/orders", h.AuthMiddleware(private))
	mux.Handle("/api/orders/", h.AuthMiddleware(private))
	mux.Handle("/api/portfolio", h.AuthMiddleware(private))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &web{t: t, url: server.URL, h: h, pm: pm}
}

func (w *web) send(token, method, path, body string) (int, []byte) {
	w.t.Helper()
	req, err := http.NewRequest(method, w.url+path, bytes.NewBufferString(body))
	if err != nil {
		w.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return res.StatusCode, data
}

// signUp mendaftar lewat HTTP dengan saldo bawaan $10.000. shares lembar AAPL
// diberikan langsung, karena belum ada cara memperolehnya tanpa penjual.
func (w *web) signUp(name string, shares int64) client {
	w.t.Helper()
	creds := fmt.Sprintf(`{"username":%q,"password":"rahasia-tes"}`, name)
	_, data := w.send("", http.MethodPost, "/api/register", creds)
	var registered struct {
		ID int64 `json:"user_id"`
	}
	json.Unmarshal(data, &registered)
	_, data = w.send("", http.MethodPost, "/api/login", creds)
	var login struct{ Token string }
	if err := json.Unmarshal(data, &login); err != nil || login.Token == "" {
		w.t.Fatalf("login gagal: %s", data)
	}
	if shares > 0 {
		w.pm.ProcessTradeUpdates(&model.Trade{BuyerID: registered.ID, Symbol: "AAPL", PriceCents: 1000, Quantity: shares})
	}
	return client{web: w, id: registered.ID, token: login.Token}
}

func (c client) order(side, orderType string, priceCents, qty int64) (int, model.Order) {
	c.web.t.Helper()
	code, data := c.web.send(c.token, http.MethodPost, "/api/orders", fmt.Sprintf(
		`{"symbol":"AAPL","side":%q,"type":%q,"price_cents":%d,"quantity":%d}`, side, orderType, priceCents, qty))
	var order model.Order
	json.Unmarshal(data, &order)
	return code, order
}

func (c client) cancel(id string) int {
	code, _ := c.web.send(c.token, http.MethodDelete, "/api/orders/AAPL/"+id, "")
	return code
}

func (c client) modify(id string, priceCents, qty int64) int {
	code, _ := c.web.send(c.token, http.MethodPut, "/api/orders/AAPL/"+id,
		fmt.Sprintf(`{"price_cents":%d,"quantity":%d}`, priceCents, qty))
	return code
}

// settle memberi waktu event diproses.
func settle() { time.Sleep(100 * time.Millisecond) }

func (c client) portfolio() (p portfolio) {
	c.web.t.Helper()
	settle()
	_, data := c.web.send(c.token, http.MethodGet, "/api/portfolio", "")
	if err := json.Unmarshal(data, &p); err != nil {
		c.web.t.Fatalf("portofolio: %s", data)
	}
	return p
}

func (c client) openOrders() (orders []model.Order) {
	c.web.t.Helper()
	settle()
	_, data := c.web.send(c.token, http.MethodGet, "/api/orders/open", "")
	if err := json.Unmarshal(data, &orders); err != nil {
		c.web.t.Fatalf("order aktif: %s", data)
	}
	return orders
}

// Baris 1: saldo $10.000, 5 order beli @ $10.000.
func TestBugOverspendWithSeveralBuyOrders(t *testing.T) {
	w := newWeb(t)
	buyer, seller := w.signUp("pembeli", 0), w.signUp("penjual", 5)
	for i := range 5 {
		code, _ := buyer.order("BUY", "LIMIT", 1_000_000, 1)
		want := http.StatusBadRequest
		if i == 0 {
			want = http.StatusAccepted
		}
		if code != want {
			t.Errorf("order beli ke-%d: status %d, seharusnya %d", i+1, code, want)
		}
	}
	seller.order("SELL", "LIMIT", 1_000_000, 5)
	if got := buyer.portfolio(); got.Balance != 0 || got.shares() != 1 {
		t.Errorf("saldo %s dengan %d lembar, seharusnya $0.00 dengan 1", model.FormatCents(got.Balance), got.shares())
	}
}

// Baris 2: order MARKET dengan harga kiriman yang sangat kecil.
func TestBugMarketOrderWithClientPrice(t *testing.T) {
	w := newWeb(t)
	buyer, seller := w.signUp("pembeli", 0), w.signUp("penjual", 100)
	seller.order("SELL", "LIMIT", 2_000_000, 100)
	if code, _ := buyer.order("BUY", "MARKET", 1, 100); code != http.StatusBadRequest {
		t.Errorf("status %d, seharusnya 400", code)
	}
	if got := buyer.portfolio(); got.Balance != 1_000_000 {
		t.Errorf("saldo %s, seharusnya tetap $10000.00", model.FormatCents(got.Balance))
	}
}

// Baris 3: tipe order NGAWUR.
func TestBugUnknownOrderType(t *testing.T) {
	w := newWeb(t)
	buyer, seller := w.signUp("pembeli", 0), w.signUp("penjual", 1)
	seller.order("SELL", "LIMIT", 1000, 1)
	if code, _ := buyer.order("BUY", "NGAWUR", 0, 1); code != http.StatusBadRequest {
		t.Errorf("status %d, seharusnya 400", code)
	}
	if got := buyer.portfolio(); got.shares() != 0 {
		t.Errorf("order dieksekusi: %d lembar", got.shares())
	}
}

// Baris 4: pengguna B membatalkan atau mengubah order A.
func TestBugTouchingAnotherUsersOrder(t *testing.T) {
	w := newWeb(t)
	a, b := w.signUp("pemilik", 0), w.signUp("penyusup", 0)
	_, order := a.order("BUY", "LIMIT", 1000, 2)
	if code := b.modify(order.ID, 500, 1); code != http.StatusNotFound {
		t.Errorf("ubah oleh B: status %d, seharusnya 404", code)
	}
	if got := a.openOrders(); len(got) != 1 || got[0].PriceCents != 1000 || got[0].Quantity != 2 {
		t.Errorf("order A sesudah diubah B: %+v", got)
	}
	if code := b.cancel(order.ID); code != http.StatusNotFound {
		t.Errorf("batal oleh B: status %d, seharusnya 404", code)
	}
	if got := a.openOrders(); len(got) != 1 {
		t.Errorf("order A sesudah dibatalkan B: %+v", got)
	}
}

// Baris 5: ubah order sampai langsung terisi penuh.
func TestBugModifyIntoFullFill(t *testing.T) {
	w := newWeb(t)
	buyer, seller := w.signUp("pembeli", 0), w.signUp("penjual", 2)
	seller.order("SELL", "LIMIT", 2000, 2)
	_, order := buyer.order("BUY", "LIMIT", 1000, 2)
	if code := buyer.modify(order.ID, 2000, 2); code != http.StatusOK {
		t.Fatalf("ubah: status %d", code)
	}
	if got := buyer.portfolio(); got.Balance != 1_000_000-4000 || got.shares() != 2 {
		t.Errorf("saldo %s dengan %d lembar, seharusnya $9960.00 dengan 2", model.FormatCents(got.Balance), got.shares())
	}
	if got := buyer.openOrders(); len(got) != 0 {
		t.Errorf("order masih aktif: %+v", got)
	}
}

// Baris 6: ubah order dengan jumlah -1.
func TestBugModifyWithNegativeQuantity(t *testing.T) {
	w := newWeb(t)
	buyer := w.signUp("pembeli", 0)
	_, order := buyer.order("BUY", "LIMIT", 1000, 2)
	if code := buyer.modify(order.ID, 1000, -1); code != http.StatusBadRequest {
		t.Errorf("status %d, seharusnya 400", code)
	}
	if got := buyer.openOrders(); len(got) != 1 || got[0].Quantity != 2 {
		t.Errorf("order asli: %+v", got)
	}
	if code := buyer.cancel(order.ID); code != http.StatusOK {
		t.Errorf("order asli tidak ada lagi di bursa: status %d", code)
	}
}

// Baris 7: order jual $1 juta yang tidak laku.
func TestBugUnfilledAskInflatesEquity(t *testing.T) {
	w := newWeb(t)
	seller := w.signUp("penjual", 2)
	before := seller.portfolio()
	seller.order("SELL", "LIMIT", 100_000_000, 1)
	if after := seller.portfolio(); after.Equity != before.Equity {
		t.Errorf("ekuitas %s, sebelumnya %s", model.FormatCents(after.Equity), model.FormatCents(before.Equity))
	}
}
