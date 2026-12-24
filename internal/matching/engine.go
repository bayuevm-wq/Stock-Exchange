package matching

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/antigravity/exchange/internal/book"
	"github.com/antigravity/exchange/internal/model"
)

var (
	ErrEngineNotFound = errors.New("matching engine not found for symbol")
)

type EventType string

const (
	EventOrderAccepted  EventType = "ORDER_ACCEPTED"
	EventOrderCancelled EventType = "ORDER_CANCELLED"
	EventOrderRejected  EventType = "ORDER_REJECTED"
	EventOrderUpdated   EventType = "ORDER_UPDATED"
	EventTrade          EventType = "TRADE"
	EventBookUpdate     EventType = "BOOK_UPDATE"
	EventCandleUpdate   EventType = "CANDLE_UPDATE"
	EventTicker         EventType = "TICKER" // dibuat handler API, bukan engine
)

type EngineEvent struct {
	Type      EventType   `json:"type"`
	Symbol    string      `json:"symbol"`
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data"`
}

// Commands sent to the symbol engine
type PlaceOrderCmd struct {
	Order *model.Order // hanya dibaca; engine bekerja pada salinannya
	Res   chan error
	// Result berisi keadaan order setelah diproses. Aman dibaca setelah Res.
	Result model.Order
}

type CancelOrderCmd struct {
	OrderID string
	Res     chan bool
}

type ModifyOrderCmd struct {
	OrderID       string
	NewPriceCents int64
	NewQuantity   int64
	Res           chan error
}

type countOrdersCmd struct {
	res chan map[int64]int
}

type Engine struct {
	Symbol     string
	OrderBook  *book.OrderBook
	stopOrders []*model.Order
	inChan     chan interface{}
	eventChan  chan<- *EngineEvent
	lastPrice  int64
	active     bool
	wg         sync.WaitGroup

	// Transaksi dari perintah yang sedang diproses, sudah berupa salinan.
	fills []fill

	// Candlestick tracking
	currCandle *model.Candlestick

	// Thread-safe snapshot caching for HTTP reads
	latestSnapshot *model.OrderBookSnapshot
	snapMu         sync.RWMutex
}

type fill struct {
	trade        model.Trade
	maker, taker model.Order
}

func NewEngine(symbol string, eventChan chan<- *EngineEvent) *Engine {
	e := &Engine{
		Symbol:     symbol,
		OrderBook:  book.NewOrderBook(symbol),
		stopOrders: make([]*model.Order, 0),
		inChan:     make(chan interface{}, 10000), // High buffer to prevent API blocking
		eventChan:  eventChan,
		active:     false,
	}
	e.OrderBook.OnFill = func(trade *model.Trade, maker, taker *model.Order) {
		e.fills = append(e.fills, fill{trade: *trade, maker: *maker, taker: *taker})
	}
	return e
}

func (e *Engine) Start() {
	e.active = true
	e.wg.Add(1)
	go e.run()
}

func (e *Engine) Stop() {
	if !e.active {
		return
	}
	e.active = false
	close(e.inChan)
	e.wg.Wait()
}

func (e *Engine) run() {
	defer e.wg.Done()

	for cmd := range e.inChan {
		switch c := cmd.(type) {
		case *PlaceOrderCmd:
			order := *c.Order
			err := e.handlePlaceOrder(&order)
			c.Result = order
			c.Res <- err
		case *CancelOrderCmd:
			c.Res <- e.handleCancelOrder(c.OrderID)
		case *ModifyOrderCmd:
			c.Res <- e.handleModifyOrder(c.OrderID, c.NewPriceCents, c.NewQuantity)
		case *countOrdersCmd:
			c.res <- e.OrderBook.OrdersByUser()
		}
	}
}

func (e *Engine) handlePlaceOrder(order *model.Order) error {
	// If it's a Stop order, keep it in the stopOrders queue
	if order.Type == model.OrderTypeStop {
		if order.StopPriceCents <= 0 {
			return errors.New("stop price must be positive for stop orders")
		}
		e.stopOrders = append(e.stopOrders, order)
		order.Status = model.StatusPending
		e.publishOrder(EventOrderAccepted, order)
		return nil
	}

	return e.execute(order)
}

