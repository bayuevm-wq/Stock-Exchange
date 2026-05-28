package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
	"golang.org/x/crypto/bcrypt"
)

type APIHandler struct {
	coordinator      *matching.EngineCoordinator
	portfolioManager *risk.PortfolioManager
	dbUsers          map[string]*model.User // Username -> User
	dbUsersByID      map[int64]*model.User  // ID -> User
	userPasswords    map[string]string      // Username -> Bcrypt Hash
	userIDs          int64
	orderIDCounter   int64
	
	// History and open orders cache
	openOrders    map[int64]map[string]*model.Order // UserID -> OrderID -> Order
	orderHistory  map[int64][]*model.Order          // UserID -> Orders list
	tradesHistory map[string][]*model.Trade         // Symbol -> Trades list
	candlesMap    map[string][]*model.Candlestick   // Symbol -> Candles list
	
	mu sync.RWMutex
}

func NewAPIHandler(coord *matching.EngineCoordinator, pm *risk.PortfolioManager) *APIHandler {
	handler := &APIHandler{
		coordinator:      coord,
		portfolioManager: pm,
		dbUsers:          make(map[string]*model.User),
		dbUsersByID:      make(map[int64]*model.User),
		userPasswords:    make(map[string]string),
		userIDs:          1000, // Start user IDs from 1000
		openOrders:       make(map[int64]map[string]*model.Order),
		orderHistory:     make(map[int64][]*model.Order),
		tradesHistory:    make(map[string][]*model.Trade),
		candlesMap:       make(map[string][]*model.Candlestick),
	}

	// Create a default system admin/sim bot user
	admin := &model.User{ID: 1, Username: "admin", Balance: 100000000.0}
	handler.dbUsers["admin"] = admin
	handler.dbUsersByID[1] = admin
	hash, _ := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
	handler.userPasswords["admin"] = string(hash)
	pm.AddUser(admin)

	return handler
}

// StartEventConsumer listens to events from matching engine eventChan and updates HTTP caches
func (h *APIHandler) StartEventConsumer(eventChan <-chan *matching.EngineEvent) {
	go func() {
		for event := range eventChan {
			h.mu.Lock()
			
			switch event.Type {
			case matching.EventOrderAccepted:
				order := event.Data.(*model.Order)
				h.portfolioManager.UpdateLastPrice(order.Symbol, order.Price)
				
				// Initialize maps if missing
				if _, exists := h.openOrders[order.UserID]; !exists {
					h.openOrders[order.UserID] = make(map[string]*model.Order)
				}
				
				// If fully filled or cancelled, it shouldn't sit in open orders,
				// but since this event marks acceptance, we add it if pending or partially filled.
				if order.Status == model.StatusPending || order.Status == model.StatusPartiallyFilled {
					h.openOrders[order.UserID][order.ID] = order
				} else {
					h.orderHistory[order.UserID] = append(h.orderHistory[order.UserID], order)
				}

			case matching.EventOrderCancelled, matching.EventOrderRejected:
				order := event.Data.(*model.Order)
				if userOpen, exists := h.openOrders[order.UserID]; exists {
					delete(userOpen, order.ID)
				}
				h.orderHistory[order.UserID] = append(h.orderHistory[order.UserID], order)

			case matching.EventTrade:
				trade := event.Data.(*model.Trade)
				h.portfolioManager.ProcessTradeUpdates(trade)
				h.tradesHistory[trade.Symbol] = append(h.tradesHistory[trade.Symbol], trade)
				// Limit trades history to last 100
				if len(h.tradesHistory[trade.Symbol]) > 100 {
					h.tradesHistory[trade.Symbol] = h.tradesHistory[trade.Symbol][1:]
				}

			case matching.EventCandleUpdate:
				candle := event.Data.(*model.Candlestick)
				candles := h.candlesMap[candle.Symbol]
				if len(candles) > 0 && candles[len(candles)-1].Timestamp.Equal(candle.Timestamp) {
					candles[len(candles)-1] = candle // Update current candle
				} else {
					h.candlesMap[candle.Symbol] = append(candles, candle)
				}
				// Limit candles history to last 500
				if len(h.candlesMap[candle.Symbol]) > 500 {
					h.candlesMap[candle.Symbol] = h.candlesMap[candle.Symbol][1:]
				}

			case matching.EventBookUpdate:
				// Handled downstream via websockets or active engine coordinator snapshot query.
			}
			
			// Also update open orders if orders got filled due to trades.
			// (Note: the engine emits ORDER_ACCEPTED then TRADE. The trade carries who bought/sold. 
			// We check the order statuses in the orderbook to clean up. But to keep it highly decoupled,
			// the engine could also emit filled statuses. In our engine, we update order.Status in-place.
			// Let's sweep the user's open orders and move any FILLED orders to history.)
			for uID, userOpen := range h.openOrders {
				for oID, o := range userOpen {
					if o.Status == model.StatusFilled || o.Status == model.StatusCancelled || o.Status == model.StatusRejected {
						delete(userOpen, oID)
						h.orderHistory[uID] = append(h.orderHistory[uID], o)
					}
				}
			}

			h.mu.Unlock()
		}
	}()
}

