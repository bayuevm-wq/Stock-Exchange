package websocket

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/gorilla/websocket"
)

// connect membuka koneksi WebSocket ke hub sebagai userID.
func connect(t *testing.T, hub *Hub, userID int64) *websocket.Conn {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ServeWS(hub, w, r, userID)
	}))
	t.Cleanup(srv.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	return conn
}

// readFrame membaca satu frame dan menuntut isinya tepat satu JSON.
func readFrame(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	_, frame, err := conn.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	var message map[string]any
	if err := json.Unmarshal(frame, &message); err != nil {
		t.Fatalf("frame bukan satu JSON valid: %v\n%s", err, frame)
	}
	return message
}

func send(t *testing.T, conn *websocket.Conn, action, topic string) {
	t.Helper()
	if err := conn.WriteJSON(WSMessage{Action: action, Topic: topic}); err != nil {
		t.Fatal(err)
	}
}

func TestEveryFrameIsOneJSON(t *testing.T) {
	hub := NewHub()
	go hub.Run()
	conn := connect(t, hub, 0)
	send(t, conn, "subscribe", "market.trades")
	readFrame(t, conn) // konfirmasi berlangganan

	const total = 200
	for i := range total {
		hub.Broadcast <- &matching.EngineEvent{
			Type: matching.EventTrade, Symbol: "AAPL",
			Data: &model.Trade{ID: "T", Symbol: "AAPL", Quantity: int64(i)},
		}
	}
	for range total {
		readFrame(t, conn)
	}
}

func TestSubscribeSendsKnownTickers(t *testing.T) {
	hub := NewHub()
	price := int64(1000)
	hub.Tickers = func() []model.MarketTicker {
		return []model.MarketTicker{{Symbol: "AAPL", LastPriceCents: &price}, {Symbol: "MSFT", LastPriceCents: &price}}
	}
	go hub.Run()

	for topic, want := range map[string][]string{
		"market.ticker":      {"AAPL", "MSFT"},
		"market.ticker:MSFT": {"MSFT"},
	} {
		conn := connect(t, hub, 0)
		send(t, conn, "subscribe", topic)
		readFrame(t, conn) // konfirmasi
		for _, symbol := range want {
			if got := readFrame(t, conn)["topic"]; got != "market.ticker:"+symbol {
				t.Errorf("%s: topik %v, seharusnya market.ticker:%s", topic, got, symbol)
			}
		}
	}
}