// execute memasukkan order ke order book lalu mengirim event-nya.
func (e *Engine) execute(order *model.Order) error {
	_, err := e.OrderBook.AddOrder(order)
	fills := e.takeFills()
	if err != nil {
		order.Status = model.StatusRejected
		e.publishOrder(EventOrderRejected, order)
		return err
	}

	e.publishAccepted(order)
	e.publishFills(fills)
	if order.Status == model.StatusCancelled {
		// Sisa order market yang tidak terisi.
		e.publishOrder(EventOrderCancelled, order)
	}
	if len(fills) > 0 {
		// Check if stop orders are triggered
		e.checkStopOrders()
	}
	// Publish updated snapshot
	e.publishSnapshot()
	return nil
}

func (e *Engine) takeFills() []fill {
	fills := e.fills
	e.fills = nil
	return fills
}

// publishAccepted mengirim order dalam keadaan saat diterima, sebelum terisi.
// Pengisiannya menyusul lewat ORDER_UPDATED.
func (e *Engine) publishAccepted(order *model.Order) {
	accepted := *order
	accepted.FilledQuantity = 0
	accepted.Status = model.StatusPending
	e.publishOrder(EventOrderAccepted, &accepted)
}

func (e *Engine) publishFills(fills []fill) {
	for i := range fills {
		f := &fills[i]
		e.snapMu.Lock()
		e.lastPrice = f.trade.PriceCents
		e.snapMu.Unlock()
		trade := f.trade
		e.publishEvent(EventTrade, &trade)
		e.publishOrder(EventOrderUpdated, &f.maker)
		e.publishOrder(EventOrderUpdated, &f.taker)
		e.updateCandle(&trade)
	}
}

func (e *Engine) handleCancelOrder(orderID string) bool {
	// Check stop orders first
	for i, order := range e.stopOrders {
		if order.ID == orderID {
			order.Status = model.StatusCancelled
			e.stopOrders = append(e.stopOrders[:i], e.stopOrders[i+1:]...)
			e.publishOrder(EventOrderCancelled, order)
			return true
		}
	}

	// Try in order book
	order, ok := e.OrderBook.GetOrder(orderID)
	if !ok {
		return false
	}

	success := e.OrderBook.CancelOrder(orderID)
	if success {
		e.publishOrder(EventOrderCancelled, order)
		// Publish book snapshot update
		e.publishSnapshot()
	}
	return success
}

func (e *Engine) handleModifyOrder(orderID string, newPriceCents, newQuantity int64) error {
	// Cancel and replace
	order, ok := e.OrderBook.GetOrder(orderID)
	if !ok {
		return book.ErrOrderNotFound
	}

	_, err := e.OrderBook.ModifyOrder(orderID, newPriceCents, newQuantity)
	fills := e.takeFills()
	if err != nil {
		return err
	}

	// Order cancelled event for old order
	e.publishOrder(EventOrderCancelled, order)

	// Order pengganti ada di book, atau sudah habis terisi.
	newOrder, ok := e.OrderBook.GetOrder(orderID)
	if !ok && len(fills) > 0 {
		newOrder, ok = &fills[len(fills)-1].taker, true
	}
	if ok {
		e.publishAccepted(newOrder)
		e.publishFills(fills)
		if len(fills) > 0 {
			e.checkStopOrders()
		}
		e.publishSnapshot()
	}

	return nil
}

