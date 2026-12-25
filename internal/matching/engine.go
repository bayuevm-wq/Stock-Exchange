package matching

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/antigravity/exchange/internal/book"
	"github.com/antigravity/exchange/internal/model"
)

var (
	ErrEngineNotFound = errors.New("matching engine not found for symbol")
	ErrStopModify     = errors.New("stop order cannot be modified; cancel it and place a new one")
	ErrPriceFence     = errors.New("limit price is too far from the market price")
)

// Ledger menyimpan saldo dan kuncian. Engine memanggilnya di goroutine-nya
// sendiri sebelum membalas perintah, jadi saat balasan sampai ke pemanggil,
// saldo, posisi, dan kuncian sudah final.
type Ledger interface {
	Reserve(order *model.Order, bestAskCents int64) error
	// Activate memberi order STOP yang terpicu tempat baru di antrean.
	Activate(order *model.Order)
	Replace(orderID string, priceCents, quantity int64, states ...*model.Order) error
	ProcessTradeUpdates(trade *model.Trade, orders ...*model.Order)
	Release(orderID string, state ...*model.Order)
}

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
	UserID  int64
	Res     chan bool
}

type ModifyOrderCmd struct {
	OrderID       string
	UserID        int64
	NewPriceCents int64
	NewQuantity   int64
	Res           chan error
}

type replaceOrdersCmd struct {
	userID int64
	cancel []string
	orders []*model.Order // hanya dibaca; engine bekerja pada salinannya
	res    chan error
}

type restoreCmd struct {
	orders    []model.Order // urut menurut Seq
	lastPrice int64
	candles   []model.Candlestick // yang tersimpan, urut naik
	done      chan struct{}
}

type marketPriceCmd struct {
	res chan int64
}

type pingCmd struct {
	res chan struct{}
}

type countOrdersCmd struct {
	res chan map[int64]int
}

type activeOrdersCmd struct {
	res chan []model.Order
}

type Engine struct {
	Symbol     string
	OrderBook  *book.OrderBook
	stopOrders []*model.Order
	inChan     chan interface{}
	eventChan  chan<- *EngineEvent
	ledger     Ledger
	lastPrice  int64
	active     bool
	wg         sync.WaitGroup

	// Transaksi dari perintah yang sedang diproses, sudah berupa salinan.
	fills []fill

	// Candlestick tracking
	currCandle  *model.Candlestick
	candleValue total // jumlah harga kali lembar di candle berjalan

	price    marketPrice
	clock    func() time.Time // waktu untuk harga pasar; tes menggantinya
	botPrice int64            // harga transaksi terakhir yang melibatkan bot

	metrics *engineMetrics

	// Thread-safe snapshot caching for HTTP reads
	latestSnapshot *model.OrderBookSnapshot
	snapMu         sync.RWMutex
}

type fill struct {
	trade        model.Trade
	maker, taker model.Order
}

func NewEngine(symbol string, eventChan chan<- *EngineEvent, ledger Ledger) *Engine {
	e := &Engine{
		Symbol:     symbol,
		OrderBook:  book.NewOrderBook(symbol),
		stopOrders: make([]*model.Order, 0),
		inChan:     make(chan interface{}, 10000), // High buffer to prevent API blocking
		eventChan:  eventChan,
		ledger:     ledger,
		active:     false,
		clock:      time.Now,
		metrics:    newEngineMetrics(symbol),
	}
	e.OrderBook.OnFill = func(trade *model.Trade, maker, taker *model.Order) {
		// Candle dihitung sebelum ledger mencatat, supaya tersimpan bersama
		// transaksinya.
		e.updateCandle(trade)
		e.price.add(e.clock(), trade.PriceCents, trade.Quantity)
		candle := *e.currCandle
		trade.Candle = &candle
		// Diselesaikan saat itu juga, bukan lewat antrean event.
		e.ledger.ProcessTradeUpdates(trade, maker, taker)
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
		e.handle(cmd)
	}
}

