package websocket

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 512
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // Allow all origins for the simulation
	},
}

type Client struct {
	Hub           *Hub
	Conn          *websocket.Conn
	Send          chan []byte
	UserID        int64 // 0 if unauthenticated (public only)
	Subscriptions map[string]bool
	mu            sync.RWMutex
}

type WSMessage struct {
	Action string `json:"action"` // "subscribe", "unsubscribe"
	Topic  string `json:"topic"`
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

	for {
		_, message, err := c.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("error: %v", err)
			}
			break
		}

		var wsMsg WSMessage
		if err := json.Unmarshal(message, &wsMsg); err != nil {
			log.Printf("invalid json message received: %v", err)
			continue
		}

		// Diproses goroutine hub, satu-satunya yang boleh menutup Send.
		c.Hub.requests <- request{client: c, msg: wsMsg}
	}
}

func (c *Client) handleWSMessage(msg WSMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch msg.Action {
	case "subscribe":
		// Check private channel authorization
		if (msg.Topic == "user.orders" || msg.Topic == "user.positions") && c.UserID == 0 {
			c.sendError("Unauthorized for private channel " + msg.Topic)
			return
		}
		c.Subscriptions[msg.Topic] = true
		c.sendInfo("Subscribed to " + msg.Topic)
		c.sendTickers(msg.Topic)
	case "unsubscribe":
		delete(c.Subscriptions, msg.Topic)
		c.sendInfo("Unsubscribed from " + msg.Topic)
	}
}

func (c *Client) sendError(errStr string) {
	resp := map[string]interface{}{"status": "error", "message": errStr}
	b, _ := json.Marshal(resp)
	select {
	case c.Send <- b:
	default:
	}
}

func (c *Client) sendInfo(infoStr string) {
	resp := map[string]interface{}{"status": "ok", "message": infoStr}
	b, _ := json.Marshal(resp)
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
}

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
		case client := <-h.Unregister:
			h.mu.Lock()
			if _, ok := h.Clients[client]; ok {
				delete(h.Clients, client)
				close(client.Send)
			}
			h.mu.Unlock()
		case req := <-h.requests:
			if h.Clients[req.client] {
				req.client.handleWSMessage(req.msg)
			}
		case event := <-h.Broadcast:
			h.broadcastEvent(event)
		}
	}
}

// Fix: compile error will happen on `close(c.Send)` since the variable name is `client`.
// Let's make sure we close `client.Send` instead.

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

// ServeWS upgrades the HTTP connection to a WebSocket connection and registers the client
func ServeWS(hub *Hub, w http.ResponseWriter, r *http.Request, userID int64) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("failed to upgrade WS connection: %v", err)
		return
	}

	client := &Client{
		Hub:           hub,
		Conn:          conn,
		Send:          make(chan []byte, 256),
		UserID:        userID,
		Subscriptions: make(map[string]bool),
	}

	hub.Register <- client

	// Start read and write pumps
	go client.writePump()
	go client.readPump()
}
