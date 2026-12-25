package websocket

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/metrics"
	"github.com/antigravity/exchange/internal/model"
	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 512
)

type Client struct {
	Hub           *Hub
	Conn          *websocket.Conn
	Send          chan []byte
	UserID        int64 // 0 if unauthenticated (public only)
	Subscriptions map[string]bool
	mu            sync.RWMutex
}

type WSMessage struct {
	Action string `json:"action"` // "auth", "subscribe", "unsubscribe"
	Topic  string `json:"topic,omitempty"`
	Token  string `json:"token,omitempty"` // hanya untuk "auth"
}

func (c *Client) readPump() {
	defer func() {
		c.Hub.Unregister <- c
		c.Conn.Close()
	}()

	c.Conn.SetReadLimit(maxMessageSize)
	c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	c.Conn.SetPongHandler(func(string) error {
		c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	limit := newGuard()
	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("error: %v", err)
			}
			return
		}

		// Pesan di atas batas laju atau yang rusak tidak diteruskan ke hub.
		var wsMsg WSMessage
		forward := limit.allow() && json.Unmarshal(message, &wsMsg) == nil
		if !forward || !c.Hub.known(wsMsg) {
			if limit.strike() {
				log.Printf("websocket: koneksi %s ditutup, terlalu banyak pelanggaran", c.Conn.RemoteAddr())
				c.Conn.WriteControl(websocket.CloseMessage,
					websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "too many invalid messages"),
					time.Now().Add(writeWait))
				return
			}
		}
		if forward {
			// Diproses goroutine hub, satu-satunya yang boleh menutup Send.
			c.Hub.requests <- request{client: c, msg: wsMsg}
		}
	}
}

// handleWSMessage mengembalikan false bila koneksinya harus ditutup.
func (c *Client) handleWSMessage(msg WSMessage) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.Hub.known(msg) {
		c.sendError("Unknown action or topic")
		return true
	}

	switch msg.Action {
	case "auth":
		var userID int64
		err := errNoAuth
		if c.Hub.Authenticate != nil {
			userID, err = c.Hub.Authenticate(msg.Token)
		}
		if err != nil {
			// code dibaca web untuk berhenti menyambung ulang.
			c.sendJSON(map[string]string{"status": "error", "code": "auth_failed", "message": "Invalid token"})
			return false
		}
		c.UserID = userID
		c.sendInfo("Authenticated")
	case "subscribe":
		// Check private channel authorization
		if (msg.Topic == "user.orders" || msg.Topic == "user.positions") && c.UserID == 0 {
			c.sendError("Unauthorized for private channel " + msg.Topic)
			return true
		}
		c.Subscriptions[msg.Topic] = true
		c.sendInfo("Subscribed to " + msg.Topic)
		c.sendTickers(msg.Topic)
	case "unsubscribe":
		delete(c.Subscriptions, msg.Topic)
		c.sendInfo("Unsubscribed from " + msg.Topic)
	}
	return true
}

func (c *Client) sendError(errStr string) {
	c.sendJSON(map[string]string{"status": "error", "message": errStr})
}

func (c *Client) sendInfo(infoStr string) {
	c.sendJSON(map[string]string{"status": "ok", "message": infoStr})
}

func (c *Client) sendJSON(message any) {
	b, _ := json.Marshal(message)
	select {
	case c.Send <- b:
	default:
	}
}

// sendTickers mengirim ticker yang sudah ada, supaya layar tidak menunggu
// transaksi berikutnya.
func (c *Client) sendTickers(topic string) {
	if c.Hub.Tickers == nil {
		return
	}
	for _, ticker := range c.Hub.Tickers() {
		full := "market.ticker:" + ticker.Symbol
		if topic != "market.ticker" && topic != full {
			continue
		}
		b, err := json.Marshal(map[string]interface{}{"topic": full, "timestamp": time.Now(), "data": ticker})
		if err != nil {
			continue
		}
		select {
		case c.Send <- b:
		default:
		}
	}
}

func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case message, ok := <-c.Send:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}

			// Satu pesan JSON per frame: klien mem-parse tiap frame utuh.
			if err := c.Conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}
		case <-ticker.C:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

type request struct {
	client *Client
	msg    WSMessage
}