// handle memproses satu perintah. Latensi dicatat sebelum balasan dikirim.
func (e *Engine) handle(cmd any) {
	switch c := cmd.(type) {
	case *PlaceOrderCmd:
		order := *c.Order
		var err error
		e.timed(placeLatency, func() { err = e.handlePlaceOrder(&order) })
		c.Result = order
		c.Res <- err
	case *CancelOrderCmd:
		var ok bool
		e.timed(cancelLatency, func() { ok = e.handleCancelOrder(c.UserID, c.OrderID) })
		c.Res <- ok
	case *ModifyOrderCmd:
		var err error
		e.timed(modifyLatency, func() { err = e.handleModifyOrder(c.UserID, c.OrderID, c.NewPriceCents, c.NewQuantity) })
		c.Res <- err
	case *replaceOrdersCmd:
		c.res <- e.handleReplaceOrders(c.userID, c.cancel, c.orders)
	case *restoreCmd:
		e.restorePrice(c.lastPrice, c.candles)
		e.handleRestore(c.orders, c.lastPrice)
		close(c.done)
	case *marketPriceCmd:
		c.res <- e.price.at(e.clock())
	case *pingCmd:
		c.res <- struct{}{}
	case *countOrdersCmd:
		c.res <- e.OrderBook.OrdersByUser()
	case *activeOrdersCmd:
		orders := e.OrderBook.Orders()
		for _, order := range e.stopOrders {
			orders = append(orders, *order)
		}
		c.res <- orders
	}
}

// restorePrice melanjutkan candle terakhir dan harga pasar dari candle tersimpan,
// atau dari harga terakhir kalau tidak ada candle.
func (e *Engine) restorePrice(lastPrice int64, candles []model.Candlestick) {
	e.price.last = lastPrice
	for _, candle := range candles {
		vwap := candle.VWAPCents
		if vwap <= 0 {
			vwap = candle.CloseCents
		}
		// Waktu tiap transaksi tidak disimpan: dianggap di akhir menitnya.
		at := candle.Timestamp.Add(time.Minute - time.Second)
		if now := e.clock(); at.After(now) {
			at = now
		}
		e.price.add(at, vwap, candle.Volume)
		current := candle
		current.VWAPCents = vwap
		e.currCandle, e.candleValue = &current, valueOf(vwap, candle.Volume)
	}
}

// checkPrice menolak order LIMIT yang harganya merugikan pemiliknya lebih dari
// pagar. Order seperti itu bisa menunggu di book dan menghalangi order lain.
func (e *Engine) checkPrice(side model.Side, priceCents int64) error {
	reference := e.price.at(e.clock())
	if reference <= 0 || priceCents <= 0 {
		return nil
	}
	lowestSell, highestBuy := fenceBounds(reference)
	switch {
	case side == model.SideBuy && priceCents > highestBuy:
		return fmt.Errorf("%w: buy price %s is more than %d%% above the market price %s (highest allowed %s)", ErrPriceFence,
			model.FormatCents(priceCents), fencePercent, model.FormatCents(reference), model.FormatCents(highestBuy))
	case side == model.SideSell && priceCents < lowestSell:
		return fmt.Errorf("%w: sell price %s is more than %d%% below the market price %s (lowest allowed %s)", ErrPriceFence,
			model.FormatCents(priceCents), fencePercent, model.FormatCents(reference), model.FormatCents(lowestSell))
	}
	return nil
}

func (e *Engine) handlePlaceOrder(order *model.Order) error {
	// STOP diperiksa saat terpicu, bukan sekarang.
	if order.Type == model.OrderTypeLimit {
		if err := e.checkPrice(order.Side, order.PriceCents); err != nil {
			order.Status = model.StatusRejected
			return err
		}
	}
	if err := e.reserve(order); err != nil {
		return err
	}

	// If it's a Stop order, keep it in the stopOrders queue
	if order.Type == model.OrderTypeStop {
		e.stopOrders = append(e.stopOrders, order)
		order.Status = model.StatusPending
		e.publishOrder(EventOrderAccepted, order)
		return nil
	}

	return e.execute(order)
}

