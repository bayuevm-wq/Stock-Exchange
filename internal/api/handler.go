package api

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/antigravity/exchange/internal/book"
	"github.com/antigravity/exchange/internal/market"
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

	// History and open orders cache
	openOrders    map[int64]map[string]*model.Order // UserID -> OrderID -> Order
	orderHistory  map[int64][]*model.Order          // UserID -> Orders list
	tradesHistory map[string][]*model.Trade         // Symbol -> Trades list
	candlesMap    map[string][]*model.Candlestick   // Symbol -> Candles list

	tickers *market.Tracker

	// Publish meneruskan event ke siaran WebSocket sesudah cache di atas
	// diperbarui, supaya klien yang memuat ulang mendapat data terbaru.
	// Diisi sebelum StartEventConsumer.
	Publish func(*matching.EngineEvent)

	bootID string

	mu sync.RWMutex
}

// Tickers mengembalikan ticker semua saham yang sudah bertransaksi.
func (h *APIHandler) Tickers() []model.MarketTicker {
	return h.tickers.All()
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
		tickers:          market.NewTracker(),
		bootID:           rand.Text(),
	}

	// Create a default system admin/sim bot user
	admin := &model.User{ID: 1, Username: "admin", BalanceCents: 10_000_000_000, IsAdmin: true} // $100 juta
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
			var ticker *matching.EngineEvent
			h.mu.Lock()

			switch event.Type {
			// Order di event adalah salinan: simpan penggantinya, jangan diubah.
			case matching.EventOrderAccepted:
				h.storeOrder(event.Data.(*model.Order))

			case matching.EventOrderUpdated, matching.EventOrderCancelled, matching.EventOrderRejected:
				h.storeOrder(event.Data.(*model.Order))

			case matching.EventTrade:
				trade := event.Data.(*model.Trade)
				ticker = &matching.EngineEvent{
					Type:      matching.EventTicker,
					Symbol:    trade.Symbol,
					Timestamp: event.Timestamp,
					Data:      h.tickers.Add(*trade),
				}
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

			h.mu.Unlock()

			if h.Publish != nil {
				h.Publish(event)
				if ticker != nil {
					h.Publish(ticker)
				}
			}
		}
	}()
}

// storeOrder menaruh order di daftar terbuka, atau memindahkannya ke riwayat
// bila statusnya sudah final. Order bot tidak disimpan: jumlahnya tumbuh tanpa
// batas dan tidak ada yang membacanya. Pemanggil memegang h.mu.
func (h *APIHandler) storeOrder(order *model.Order) {
	if h.portfolioManager.IsBot(order.UserID) {
		return
	}
	switch order.Status {
	case model.StatusPending, model.StatusPartiallyFilled:
		if h.openOrders[order.UserID] == nil {
			h.openOrders[order.UserID] = make(map[string]*model.Order)
		}
		h.openOrders[order.UserID][order.ID] = order
	default:
		delete(h.openOrders[order.UserID], order.ID)
		h.orderHistory[order.UserID] = append(h.orderHistory[order.UserID], order)
	}
}

// writeError mengirim pesan error sebagai JSON yang sah, apa pun isinya.
func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": message})
}

// writeOrderError memilih status HTTP untuk penolakan dari engine atau modul risiko.
func writeOrderError(w http.ResponseWriter, err error) {
	for _, clientError := range []error{
		risk.ErrInsufficientBalance, risk.ErrInsufficientPosition, risk.ErrNoLiquidity,
		risk.ErrInvalidSide, risk.ErrInvalidType, risk.ErrMarketPrice, risk.ErrInvalidQuantity,
		risk.ErrOrderExceedsLimit, risk.ErrInvalidOrderPrice, matching.ErrStopModify,
	} {
		if errors.Is(err, clientError) {
			writeError(w, http.StatusBadRequest, "risk check failed: "+err.Error())
			return
		}
	}
	if errors.Is(err, book.ErrOrderNotFound) || errors.Is(err, matching.ErrEngineNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusInternalServerError, "matching engine error: "+err.Error())
}

