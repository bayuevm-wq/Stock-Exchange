package main

import (
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/api"
	"github.com/antigravity/exchange/internal/config"
	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/risk"
	"github.com/antigravity/exchange/internal/websocket"
	ws "github.com/gorilla/websocket"
)

const allowedOrigin = "https://web.contoh.com"

// start merangkai router seperti main, di server dengan batas waktu dari
// newServer. tune boleh mengubahnya sebelum server menyala.
func start(t *testing.T, tune func(*http.Server)) *httptest.Server {
	t.Helper()
	cfg := config.Config{JWTSecret: []byte(rand.Text() + rand.Text()), AllowedOrigins: []string{allowedOrigin}}
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	apiHandler := api.NewAPIHandler(coord, pm, cfg)
	hub := websocket.NewHub()
	hub.Symbols = []string{"AAPL"}
	apiHandler.Publish = func(event *matching.EngineEvent) { hub.Broadcast <- event }
	connectHub(hub, apiHandler, cfg)
	go hub.Run()
	apiHandler.StartEventConsumer(events)
	coord.Start()
	t.Cleanup(coord.Stop)

	srv := httptest.NewUnstartedServer(nil)
	srv.Config = newServer("", newHandler(apiHandler, hub, cfg))
	if tune != nil {
		tune(srv.Config)
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv
}

// account mendaftar lalu login, dan mengembalikan token.
func account(t *testing.T, srv *httptest.Server, username string) string {
	t.Helper()
	body := `{"username":"` + username + `","password":"rahasia-tes"}`
	var res struct{ Token string }
	for _, path := range []string{"/api/register", "/api/login"} {
		response, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		json.NewDecoder(response.Body).Decode(&res)
	}
	if res.Token == "" {
		t.Fatal("login gagal")
	}
	return res.Token
}

func dial(srv *httptest.Server, path, origin string) (*ws.Conn, *http.Response, error) {
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	return ws.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+path, header)
}

func connect(t *testing.T, srv *httptest.Server, path string) *ws.Conn {
	t.Helper()
	conn, _, err := dial(srv, path, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	return conn
}

// ask mengirim satu pesan lalu membaca satu balasan.
func ask(t *testing.T, conn *ws.Conn, message websocket.WSMessage) map[string]any {
	t.Helper()
	if err := conn.WriteJSON(message); err != nil {
		t.Fatal(err)
	}
	var reply map[string]any
	if err := conn.ReadJSON(&reply); err != nil {
		t.Fatal(err)
	}
	return reply
}

var privateChannel = websocket.WSMessage{Action: "subscribe", Topic: "user.orders"}

func TestPublicChannelsNeedNoLogin(t *testing.T) {
	conn := connect(t, start(t, nil), "/ws")
	if reply := ask(t, conn, websocket.WSMessage{Action: "subscribe", Topic: "market.trades:AAPL"}); reply["status"] != "ok" {
		t.Errorf("kanal publik: %v", reply)
	}
	if reply := ask(t, conn, privateChannel); reply["status"] != "error" {
		t.Errorf("kanal pribadi tanpa login: %v", reply)
	}
}

func TestTokenInAddressIsIgnored(t *testing.T) {
	srv := start(t, nil)
	conn := connect(t, srv, "/ws?token="+account(t, srv, "budi"))
	if reply := ask(t, conn, privateChannel); reply["status"] != "error" {
		t.Errorf("token di alamat dipakai: %v", reply)
	}
}

// Username terpanjang menghasilkan token terpanjang; pesan auth-nya harus muat
// di batas pesan WebSocket. Sesudah login, order sendiri sampai.
func TestAuthMessageWithLongestUsername(t *testing.T) {
	srv := start(t, nil)
	token := account(t, srv, strings.Repeat("W", 30))
	auth := websocket.WSMessage{Action: "auth", Token: token}
	encoded, _ := json.Marshal(auth)
	t.Logf("pesan auth terpanjang: %d byte", len(encoded))

	conn := connect(t, srv, "/ws")
	if reply := ask(t, conn, auth); reply["status"] != "ok" {
		t.Fatalf("auth: %v", reply)
	}
	if reply := ask(t, conn, privateChannel); reply["status"] != "ok" {
		t.Fatalf("kanal pribadi sesudah login: %v", reply)
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/orders",
		strings.NewReader(`{"symbol":"AAPL","side":"BUY","type":"LIMIT","price_cents":100,"quantity":1}`))
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	var update map[string]any
	if err := conn.ReadJSON(&update); err != nil || update["topic"] != "user.orders" {
		t.Errorf("order sendiri tidak sampai: %v %v", update, err)
	}
}

func TestWrongTokenClosesConnection(t *testing.T) {
	conn := connect(t, start(t, nil), "/ws")
	reply := ask(t, conn, websocket.WSMessage{Action: "auth", Token: "bukan-token"})
	if reply["status"] != "error" || reply["code"] != "auth_failed" {
		t.Fatalf("balasan: %v", reply)
	}
	_, _, err := conn.ReadMessage()
	if _, closed := err.(*ws.CloseError); !closed {
		t.Errorf("koneksi tidak ditutup: %v", err)
	}
}

func TestWebSocketOrigin(t *testing.T) {
	srv := start(t, nil)
	for origin, ok := range map[string]bool{
		"":                         true,
		srv.URL:                    true,
		allowedOrigin:              true,
		"https://jahat.contoh.com": false,
	} {
		conn, response, err := dial(srv, "/ws", origin)
		if (err == nil) != ok {
			t.Errorf("Origin %q: err = %v", origin, err)
		}
		if err == nil {
			conn.Close()
		} else if response.StatusCode != http.StatusForbidden {
			t.Errorf("Origin %q: status %d", origin, response.StatusCode)
		}
	}
}

func TestServerTimeoutsKeepWebSocketAlive(t *testing.T) {
	server := newServer(":0", nil)
	if server.ReadHeaderTimeout <= 0 || server.IdleTimeout <= 0 {
		t.Fatalf("batas waktu belum dipasang: %v %v", server.ReadHeaderTimeout, server.IdleTimeout)
	}

	const short = 200 * time.Millisecond
	srv := start(t, func(s *http.Server) { s.ReadHeaderTimeout, s.IdleTimeout = short, short })
	conn := connect(t, srv, "/ws")

	// Klien yang tidak menyelesaikan header diputus.
	slow, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	io.WriteString(slow, "GET / HTTP/1.1\r\nHost: x\r\n")
	slow.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, err := io.ReadAll(slow); err != nil {
		t.Errorf("header lambat tidak diputus: %v", err)
	}

	time.Sleep(3 * short)
	if reply := ask(t, conn, websocket.WSMessage{Action: "subscribe", Topic: "market.trades:AAPL"}); reply["status"] != "ok" {
		t.Errorf("WebSocket putus oleh batas waktu server: %v", reply)
	}
}