// ----------------------------------------------------------------------------
// AUTHENTICATION
// ----------------------------------------------------------------------------

func (h *APIHandler) HandleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid body"}`, http.StatusBadRequest)
		return
	}

	if req.Username == "" || req.Password == "" {
		http.Error(w, `{"error":"username and password required"}`, http.StatusBadRequest)
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if _, exists := h.dbUsers[req.Username]; exists {
		http.Error(w, `{"error":"user already exists"}`, http.StatusBadRequest)
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, `{"error":"failed to hash password"}`, http.StatusInternalServerError)
		return
	}

	id := atomic.AddInt64(&h.userIDs, 1)
	user := &model.User{
		ID:       id,
		Username: req.Username,
		Balance:  10000.0, // Default initial cash balance of $10,000
	}

	h.dbUsers[req.Username] = user
	h.dbUsersByID[id] = user
	h.userPasswords[req.Username] = string(hash)

	// Add to portfolio manager
	h.portfolioManager.AddUser(user)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "success",
		"user_id": id,
		"balance": user.Balance,
	})
}

func (h *APIHandler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid body"}`, http.StatusBadRequest)
		return
	}

	h.mu.RLock()
	user, userExists := h.dbUsers[req.Username]
	hash, hashExists := h.userPasswords[req.Username]
	h.mu.RUnlock()

	if !userExists || !hashExists {
		http.Error(w, `{"error":"invalid credentials"}`, http.StatusUnauthorized)
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)); err != nil {
		http.Error(w, `{"error":"invalid credentials"}`, http.StatusUnauthorized)
		return
	}

	token, err := GenerateToken(user.ID, user.Username)
	if err != nil {
		http.Error(w, `{"error":"failed to generate token"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "success",
		"token":  token,
		"user":   user,
	})
}

// ----------------------------------------------------------------------------
// TRADING
// ----------------------------------------------------------------------------

func (h *APIHandler) HandlePlaceOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	userInfo := r.Context().Value(UserContextKey).(UserInfo)

	var req struct {
		Symbol    string  `json:"symbol"`
		Side      string  `json:"side"` // "BUY", "SELL"
		Type      string  `json:"type"` // "LIMIT", "MARKET", "STOP"
		Price     float64 `json:"price"`
		Quantity  float64 `json:"quantity"`
		StopPrice float64 `json:"stop_price,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid body"}`, http.StatusBadRequest)
		return
	}

	order := &model.Order{
		ID:        fmt.Sprintf("ORD-%d", atomic.AddInt64(&h.orderIDCounter, 1)),
		UserID:    userInfo.UserID,
		Symbol:    req.Symbol,
		Side:      model.Side(req.Side),
		Type:      model.OrderType(req.Type),
		Price:     req.Price,
		Quantity:  req.Quantity,
		StopPrice: req.StopPrice,
	}

	// 1. Get best ask for risk checks
	bestAsk := 0.0
	snap, err := h.coordinator.GetSnapshot(order.Symbol, 1)
	if err == nil && len(snap.Asks) > 0 {
		bestAsk = snap.Asks[0].Price
	}

	// 2. Pre-trade checks
	if err := h.portfolioManager.PreTradeCheck(order, bestAsk); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"risk check failed: %v"}`, err), http.StatusBadRequest)
		return
	}

	// 3. Dispatch to matching engine coordinator
	if err := h.coordinator.PlaceOrder(order); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"matching engine error: %v"}`, err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(order)
}

func (h *APIHandler) HandleCancelOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	symbol := r.PathValue("symbol")
	orderID := r.PathValue("id")

	if symbol == "" || orderID == "" {
		http.Error(w, `{"error":"symbol and order id parameters required"}`, http.StatusBadRequest)
		return
	}

	success, err := h.coordinator.CancelOrder(symbol, orderID)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"failed to cancel: %v"}`, err), http.StatusInternalServerError)
		return
	}

	if !success {
		http.Error(w, `{"error":"order not found or already executed/cancelled"}`, http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"success","message":"order cancellation request received"}`))
}

func (h *APIHandler) HandleModifyOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	symbol := r.PathValue("symbol")
	orderID := r.PathValue("id")

	var req struct {
		Price    float64 `json:"price"`
		Quantity float64 `json:"quantity"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid body"}`, http.StatusBadRequest)
		return
	}

	err := h.coordinator.ModifyOrder(symbol, orderID, req.Price, req.Quantity)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"failed to modify: %v"}`, err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"success","message":"order modification request accepted"}`))
}