func (e *Engine) reserve(order *model.Order) error {
	// Periksa dan kunci dana atau saham sebelum order berlaku, termasuk STOP.
	_, bestAsk, _ := e.OrderBook.GetSpread()
	// Diisi sebelum Reserve, supaya ikut tersimpan. Order STOP mendapat waktunya
	// saat terpicu.
	if order.Type != model.OrderTypeStop {
		order.CreatedAt = now()
	}
	if err := e.ledger.Reserve(order, bestAsk); err != nil {
		order.Status = model.StatusRejected
		return err
	}
	return nil
}

// execute memasukkan order ke order book, menjalankan order STOP yang terpicu,
// lalu menyiarkan isi book.
func (e *Engine) execute(order *model.Order) error {
	traded, err := e.match(order)
	if err != nil {
		return err
	}
	if traded {
		// Check if stop orders are triggered
		e.checkStopOrders()
	}
	// Publish updated snapshot
	e.publishSnapshot()
	return nil
}

// fence membatasi harga lawan yang boleh diambil order, dari harga pasar saat
// order mulai diproses. Harga yang menguntungkan pemesan selalu boleh. Sebelum
// ada harga sama sekali, beli sudah dibatasi dana yang dikunci, dan jual memakai
// bid terbaik sebagai acuan.
func (e *Engine) fence(order *model.Order) {
	reference := e.price.at(e.clock())
	if reference <= 0 && order.Side == model.SideSell {
		reference, _, _ = e.OrderBook.GetSpread()
	}
	if reference <= 0 {
		return
	}
	lowestSell, highestBuy := fenceBounds(reference)
	if order.Side == model.SideSell {
		order.MinFillCents = max(order.MinFillCents, lowestSell)
	} else if order.MaxFillCents == 0 || highestBuy < order.MaxFillCents {
		order.MaxFillCents = highestBuy
	}
}

// match mencocokkan order dengan book dan mengirim event order serta
// transaksinya. traded berarti harga terakhir mungkin berubah.
func (e *Engine) match(order *model.Order) (traded bool, err error) {
	e.fence(order)
	_, err = e.OrderBook.AddOrder(order)
	fills := e.takeFills()
	if err != nil {
		order.Status = model.StatusRejected
		e.ledger.Release(order.ID, order)
		e.publishOrder(EventOrderRejected, order)
		return false, err
	}

	e.publishAccepted(order)
	e.publishFills(fills)
	if order.Status == model.StatusCancelled {
		// Sisa yang hangus: order market, tertahan pagar, atau bertemu order sendiri.
		e.ledger.Release(order.ID, order)
		e.publishOrder(EventOrderCancelled, order)
	}
	return len(fills) > 0, nil
}

// handleReplaceOrders membatalkan order lama dan memasang order baru dalam satu
// perintah. Order STOP baru dijalankan dan book baru disiarkan sesudah semuanya
// terpasang, jadi tidak ada yang melihat book setengah jadi.
func (e *Engine) handleReplaceOrders(userID int64, cancel []string, orders []*model.Order) error {
	for _, orderID := range cancel {
		e.cancel(userID, orderID)
	}
	var errs []error
	traded := false
	for _, request := range orders {
		order := *request
		if order.Type != model.OrderTypeLimit || order.Symbol != e.Symbol {
			errs = append(errs, book.ErrInvalidOrder)
			continue
		}
		// Tiap kuotasi dicatat sendiri; pembatalan dan siaran book bersama tidak ikut.
		e.timed(quoteLatency, func() {
			if err := e.reserve(&order); err != nil {
				errs = append(errs, err)
				return
			}
			filled, err := e.match(&order)
			if err != nil {
				errs = append(errs, err)
			}
			traded = traded || filled
		})
	}
	if traded {
		e.checkStopOrders()
	}
	e.publishSnapshot()
	return errors.Join(errs...)
}