func (e *Engine) checkStopOrders() {
	var triggered []*model.Order
	var remaining []*model.Order

	for _, order := range e.stopOrders {
		isTriggered := false
		if order.Side == model.SideBuy {
			if e.lastPrice >= order.StopPriceCents {
				isTriggered = true
			}
		} else {
			if e.lastPrice <= order.StopPriceCents {
				isTriggered = true
			}
		}

		if isTriggered {
			triggered = append(triggered, order)
		} else {
			remaining = append(remaining, order)
		}
	}

	e.stopOrders = remaining

	for _, order := range triggered {
		// Convert to limit or market order
		if order.PriceCents > 0 {
			order.Type = model.OrderTypeLimit
		} else {
			order.Type = model.OrderTypeMarket
		}

		// Penolakan sudah dikabarkan lewat event.
		_ = e.execute(order)
	}
}

func (e *Engine) updateCandle(trade *model.Trade) {
	// Menit penuh, bukan Minute(): 09:15 dan 10:15 adalah candle berbeda.
	minute := trade.ExecutedAt.Truncate(time.Minute)

	if e.currCandle == nil || !e.currCandle.Timestamp.Equal(minute) {
		if e.currCandle != nil {
			// Publish final state of the previous candle
			e.publishCandle()
		}
		// Start new 1-minute candle
		e.currCandle = &model.Candlestick{
			Symbol:     e.Symbol,
			Timestamp:  minute,
			OpenCents:  trade.PriceCents,
			HighCents:  trade.PriceCents,
			LowCents:   trade.PriceCents,
			CloseCents: trade.PriceCents,
			Volume:     trade.Quantity,
		}
	} else {
		// Update existing candle
		if trade.PriceCents > e.currCandle.HighCents {
			e.currCandle.HighCents = trade.PriceCents
		}
		if trade.PriceCents < e.currCandle.LowCents {
			e.currCandle.LowCents = trade.PriceCents
		}
		e.currCandle.CloseCents = trade.PriceCents
		e.currCandle.Volume += trade.Quantity
	}

	// Always publish latest candle progress
	e.publishCandle()
}

func (e *Engine) publishCandle() {
	candle := *e.currCandle
	e.publishEvent(EventCandleUpdate, &candle)
}

func (e *Engine) publishOrder(t EventType, order *model.Order) {
	orderCopy := *order
	e.publishEvent(t, &orderCopy)
}

func (e *Engine) publishSnapshot() {
	snapshot := e.OrderBook.GetSnapshot(20) // top 20 levels
	e.snapMu.Lock()
	e.latestSnapshot = snapshot
	e.snapMu.Unlock()
	e.publishEvent(EventBookUpdate, snapshot)
}

func (e *Engine) publishEvent(t EventType, data interface{}) {
	e.eventChan <- &EngineEvent{
		Type:      t,
		Symbol:    e.Symbol,
		Timestamp: time.Now(),
		Data:      data,
	}
}

// EngineCoordinator manages all the Symbol Engines
type EngineCoordinator struct {
	engines   map[string]*Engine
	eventChan chan *EngineEvent
	mu        sync.RWMutex
}

func NewEngineCoordinator(symbols []string) (*EngineCoordinator, chan *EngineEvent) {
	eventChan := make(chan *EngineEvent, 100000)
	engines := make(map[string]*Engine)

	for _, s := range symbols {
		engines[s] = NewEngine(s, eventChan)
	}

	return &EngineCoordinator{
		engines:   engines,
		eventChan: eventChan,
	}, eventChan
}

func (ec *EngineCoordinator) Start() {
	ec.mu.Lock()
	defer ec.mu.Unlock()
	for _, e := range ec.engines {
		e.Start()
	}
}

func (ec *EngineCoordinator) Stop() {
	ec.mu.Lock()
	defer ec.mu.Unlock()
	for _, e := range ec.engines {
		e.Stop()
	}
	close(ec.eventChan)
}

// PlaceOrder mengembalikan salinan keadaan order setelah diproses. Objek milik
// pemanggil tidak diubah dan tidak disimpan engine.
func (ec *EngineCoordinator) PlaceOrder(order *model.Order) (model.Order, error) {
	ec.mu.RLock()
	eng, exists := ec.engines[order.Symbol]
	ec.mu.RUnlock()

	if !exists {
		return model.Order{}, fmt.Errorf("%w: %s", ErrEngineNotFound, order.Symbol)
	}

	res := make(chan error, 1)
	cmd := &PlaceOrderCmd{
		Order: order,
		Res:   res,
	}

	select {
	case eng.inChan <- cmd:
		err := <-res
		return cmd.Result, err
	case <-time.After(5 * time.Second):
		return model.Order{}, errors.New("timeout placing order to matching engine queue")
	}
}