// decodeBody menolak kolom yang tidak dikenal, supaya klien lama yang masih
// mengirim "price" mendapat error yang jelas, bukan order dengan harga 0.
func decodeBody(w http.ResponseWriter, r *http.Request, into any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return false
	}
	return true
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

	if !decodeBody(w, r, &req) {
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
		ID:           id,
		Username:     req.Username,
		BalanceCents: 1_000_000, // Default initial cash balance of $10,000
	}

	h.dbUsers[req.Username] = user
	h.dbUsersByID[id] = user
	h.userPasswords[req.Username] = string(hash)

	balance := user.BalanceCents

	// Add to portfolio manager. Sesudah ini saldo hanya boleh dibaca lewat manager.
	h.portfolioManager.AddUser(user)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":        "success",
		"user_id":       id,
		"balance_cents": balance,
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

	if !decodeBody(w, r, &req) {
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

	token, err := GenerateToken(user.ID, user.Username, h.bootID)
	if err != nil {
		http.Error(w, `{"error":"failed to generate token"}`, http.StatusInternalServerError)
		return
	}

	current, ok := h.portfolioManager.GetUser(user.ID)
	if !ok {
		http.Error(w, `{"error":"user not found"}`, http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "success",
		"token":  token,
		"user":   current,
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
		Symbol         string `json:"symbol"`
		Side           string `json:"side"` // "BUY", "SELL"
		Type           string `json:"type"` // "LIMIT", "MARKET", "STOP"
		PriceCents     int64  `json:"price_cents"`
		Quantity       int64  `json:"quantity"`
		StopPriceCents int64  `json:"stop_price_cents,omitempty"`
	}

	if !decodeBody(w, r, &req) {
		return
	}

	order := &model.Order{
		ID:             rand.Text(),
		UserID:         userInfo.UserID,
		Symbol:         req.Symbol,
		Side:           model.Side(req.Side),
		Type:           model.OrderType(req.Type),
		PriceCents:     req.PriceCents,
		Quantity:       req.Quantity,
		StopPriceCents: req.StopPriceCents,
	}

	// Bentuk order diperiksa di sini; saldo diperiksa dan dikunci di engine.
	if err := risk.ValidateOrder(order); err != nil {
		writeOrderError(w, err)
		return
	}
	placed, err := h.coordinator.PlaceOrder(order)
	if err != nil {
		writeOrderError(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(placed)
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

	userInfo := r.Context().Value(UserContextKey).(UserInfo)
	success, err := h.coordinator.CancelOrder(symbol, orderID, userInfo.UserID)
	if err != nil {
		writeOrderError(w, err)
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
		PriceCents int64 `json:"price_cents"`
		Quantity   int64 `json:"quantity"`
	}

	if !decodeBody(w, r, &req) {
		return
	}

	// Hanya order LIMIT yang menunggu di book, jadi harga wajib diisi.
	if err := risk.ValidateAmounts(model.OrderTypeLimit, req.Quantity, req.PriceCents, 0); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	userInfo := r.Context().Value(UserContextKey).(UserInfo)
	if err := h.coordinator.ModifyOrder(symbol, orderID, userInfo.UserID, req.PriceCents, req.Quantity); err != nil {
		writeOrderError(w, err)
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
	orders := append([]*model.Order{}, h.orderHistory[userInfo.UserID]...)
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
			depth = min(max(d, 1), 20)
		}
	}

	snap, err := h.coordinator.GetSnapshot(symbol, depth)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusNotFound)
		return
	}

	// Snapshot dipakai bersama: potong salinannya, bukan aslinya.
	view := *snap
	view.Bids = view.Bids[:min(depth, len(view.Bids))]
	view.Asks = view.Asks[:min(depth, len(view.Asks))]

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(view)
}

func (h *APIHandler) HandleGetTicker(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")

	if _, err := h.coordinator.GetSnapshot(symbol, 1); err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(h.tickers.Ticker(symbol))
}

func (h *APIHandler) HandleGetCandles(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")

	h.mu.RLock()
	list := append([]*model.Candlestick{}, h.candlesMap[symbol]...)
	h.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(list)
}

func (h *APIHandler) HandleGetTrades(w http.ResponseWriter, r *http.Request) {
	symbol := r.PathValue("symbol")

	h.mu.RLock()
	list := append([]*model.Trade{}, h.tradesHistory[symbol]...)
	h.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(list)
}

// ----------------------------------------------------------------------------
// PORTFOLIO & LEADERBOARD
// ----------------------------------------------------------------------------

func (h *APIHandler) HandleGetPortfolio(w http.ResponseWriter, r *http.Request) {
	userInfo := r.Context().Value(UserContextKey).(UserInfo)

	account, err := h.portfolioManager.GetAccount(userInfo.UserID)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusInternalServerError)
		return
	}

	// Calculate realized/unrealized PnL
	var realizedPnL, unrealizedPnL int64
	for _, pos := range account.Positions {
		realizedPnL += pos.RealizedPnLCents
		unrealizedPnL += pos.UnrealizedPnLCents
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"user_id":              userInfo.UserID,
		"username":             userInfo.Username,
		"balance_cents":        account.BalanceCents,
		"reserved_cents":       account.ReservedCents,
		"positions":            account.Positions,
		"total_equity_cents":   account.TotalEquityCents,
		"realized_pnl_cents":   realizedPnL,
		"unrealized_pnl_cents": unrealizedPnL,
	})
}

func (h *APIHandler) HandleGetLeaderboard(w http.ResponseWriter, r *http.Request) {
	leaderboard := h.portfolioManager.GetLeaderboard()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(leaderboard)
}