func (e *Engine) isBot(userID int64) bool {
	bots, ok := e.ledger.(interface{ IsBot(int64) bool })
	return ok && bots.IsBot(userID)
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
		if e.isBot(f.trade.BuyerID) || e.isBot(f.trade.SellerID) {
			e.botPrice = f.trade.PriceCents
		}
		e.snapMu.Unlock()
		trade := f.trade
		e.publishEvent(EventTrade, &trade)
		e.publishOrder(EventOrderUpdated, &f.maker)
		e.publishOrder(EventOrderUpdated, &f.taker)
		candle := *trade.Candle
		e.publishEvent(EventCandleUpdate, &candle)
	}
}

func (e *Engine) handleCancelOrder(userID int64, orderID string) bool {
	success, fromBook := e.cancel(userID, orderID)
	if fromBook {
		// Publish book snapshot update
		e.publishSnapshot()
	}
	return success
}

// cancel membatalkan satu order milik userID. fromBook berarti isi book berubah.
func (e *Engine) cancel(userID int64, orderID string) (success, fromBook bool) {
	// Check stop orders first
	for i, order := range e.stopOrders {
		if order.ID == orderID {
			if order.UserID != userID {
				return false, false
			}
			order.Status = model.StatusCancelled
			e.stopOrders = append(e.stopOrders[:i], e.stopOrders[i+1:]...)
			e.ledger.Release(orderID, order)
			e.publishOrder(EventOrderCancelled, order)
			return true, false
		}
	}

	// Try in order book
	order, ok := e.OrderBook.GetOrder(orderID)
	if !ok || order.UserID != userID {
		return false, false
	}

	success = e.OrderBook.CancelOrder(orderID)
	if success {
		e.ledger.Release(orderID, order)
		e.publishOrder(EventOrderCancelled, order)
	}
	return success, success
}

// handleModifyOrder mengganti order: cek pemilik, tukar kuncian, baru ganti
// ordernya. Kegagalan di dua langkah pertama tidak menyentuh order lama.
func (e *Engine) handleModifyOrder(userID int64, orderID string, newPriceCents, newQuantity int64) error {
	for _, stop := range e.stopOrders {
		if stop.ID == orderID && stop.UserID == userID {
			return ErrStopModify
		}
	}
	order, ok := e.OrderBook.GetOrder(orderID)
	if !ok || order.UserID != userID {
		return book.ErrOrderNotFound
	}
	if err := e.checkPrice(order.Side, newPriceCents); err != nil {
		return err
	}
	// Cancel and replace: order pengganti antre dari belakang.
	old := *order
	old.Status = model.StatusCancelled
	replacement := *order
	replacement.Revision++
	replacement.MinFillCents, replacement.MaxFillCents = 0, 0
	replacement.FilledQuantity, replacement.Status, replacement.CreatedAt = 0, model.StatusPending, now()
	replacement.PriceCents, replacement.Quantity = newPriceCents, newQuantity
	if replacement.Side == model.SideBuy {
		replacement.LimitCents = newPriceCents
	}
	if err := e.ledger.Replace(orderID, newPriceCents, newQuantity, &old, &replacement); err != nil {
		return err
	}
	e.OrderBook.CancelOrder(orderID)
	// Order cancelled event for old order
	e.publishOrder(EventOrderCancelled, order)
	return e.execute(&replacement)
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
			// Harga limit di luar pagar: isi yang bisa, sisanya tidak menunggu.
			order.NoRest = e.checkPrice(order.Side, order.PriceCents) != nil
		} else {
			order.Type = model.OrderTypeMarket
		}

		order.CreatedAt = now()
		e.ledger.Activate(order)

		// Penolakan sudah dikabarkan lewat event.
		_ = e.execute(order)
	}
}

