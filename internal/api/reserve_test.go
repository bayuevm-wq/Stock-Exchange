package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestInvalidOrdersAreBadRequests(t *testing.T) {
	w := newWeb(t)
	user, seller := w.signUp("pembeli", 0), w.signUp("penjual", 5)
	seller.order("SELL", "LIMIT", 1000, 5)
	for body, mention := range map[string]string{
		`{"symbol":"AAPL","side":"HOLD","type":"LIMIT","price_cents":100,"quantity":1}`:    "side",
		`{"symbol":"AAPL","side":"","type":"MARKET","quantity":1}`:                         "side",
		`{"symbol":"AAPL","side":"BUY","type":"","price_cents":100,"quantity":1}`:          "type",
		`{"symbol":"AAPL","side":"BUY","type":"MARKET","price_cents":1,"quantity":1}`:      "market",
		`{"symbol":"AAPL","side":"SELL","type":"MARKET","price_cents":1,"quantity":1}`:     "market",
		`{"symbol":"AAPL","side":"BUY","type":"LIMIT","price_cents":1000001,"quantity":1}`: "insufficient",
	} {
		code, data := w.send(user.token, http.MethodPost, "/api/orders", body)
		if code != http.StatusBadRequest || !strings.Contains(string(data), mention) {
			t.Errorf("%s: %d %s", body, code, data)
		}
	}
	if code, data := w.send(user.token, http.MethodPost, "/api/orders",
		`{"symbol":"NADA","side":"BUY","type":"LIMIT","price_cents":100,"quantity":1}`); code != http.StatusNotFound {
		t.Errorf("saham tidak ada: %d %s", code, data)
	}
}

func TestPortfolioShowsWhatIsReserved(t *testing.T) {
	w := newWeb(t)
	user := w.signUp("budi", 10)
	_, bid := user.order("BUY", "LIMIT", 500, 4)
	user.order("SELL", "LIMIT", 9000, 3)

	_, data := w.send(user.token, http.MethodGet, "/api/portfolio", "")
	var got struct {
		Balance   int64 `json:"balance_cents"`
		Reserved  int64 `json:"reserved_cents"`
		Positions []struct {
			Quantity int64 `json:"quantity"`
			Reserved int64 `json:"reserved_quantity"`
		} `json:"positions"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	// Modal 10 lembar di signUp dibayar 1.000 sen per lembar.
	if got.Balance != 990_000 || got.Reserved != 2000 || len(got.Positions) != 1 ||
		got.Positions[0].Quantity != 10 || got.Positions[0].Reserved != 3 {
		t.Errorf("portofolio: %s", data)
	}

	// Ubah yang dananya tidak cukup: 400, dan order lama tetap utuh.
	if code := user.modify(bid.ID, 500_000, 4); code != http.StatusBadRequest {
		t.Errorf("ubah tanpa dana: %d", code)
	}
	if code := user.modify("tidak-ada", 500, 4); code != http.StatusNotFound {
		t.Errorf("ubah order yang tidak ada: %d", code)
	}
	for _, o := range user.openOrders() {
		if o.ID == bid.ID && (o.PriceCents != 500 || o.Quantity != 4) {
			t.Errorf("order lama berubah: %+v", o)
		}
	}
}

// ID tidak bisa ditebak dari ID lain.
func TestOrderIDsAreRandom(t *testing.T) {
	w := newWeb(t)
	user := w.signUp("budi", 0)
	_, first := user.order("BUY", "LIMIT", 100, 1)
	_, second := user.order("BUY", "LIMIT", 100, 1)
	if len(first.ID) < 26 || len(second.ID) < 26 || first.ID == second.ID {
		t.Errorf("ID: %q dan %q", first.ID, second.ID)
	}
}