func (ec *EngineCoordinator) CancelOrder(symbol, orderID string) (bool, error) {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return false, fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	res := make(chan bool, 1)
	cmd := &CancelOrderCmd{
		OrderID: orderID,
		Res:     res,
	}

	select {
	case eng.inChan <- cmd:
		return <-res, nil
	case <-time.After(5 * time.Second):
		return false, errors.New("timeout cancelling order in matching engine queue")
	}
}

func (ec *EngineCoordinator) ModifyOrder(symbol, orderID string, newPriceCents, newQuantity int64) error {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	res := make(chan error, 1)
	cmd := &ModifyOrderCmd{
		OrderID:       orderID,
		NewPriceCents: newPriceCents,
		NewQuantity:   newQuantity,
		Res:           res,
	}

	select {
	case eng.inChan <- cmd:
		return <-res
	case <-time.After(5 * time.Second):
		return errors.New("timeout modifying order in matching engine queue")
	}
}

// OrdersByUser menghitung order yang menunggu di book, ditanyakan lewat
// goroutine engine.
func (ec *EngineCoordinator) OrdersByUser(symbol string) (map[int64]int, error) {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	cmd := &countOrdersCmd{res: make(chan map[int64]int, 1)}
	eng.inChan <- cmd
	return <-cmd.res, nil
}

func (ec *EngineCoordinator) GetSnapshot(symbol string, depth int) (*model.OrderBookSnapshot, error) {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	// We can safely read snapshot from the engine coordinator or directly because orderbook snapshots copy the tree,
	// but since the order book AVL tree operations are running on the single-thread loop of the engine,
	// reading the tree from another thread could cause race conditions unless we query it through the engine loop,
	// OR we copy it inside the loop and store a pointer to the latest snapshot in the engine struct, updated at every state change.
	// Oh, wait! Updating a "latestSnapshot" field inside the engine loop and letting outer routines read that pointer atomically is highly performant and thread-safe!
	// Let's implement that! That way, reading the order book snapshot is $O(1)$ and never blocks the engine loop.
	// In our `Engine.publishSnapshot()`, we can just fetch the snapshot and update a thread-safe field.
	// But since we are doing `publishSnapshot()` which generates a `BOOK_UPDATE` event, we can also maintain a copy.
	// Let's see: `ob.GetSnapshot(depth)` reads the tree. To avoid data races, we can call it on the engine's command queue,
	// or we can store the latest snapshot in the Engine and read it with a mutex or atomically.
	// Let's modify `Engine` to keep a mutex-protected `latestSnapshot` that is updated inside the loop, and read outside.
	// This is an extremely elegant design!

	// Wait, we can implement that by modifying `Engine` to have a `latestSnapshot *model.OrderBookSnapshot` and a mutex.
	// Let's do that! Let's check how we can add this. We can write a custom getter/setter in the engine.
	return eng.GetLatestSnapshot(), nil
}

// LastTradePrice mengembalikan 0 bila belum pernah ada transaksi.
func (ec *EngineCoordinator) LastTradePrice(symbol string) int64 {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return 0
	}

	eng.snapMu.RLock()
	defer eng.snapMu.RUnlock()
	return eng.lastPrice
}

func (e *Engine) GetLatestSnapshot() *model.OrderBookSnapshot {
	e.snapMu.RLock()
	defer e.snapMu.RUnlock()
	if e.latestSnapshot == nil {
		return &model.OrderBookSnapshot{
			Symbol:    e.Symbol,
			Bids:      []model.PriceLevel{},
			Asks:      []model.PriceLevel{},
			Timestamp: time.Now(),
		}
	}
	return e.latestSnapshot
}