// handleRestore memasang lagi order aktif tersimpan, menurut urutan antreannya.
// Pemasangan lewat jalur pencocokan menuntaskan perintah yang terpotong saat
// server mati, jadi book tidak pernah tersilang.
func (e *Engine) handleRestore(orders []model.Order, lastPrice int64) {
	e.snapMu.Lock()
	e.lastPrice = lastPrice
	e.snapMu.Unlock()

	traded := false
	for i := range orders {
		order := orders[i]
		switch order.Type {
		case model.OrderTypeStop:
			e.stopOrders = append(e.stopOrders, &order)
		case model.OrderTypeMarket:
			// Terputus di tengah jalan: sisanya hangus, tidak menunggu di book.
			order.Status = model.StatusCancelled
			e.ledger.Release(order.ID, &order)
			e.publishOrder(EventOrderCancelled, &order)
		default:
			// Hanya yang bertemu lawan yang mengambil likuiditas di sini.
			e.fence(&order)
			e.OrderBook.Restore(&order)
			if fills := e.takeFills(); len(fills) > 0 {
				traded = true
				e.publishFills(fills)
			}
			if order.Status == model.StatusCancelled {
				e.ledger.Release(order.ID, &order)
				e.publishOrder(EventOrderCancelled, &order)
			}
		}
	}
	if traded {
		e.checkStopOrders()
	}
	e.publishSnapshot()
}

func now() time.Time { return time.Now().Truncate(time.Microsecond) }