func (h *APIHandler) HandleGetOpenOrders(w http.ResponseWriter, r *http.Request) {
	userInfo := r.Context().Value(UserContextKey).(UserInfo)

	h.mu.RLock()
	userOpen, exists := h.openOrders[userInfo.UserID]
	orders := make([]*model.Order, 0)
	if exists {
		for _, o := range userOpen {
			orders = append(orders, o)
		}
	}
	h.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(orders)
}

func (h *APIHandler) HandleGetOrderHistory(w http.ResponseWriter, r *http.Request) {
	userInfo := r.Context().Value(UserContextKey).(UserInfo)

	h.mu.RLock()
	history, exists := h.orderHistory[userInfo.UserID]
	orders := make([]*model.Order, 0)
	if exists {
		orders = history
	}
	h.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(orders)
}

// ----------------------------------------------------------------------------
// MARKET DATA
// ----------------------------------------------------------------------------

func (h *APIHandler) HandleGetOrderBook(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")
	depthStr := r.URL.Query().Get("depth")
	depth := 20

	if depthStr != "" {
		if d, err := strconv.Atoi(depthStr); err == nil {
			depth = d
		}
	}

	snap, err := h.coordinator.GetSnapshot(symbol, depth)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(snap)
}

func (h *APIHandler) HandleGetTicker(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")

	snap, err := h.coordinator.GetSnapshot(symbol, 1)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusNotFound)
		return
	}

	h.mu.RLock()
	trades := h.tradesHistory[symbol]
	lastPrice := 0.0
	if len(trades) > 0 {
		lastPrice = trades[len(trades)-1].Price
	}
	h.mu.RUnlock()

	bestBid := 0.0
	bestAsk := 0.0
	if len(snap.Bids) > 0 {
		bestBid = snap.Bids[0].Price
	}
	if len(snap.Asks) > 0 {
		bestAsk = snap.Asks[0].Price
	}

	ticker := model.MarketTicker{
		Symbol:    symbol,
		LastPrice: lastPrice,
		High:      bestAsk, // placeholder
		Low:       bestBid, // placeholder
		Timestamp: time.Now(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ticker)
}

func (h *APIHandler) HandleGetCandles(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")

	h.mu.RLock()
	candles, exists := h.candlesMap[symbol]
	list := make([]*model.Candlestick, 0)
	if exists {
		list = candles
	}
	h.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(list)
}

func (h *APIHandler) HandleGetTrades(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")

	h.mu.RLock()
	trades, exists := h.tradesHistory[symbol]
	list := make([]*model.Trade, 0)
	if exists {
		list = trades
	}
	h.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(list)
}

// ----------------------------------------------------------------------------
// PORTFOLIO & LEADERBOARD
// ----------------------------------------------------------------------------

func (h *APIHandler) HandleGetPortfolio(w http.ResponseWriter, r *http.Request) {
	userInfo := r.Context().Value(UserContextKey).(UserInfo)

	balance, positions, totalEquity, err := h.portfolioManager.GetPortfolio(userInfo.UserID)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	// Calculate realized/unrealized PnL
	realizedPnL := 0.0
	unrealizedPnL := 0.0
	for _, pos := range positions {
		realizedPnL += pos.RealizedPnL
		unrealizedPnL += pos.UnrealizedPnL
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"user_id":        userInfo.UserID,
		"username":       userInfo.Username,
		"balance":        balance,
		"positions":      positions,
		"total_equity":   totalEquity,
		"realized_pnl":   realizedPnL,
		"unrealized_pnl": unrealizedPnL,
	})
}

func (h *APIHandler) HandleGetLeaderboard(w http.ResponseWriter, r *http.Request) {
	leaderboard := h.portfolioManager.GetLeaderboard()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(leaderboard)
}

// ----------------------------------------------------------------------------
// ADMIN & SIMULATION CONTROLS
// ----------------------------------------------------------------------------

func (h *APIHandler) HandleAdminControl(w http.ResponseWriter, r *http.Request) {
	// Simple control endpoint
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"success","message":"exchange online"}`))
}