type Hub struct {
	Clients    map[*Client]bool
	Register   chan *Client
	Unregister chan *Client
	Broadcast  chan *matching.EngineEvent
	requests   chan request
	mu         sync.RWMutex

	// Tickers memberi ticker terkini untuk klien yang baru berlangganan.
	// Diisi sebelum Run.
	Tickers func() []model.MarketTicker
	// Authenticate memeriksa token dari pesan "auth". Diisi sebelum Run.
	Authenticate func(token string) (int64, error)
	// CheckOrigin memutuskan asal yang boleh menyambung. Bila nil, hanya asal
	// yang sama dengan server.
	CheckOrigin func(*http.Request) bool
	// Symbols adalah saham yang topiknya boleh dilanggani. Diisi sebelum Run.
	Symbols []string
}

var errNoAuth = errors.New("authentication is not configured")

func NewHub() *Hub {
	return &Hub{
		Clients:    make(map[*Client]bool),
		Register:   make(chan *Client),
		Unregister: make(chan *Client),
		Broadcast:  make(chan *matching.EngineEvent, 100000),
		requests:   make(chan request),
	}
}

func (h *Hub) Run() {
	for {
		select {
		case client := <-h.Register:
			h.mu.Lock()
			h.Clients[client] = true
			h.mu.Unlock()
			metrics.ActiveConnectionsGauge.Inc()
		case client := <-h.Unregister:
			h.remove(client)
		case req := <-h.requests:
			if h.Clients[req.client] && !req.client.handleWSMessage(req.msg) {
				// writePump mengirim sisa antrean, lalu menutup koneksi.
				h.remove(req.client)
			}
		case event := <-h.Broadcast:
			h.broadcastEvent(event)
		}
	}
}

// remove hanya dipanggil dari Run, satu-satunya yang menutup Send.
func (h *Hub) remove(client *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.Clients[client]; ok {
		delete(h.Clients, client)
		close(client.Send)
		metrics.ActiveConnectionsGauge.Dec()
	}
}

func (h *Hub) broadcastEvent(event *matching.EngineEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	// Map engine event to websocket message format
	msgType := ""
	switch event.Type {
	case matching.EventTrade:
		msgType = "market.trades"
	case matching.EventBookUpdate:
		msgType = "market.orderbook"
	case matching.EventCandleUpdate:
		msgType = "market.candles"
	case matching.EventTicker:
		msgType = "market.ticker"
	case matching.EventOrderAccepted, matching.EventOrderUpdated, matching.EventOrderCancelled, matching.EventOrderRejected:
		msgType = "user.orders"
	}

	if msgType == "" {
		return
	}

	payload, err := json.Marshal(map[string]interface{}{
		"topic":     msgType + ":" + event.Symbol,
		"timestamp": event.Timestamp,
		"data":      event.Data,
	})
	if err != nil {
		return
	}

	for client := range h.Clients {
		client.mu.RLock()
		subscribed := false

		// Public subscriptions match topic:symbol (e.g. market.orderbook:AAPL) or topic (e.g. market.orderbook)
		if client.Subscriptions[msgType+":"+event.Symbol] || client.Subscriptions[msgType] {
			subscribed = true
		}

		// Private subscriptions
		if msgType == "user.orders" {
			order, ok := event.Data.(*model.Order)
			if ok && order.UserID == client.UserID && client.Subscriptions["user.orders"] {
				subscribed = true
				// For user orders, the topic is "user.orders"
				payload, _ = json.Marshal(map[string]interface{}{
					"topic":     "user.orders",
					"timestamp": event.Timestamp,
					"data":      event.Data,
				})
			} else {
				subscribed = false // Reset in case they subscribed to a generic "user.orders" topic of another user
			}
		}

		// Leaderboard updates (special case, we can broadcast later)
		client.mu.RUnlock()

		if subscribed {
			select {
			case client.Send <- payload:
			default:
				// If client.Send channel is blocked, drop message/disconnect client to avoid blocking the hub
				// This handles write backpressure by dropping slow clients!
				go func(c *Client) {
					h.Unregister <- c
					c.Conn.Close()
				}(client)
			}
		}
	}
}

// ServeWS upgrades the HTTP connection to a WebSocket connection and registers the client.
// Koneksi baru belum login: token dikirim sebagai pesan "auth", bukan di alamat.
func ServeWS(hub *Hub, w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{ReadBufferSize: 1024, WriteBufferSize: 1024, CheckOrigin: hub.CheckOrigin}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("failed to upgrade WS connection: %v", err)
		return
	}

	client := &Client{
		Hub:           hub,
		Conn:          conn,
		Send:          make(chan []byte, 256),
		Subscriptions: make(map[string]bool),
	}

	hub.Register <- client

	// Start read and write pumps
	go client.writePump()
	go client.readPump()
}
