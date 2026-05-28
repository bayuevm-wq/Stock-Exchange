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
	EventTrade          EventType = "TRADE"
	EventBookUpdate     EventType = "BOOK_UPDATE"
	EventCandleUpdate   EventType = "CANDLE_UPDATE"
)

type EngineEvent struct {
	Type      EventType   `json:"type"`
	Symbol    string      `json:"symbol"`
	Timestamp time.Time   `json:"timestamp"`
	Data      interface{} `json:"data"`
}

// Commands sent to the symbol engine
type PlaceOrderCmd struct {
	Order *model.Order
	Res   chan error
}

type CancelOrderCmd struct {
	OrderID string
	Res     chan bool
}

type ModifyOrderCmd struct {
	OrderID     string
	NewPrice    float64
	NewQuantity float64
	Res         chan error
}

type Engine struct {
	Symbol     string
	OrderBook  *book.OrderBook
	stopOrders []*model.Order
	inChan     chan interface{}
	eventChan  chan<- *EngineEvent
	lastPrice  float64
	active     bool
	wg         sync.WaitGroup

	// Candlestick tracking
	currCandle *model.Candlestick
	candleMin  int

	// Thread-safe snapshot caching for HTTP reads
	latestSnapshot *model.OrderBookSnapshot
	snapMu         sync.RWMutex
}

func NewEngine(symbol string, eventChan chan<- *EngineEvent) *Engine {
	return &Engine{
		Symbol:     symbol,
		OrderBook:  book.NewOrderBook(symbol),
		stopOrders: make([]*model.Order, 0),
		inChan:     make(chan interface{}, 10000), // High buffer to prevent API blocking
		eventChan:  eventChan,
		active:     false,
	}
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
			c.Res <- e.handlePlaceOrder(c.Order)
		case *CancelOrderCmd:
			c.Res <- e.handleCancelOrder(c.OrderID)
		case *ModifyOrderCmd:
			c.Res <- e.handleModifyOrder(c.OrderID, c.NewPrice, c.NewQuantity)
		}
	}
}

func (e *Engine) handlePlaceOrder(order *model.Order) error {
	// If it's a Stop order, keep it in the stopOrders queue
	if order.Type == model.OrderTypeStop {
		if order.StopPrice <= 0 {
			return errors.New("stop price must be positive for stop orders")
		}
		e.stopOrders = append(e.stopOrders, order)
		order.Status = model.StatusPending
		e.publishEvent(EventOrderAccepted, order)
		return nil
	}

	trades, err := e.OrderBook.AddOrder(order)
	if err != nil {
		order.Status = model.StatusRejected
		e.publishEvent(EventOrderRejected, order)
		return err
	}

	e.publishEvent(EventOrderAccepted, order)
	e.processTradesAndSnapshots(trades, order)
	return nil
}

func (e *Engine) handleCancelOrder(orderID string) bool {
	// Check stop orders first
	for i, order := range e.stopOrders {
		if order.ID == orderID {
			order.Status = model.StatusCancelled
			e.stopOrders = append(e.stopOrders[:i], e.stopOrders[i+1:]...)
			e.publishEvent(EventOrderCancelled, order)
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
		e.publishEvent(EventOrderCancelled, order)
		// Publish book snapshot update
		e.publishSnapshot()
	}
	return success
}

func (e *Engine) handleModifyOrder(orderID string, newPrice, newQuantity float64) error {
	// Cancel and replace
	order, ok := e.OrderBook.GetOrder(orderID)
	if !ok {
		return book.ErrOrderNotFound
	}

	trades, err := e.OrderBook.ModifyOrder(orderID, newPrice, newQuantity)
	if err != nil {
		return err
	}

	// Order cancelled event for old order
	e.publishEvent(EventOrderCancelled, order)

	// Fetch new order status
	newOrder, ok := e.OrderBook.GetOrder(orderID)
	if ok {
		e.publishEvent(EventOrderAccepted, newOrder)
		e.processTradesAndSnapshots(trades, newOrder)
	}

	return nil
}

func (e *Engine) processTradesAndSnapshots(trades []*model.Trade, triggerOrder *model.Order) {
	if len(trades) > 0 {
		for _, trade := range trades {
			e.lastPrice = trade.Price
			e.publishEvent(EventTrade, trade)
			e.updateCandle(trade)
		}
		// Check if stop orders are triggered
		e.checkStopOrders()
	}
	// Publish updated snapshot
	e.publishSnapshot()
}

func (e *Engine) checkStopOrders() {
	var triggered []*model.Order
	var remaining []*model.Order

	for _, order := range e.stopOrders {
		isTriggered := false
		if order.Side == model.SideBuy {
			if e.lastPrice >= order.StopPrice {
				isTriggered = true
			}
		} else {
			if e.lastPrice <= order.StopPrice {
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
		if order.Price > 0 {
			order.Type = model.OrderTypeLimit
		} else {
			order.Type = model.OrderTypeMarket
		}

		trades, err := e.OrderBook.AddOrder(order)
		if err != nil {
			order.Status = model.StatusRejected
			e.publishEvent(EventOrderRejected, order)
			continue
		}

		e.publishEvent(EventOrderAccepted, order)
		e.processTradesAndSnapshots(trades, order)
	}
}

func (e *Engine) updateCandle(trade *model.Trade) {
	tradeTime := trade.ExecutedAt
	minute := tradeTime.Minute()

	if e.currCandle == nil || e.candleMin != minute {
		if e.currCandle != nil {
			// Publish final state of the previous candle
			e.publishEvent(EventCandleUpdate, e.currCandle)
		}
		// Start new 1-minute candle
		e.currCandle = &model.Candlestick{
			Symbol:    e.Symbol,
			Timestamp: tradeTime.Truncate(time.Minute),
			Open:      trade.Price,
			High:      trade.Price,
			Low:       trade.Price,
			Close:     trade.Price,
			Volume:    trade.Quantity,
		}
		e.candleMin = minute
	} else {
		// Update existing candle
		if trade.Price > e.currCandle.High {
			e.currCandle.High = trade.Price
		}
		if trade.Price < e.currCandle.Low {
			e.currCandle.Low = trade.Price
		}
		e.currCandle.Close = trade.Price
		e.currCandle.Volume += trade.Quantity
	}

	// Always publish latest candle progress
	e.publishEvent(EventCandleUpdate, e.currCandle)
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

func (ec *EngineCoordinator) PlaceOrder(order *model.Order) error {
	ec.mu.RLock()
	eng, exists := ec.engines[order.Symbol]
	ec.mu.RUnlock()

	if !exists {
		return fmt.Errorf("%w: %s", ErrEngineNotFound, order.Symbol)
	}

	res := make(chan error, 1)
	cmd := &PlaceOrderCmd{
		Order: order,
		Res:   res,
	}

	select {
	case eng.inChan <- cmd:
		return <-res
	case <-time.After(5 * time.Second):
		return errors.New("timeout placing order to matching engine queue")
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

func (ec *EngineCoordinator) ModifyOrder(symbol, orderID string, newPrice, newQuantity float64) error {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	res := make(chan error, 1)
	cmd := &ModifyOrderCmd{
		OrderID:     orderID,
		NewPrice:    newPrice,
		NewQuantity: newQuantity,
		Res:         res,
	}

	select {
	case eng.inChan <- cmd:
		return <-res
	case <-time.After(5 * time.Second):
		return errors.New("timeout modifying order in matching engine queue")
	}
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