func (e *Engine) updateCandle(trade *model.Trade) {
	// Menit penuh, bukan Minute(): 09:15 dan 10:15 adalah candle berbeda.
	minute := trade.ExecutedAt.Truncate(time.Minute)

	// Jam yang mundur tidak membuka lagi menit lama: transaksinya masuk ke candle
	// yang sedang berjalan.
	if e.currCandle == nil || minute.After(e.currCandle.Timestamp) {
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
		e.candleValue = total{}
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
	e.candleValue = e.candleValue.add(valueOf(trade.PriceCents, trade.Quantity))
	e.currCandle.VWAPCents = e.candleValue.average(e.currCandle.Volume)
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
	// Semua perubahan book berakhir di sini.
	e.reportBook()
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

func NewEngineCoordinator(symbols []string, ledger Ledger) (*EngineCoordinator, chan *EngineEvent) {
	eventChan := make(chan *EngineEvent, 100000)
	engines := make(map[string]*Engine)

	for _, s := range symbols {
		engines[s] = NewEngine(s, eventChan, ledger)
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

// CancelOrder hanya membatalkan order milik userID.
func (ec *EngineCoordinator) CancelOrder(symbol, orderID string, userID int64) (bool, error) {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return false, fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	res := make(chan bool, 1)
	cmd := &CancelOrderCmd{
		OrderID: orderID,
		UserID:  userID,
		Res:     res,
	}

	select {
	case eng.inChan <- cmd:
		return <-res, nil
	case <-time.After(5 * time.Second):
		return false, errors.New("timeout cancelling order in matching engine queue")
	}
}

// ModifyOrder hanya mengubah order milik userID.
func (ec *EngineCoordinator) ModifyOrder(symbol, orderID string, userID, newPriceCents, newQuantity int64) error {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	res := make(chan error, 1)
	cmd := &ModifyOrderCmd{
		OrderID:       orderID,
		UserID:        userID,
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

// ReplaceOrders membatalkan order cancel milik userID dan memasang orders (LIMIT,
// milik userID, saham symbol) dalam satu perintah engine.
func (ec *EngineCoordinator) ReplaceOrders(symbol string, userID int64, cancel []string, orders []*model.Order) error {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	cmd := &replaceOrdersCmd{userID: userID, cancel: cancel, orders: orders, res: make(chan error, 1)}
	select {
	case eng.inChan <- cmd:
		return <-cmd.res
	case <-time.After(5 * time.Second):
		return errors.New("timeout replacing orders in matching engine queue")
	}
}

// Ping memastikan setiap engine masih memproses perintah sebelum ctx berakhir.
func (ec *EngineCoordinator) Ping(ctx context.Context) error {
	ec.mu.RLock()
	defer ec.mu.RUnlock()

	for symbol, eng := range ec.engines {
		cmd := &pingCmd{res: make(chan struct{}, 1)}
		select {
		case eng.inChan <- cmd:
		case <-ctx.Done():
			return fmt.Errorf("engine %s: %w", symbol, ctx.Err())
		}
		select {
		case <-cmd.res:
		case <-ctx.Done():
			return fmt.Errorf("engine %s: %w", symbol, ctx.Err())
		}
	}
	return nil
}

// Restore memasang lagi order aktif (urut menurut Seq) dan harga terakhir tiap
// saham, dan melanjutkan candle terakhirnya. Dipanggil sesudah Start dan sebelum ada perintah lain.
func (ec *EngineCoordinator) Restore(orders []model.Order, lastPrices map[string]int64, candles []model.Candlestick) error {
	ec.mu.RLock()
	defer ec.mu.RUnlock()

	bySymbol := make(map[string][]model.Order)
	for _, order := range orders {
		if _, exists := ec.engines[order.Symbol]; !exists {
			return fmt.Errorf("%w: %s", ErrEngineNotFound, order.Symbol)
		}
		bySymbol[order.Symbol] = append(bySymbol[order.Symbol], order)
	}
	// Hanya rentang harga pasar sebelum candle terakhir tiap saham yang dipakai.
	recent := make(map[string][]model.Candlestick)
	for _, candle := range candles { // urut naik per saham
		kept := append(recent[candle.Symbol], candle)
		for candle.Timestamp.Sub(kept[0].Timestamp) >= priceWindow {
			kept = kept[1:]
		}
		recent[candle.Symbol] = kept
	}
	for symbol, eng := range ec.engines {
		cmd := &restoreCmd{orders: bySymbol[symbol], lastPrice: lastPrices[symbol], candles: recent[symbol], done: make(chan struct{})}
		eng.inChan <- cmd
		<-cmd.done
	}
	return nil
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

// ActiveOrders mengembalikan salinan semua order yang menunggu di book dan
// semua order STOP, ditanyakan lewat goroutine engine.
func (ec *EngineCoordinator) ActiveOrders(symbol string) ([]model.Order, error) {
	ec.mu.RLock()
	eng, exists := ec.engines[symbol]
	ec.mu.RUnlock()

	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrEngineNotFound, symbol)
	}

	cmd := &activeOrdersCmd{res: make(chan []model.Order, 1)}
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

// MarketPrice adalah rata-rata harga tertimbang volume dari transaksi 5 menit
// terakhir, atau nilai terakhirnya kalau tidak ada transaksi; 0 bila belum pernah
// ada harga. Pagar harga dihitung dari nilai ini.
func (ec *EngineCoordinator) MarketPrice(symbol string) int64 {
	ec.mu.RLock()
	defer ec.mu.RUnlock()
	eng, exists := ec.engines[symbol]
	if !exists {
		return 0
	}
	cmd := &marketPriceCmd{res: make(chan int64, 1)}
	eng.inChan <- cmd
	return <-cmd.res
}

// LastBotPrice adalah harga transaksi terakhir yang melibatkan bot; 0 bila belum
// ada. Transaksi antar-pengguna tidak mengubahnya.
func (ec *EngineCoordinator) LastBotPrice(symbol string) int64 {
	ec.mu.RLock()
	defer ec.mu.RUnlock()
	eng, exists := ec.engines[symbol]
	if !exists {
		return 0
	}
	eng.snapMu.RLock()
	defer eng.snapMu.RUnlock()
	return eng.botPrice
}

// SetClock mengganti waktu yang dipakai harga pasar, supaya simulasi berjam-jam
// bisa dijalankan dalam hitungan detik. Dipanggil sebelum Start.
func (ec *EngineCoordinator) SetClock(clock func() time.Time) {
	for _, eng := range ec.engines {
		eng.clock = clock
	}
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
