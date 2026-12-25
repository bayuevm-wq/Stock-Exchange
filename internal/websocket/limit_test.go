package websocket

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func limitedHub() *Hub {
	hub := NewHub()
	hub.Symbols = []string{"AAPL", "MSFT"}
	go hub.Run()
	return hub
}

// subscriptions menjumlahkan topik yang disimpan hub untuk semua klien.
func subscriptions(hub *Hub) (total int) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()
	for client := range hub.Clients {
		client.mu.RLock()
		total += len(client.Subscriptions)
		client.mu.RUnlock()
	}
	return total
}

// expectClosed membaca sisa balasan sampai server menutup koneksi.
func expectClosed(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			if strings.Contains(err.Error(), "i/o timeout") {
				t.Fatal("koneksi tidak ditutup")
			}
			return
		}
	}
}

func TestUnknownTopicsAreNotStored(t *testing.T) {
	hub := limitedHub()
	conn := connect(t, hub)
	for _, topic := range []string{"", "sampah", "market.trades:ZZZZ", "market.sampah:AAPL",
		"market.trades:", "user.orders:AAPL"} {
		send(t, conn, "subscribe", topic)
		if reply := readFrame(t, conn); reply["status"] != "error" {
			t.Errorf("%q diterima: %v", topic, reply)
		}
	}
	if n := subscriptions(hub); n != 0 {
		t.Errorf("%d topik tersimpan", n)
	}
	// Semua topik yang dipakai web tetap diterima.
	for _, topic := range []string{"market.ticker", "market.ticker:MSFT", "market.orderbook:AAPL",
		"market.trades:AAPL", "market.candles:MSFT"} {
		send(t, conn, "subscribe", topic)
		if reply := readFrame(t, conn); reply["status"] != "ok" {
			t.Errorf("%q ditolak: %v", topic, reply)
		}
	}
}

func TestJunkTopicsCloseTheConnection(t *testing.T) {
	hub := limitedHub()
	conn := connect(t, hub)
	for i := range 1000 {
		if conn.WriteJSON(WSMessage{Action: "subscribe", Topic: fmt.Sprintf("sampah-%d", i)}) != nil {
			break
		}
	}
	expectClosed(t, conn)
	if n := subscriptions(hub); n != 0 {
		t.Errorf("%d topik tersimpan", n)
	}
}

func TestInvalidMessagesCloseTheConnection(t *testing.T) {
	conn := connect(t, limitedHub())
	for range 100 {
		if conn.WriteMessage(websocket.TextMessage, []byte("bukan json")) != nil {
			break
		}
	}
	expectClosed(t, conn)
}

// Pesan sah yang membanjir juga diputus.
func TestFloodClosesTheConnection(t *testing.T) {
	conn := connect(t, limitedHub())
	for range 1000 {
		if conn.WriteJSON(WSMessage{Action: "subscribe", Topic: "market.trades:AAPL"}) != nil {
			break
		}
	}
	expectClosed(t, conn)
}

// Pemakaian wajar (web berpindah saham berkali-kali) tidak diputus.
func TestNormalUseStaysConnected(t *testing.T) {
	conn := connect(t, limitedHub())
	for i := range 8 {
		symbol := []string{"AAPL", "MSFT"}[i%2]
		for _, feed := range []string{"market.orderbook:", "market.trades:", "market.candles:"} {
			send(t, conn, "unsubscribe", feed+symbol)
			send(t, conn, "subscribe", feed+symbol)
		}
	}
	for range 8 * 6 {
		if reply := readFrame(t, conn); reply["status"] != "ok" {
			t.Fatalf("balasan: %v", reply)
		}
	}
}
