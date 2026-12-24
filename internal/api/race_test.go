package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

// Membaca API selagi engine berjalan. Jalankan dengan -race.
func TestReadAPIWhileEngineRuns(t *testing.T) {
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	h := NewAPIHandler(coord, pm, testConfig())
	pm.GrantShares(1, "AAPL", 1_000_000, 1_000_000) // admin menjadi penjual
	h.StartEventConsumer(events)
	coord.Start()
	defer coord.Stop()

	call := func(handler http.HandlerFunc, method, body string, user UserInfo) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/", strings.NewReader(body))
		req.SetPathValue("symbol", "AAPL")
		req = req.WithContext(context.WithValue(req.Context(), UserContextKey, user))
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}

	creds := `{"username":"budi","password":"rahasia-tes"}`
	call(h.HandleRegister, http.MethodPost, creds, UserInfo{})
	user := UserInfo{UserID: 1001, Username: "budi"}

	var wg sync.WaitGroup
	done := make(chan struct{})

	// Penjual di luar API, supaya order pengguna terisi sebagian berkali-kali.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; ; i++ {
			select {
			case <-done:
				return
			default:
			}
			coord.PlaceOrder(&model.Order{ID: fmt.Sprintf("M-%d", i), UserID: 1, Symbol: "AAPL",
				Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 1000, Quantity: 1})
			time.Sleep(time.Millisecond)
		}
	}()

	readers := []http.HandlerFunc{
		h.HandleGetOpenOrders, h.HandleGetOrderHistory, h.HandleGetPortfolio,
		h.HandleGetLeaderboard, h.HandleGetCandles, h.HandleGetTrades, h.HandleGetOrderBook,
	}
	for _, read := range readers {
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-done:
						return
					default:
						call(read, http.MethodGet, "", user)
						time.Sleep(time.Millisecond)
					}
				}
			}()
		}
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
				call(h.HandleLogin, http.MethodPost, creds, UserInfo{})
			}
		}
	}()

	for range 50 {
		rec := call(h.HandlePlaceOrder, http.MethodPost,
			`{"symbol":"AAPL","side":"BUY","type":"LIMIT","price_cents":1000,"quantity":3}`, user)
		if rec.Code != http.StatusAccepted {
			t.Errorf("order ditolak: %d %s", rec.Code, rec.Body)
		}
		var placed model.Order
		if err := json.Unmarshal(rec.Body.Bytes(), &placed); err != nil || placed.ID == "" {
			t.Errorf("balasan order tidak valid: %s", rec.Body)
		}
		time.Sleep(2 * time.Millisecond)
	}
	close(done)
	wg.Wait()
}
