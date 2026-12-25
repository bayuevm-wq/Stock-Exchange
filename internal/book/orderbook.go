package book

import (
	"container/list"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/antigravity/exchange/internal/model"
)

var (
	ErrOrderNotFound = errors.New("order not found")
	ErrInvalidOrder  = errors.New("invalid order parameters")
)

type OrderBook struct {
	Symbol    string
	bids      *AVLTree
	asks      *AVLTree
	ordersMap map[string]*list.Element // maps OrderID to list element
	bidsMap   map[int64]*Limit         // fast lookup for price level to Limit
	asksMap   map[int64]*Limit         // fast lookup for price level to Limit
	bidOrders int                      // jumlah order yang menunggu per sisi
	askOrders int

	// OnFill dipanggil di goroutine pemilik order book, tepat setelah satu
	// transaksi mengubah maker dan taker. Penerima harus menyalin datanya.
	OnFill func(trade *model.Trade, maker, taker *model.Order)
}

func NewOrderBook(symbol string) *OrderBook {
	return &OrderBook{
		Symbol:    symbol,
		bids:      NewAVLTree(),
		asks:      NewAVLTree(),
		ordersMap: make(map[string]*list.Element),
		bidsMap:   make(map[int64]*Limit),
		asksMap:   make(map[int64]*Limit),
	}
}

// GetSpread returns the bestBid, bestAsk, and the spread.
func (ob *OrderBook) GetSpread() (int64, int64, int64) {
	bestBid := int64(0)
	bestAsk := int64(0)

	if bidLimit := ob.bids.Max(); bidLimit != nil {
		bestBid = bidLimit.Price
	}
	if askLimit := ob.asks.Min(); askLimit != nil {
		bestAsk = askLimit.Price
	}

	spread := int64(0)
	if bestBid > 0 && bestAsk > 0 {
		spread = bestAsk - bestBid
	}

	return bestBid, bestAsk, spread
}

// AddOrder processes an incoming limit or market order and returns generated trades.
func (ob *OrderBook) AddOrder(order *model.Order) ([]*model.Trade, error) {
	if order.Quantity <= 0 {
		return nil, fmt.Errorf("%w: quantity must be positive", ErrInvalidOrder)
	}
	if order.Type == model.OrderTypeLimit && order.PriceCents <= 0 {
		return nil, fmt.Errorf("%w: price must be positive for limit orders", ErrInvalidOrder)
	}

	order.FilledQuantity = 0
	order.Status = model.StatusPending
	if order.CreatedAt.IsZero() {
		order.CreatedAt = now()
	}

	return ob.match(order), nil
}

// Restore memasang lagi order tersimpan tanpa mengosongkan jumlah terisi, status,
// atau waktunya. Kalau harganya bertemu lawan, keduanya dicocokkan.
func (ob *OrderBook) Restore(order *model.Order) []*model.Trade { return ob.match(order) }

func (ob *OrderBook) match(order *model.Order) []*model.Trade {
	if order.Side == model.SideBuy {
		return ob.matchBuyOrder(order)
	}
	return ob.matchSellOrder(order)
}

// withinFill memeriksa harga lawan terhadap rentang harga order.
func withinFill(order *model.Order, price int64) bool {
	return price >= order.MinFillCents && (order.MaxFillCents == 0 || price <= order.MaxFillCents)
}

// now dibulatkan ke mikrodetik, ketelitian yang disimpan database.
func now() time.Time { return time.Now().Truncate(time.Microsecond) }

func (ob *OrderBook) matchBuyOrder(order *model.Order) []*model.Trade {
	var trades []*model.Trade

	// Match against asks (lowest ask first)
matching:
	for order.Quantity-order.FilledQuantity > 0 {
		bestAskLimit := ob.asks.Min()
		if bestAskLimit == nil {
			break // No sellers left
		}

		// For limit orders, we cannot buy if the lowest ask price is higher than our buy price
		if order.Type == model.OrderTypeLimit && bestAskLimit.Price > order.PriceCents {
			break
		}
		// Order market tidak boleh melewati batas yang dananya dikunci.
		if order.Type == model.OrderTypeMarket && order.LimitCents > 0 && bestAskLimit.Price > order.LimitCents {
			break
		}
		// Tertahan pagar: sisanya dibatalkan, supaya book tidak tersilang.
		if !withinFill(order, bestAskLimit.Price) {
			order.Status = model.StatusCancelled
			break
		}

		// Match orders at this price level (FIFO priority)
		elem := bestAskLimit.Orders.Front()
		for elem != nil && order.Quantity-order.FilledQuantity > 0 {
			next := elem.Next()
			matchedOrder := elem.Value.(*model.Order)

			// Tidak boleh bertransaksi dengan diri sendiri: sisa order baru dibatalkan.
			if matchedOrder.UserID == order.UserID {
				order.Status = model.StatusCancelled
				break matching
			}

			remIncoming := order.Quantity - order.FilledQuantity
			remMatched := matchedOrder.Quantity - matchedOrder.FilledQuantity
			execQty := min(remIncoming, remMatched)

			// Execute trade
			trade := &model.Trade{
				ID:            rand.Text(),
				BuyerID:       order.UserID,
				SellerID:      matchedOrder.UserID,
				Symbol:        ob.Symbol,
				PriceCents:    matchedOrder.PriceCents, // Executed at maker's price
				Quantity:      execQty,
				BuyerOrderID:  order.ID,
				SellerOrderID: matchedOrder.ID,
				ExecutedAt:    now(),
			}
			trades = append(trades, trade)

			order.FilledQuantity += execQty
			matchedOrder.FilledQuantity += execQty
			bestAskLimit.TotalQuantity -= execQty

			if matchedOrder.FilledQuantity >= matchedOrder.Quantity {
				matchedOrder.Status = model.StatusFilled
				bestAskLimit.Orders.Remove(elem)
				ob.askOrders--
				delete(ob.ordersMap, matchedOrder.ID)
			} else {
				matchedOrder.Status = model.StatusPartiallyFilled
			}

			if order.FilledQuantity >= order.Quantity {
				order.Status = model.StatusFilled
			} else {
				order.Status = model.StatusPartiallyFilled
			}
			if ob.OnFill != nil {
				ob.OnFill(trade, matchedOrder, order)
			}
			if order.Status == model.StatusFilled {
				break
			}

			elem = next
		}

		// If all orders at this price level are filled, remove the limit node
		if bestAskLimit.Orders.Len() == 0 {
			ob.asks.Remove(bestAskLimit.Price)
			delete(ob.asksMap, bestAskLimit.Price)
		}
	}

	// If the order is a LIMIT order and not fully filled, add it to the bids book
	if order.Status == model.StatusCancelled {
		return trades
	}
	if order.Type == model.OrderTypeLimit && !order.NoRest && order.Quantity-order.FilledQuantity > 0 {
		limit, exists := ob.bidsMap[order.PriceCents]
		if !exists {
			limit = NewLimit(order.PriceCents)
			ob.bids.Insert(order.PriceCents, limit)
			ob.bidsMap[order.PriceCents] = limit
		}
		element := limit.Orders.PushBack(order)
		ob.bidOrders++
		limit.TotalQuantity += (order.Quantity - order.FilledQuantity)
		ob.ordersMap[order.ID] = element
	} else if order.Quantity-order.FilledQuantity > 0 {
		// Sisa order market, atau order yang tidak boleh menunggu, dibatalkan.
		order.Status = model.StatusCancelled
	}

	return trades
}

func (ob *OrderBook) matchSellOrder(order *model.Order) []*model.Trade {
	var trades []*model.Trade

	// Match against bids (highest bid first)
matching:
	for order.Quantity-order.FilledQuantity > 0 {
		bestBidLimit := ob.bids.Max()
		if bestBidLimit == nil {
			break // No buyers left
		}

		// For limit orders, we cannot sell if the highest bid price is lower than our sell price
		if order.Type == model.OrderTypeLimit && bestBidLimit.Price < order.PriceCents {
			break
		}
		// Tertahan pagar: sisanya dibatalkan, supaya book tidak tersilang.
		if !withinFill(order, bestBidLimit.Price) {
			order.Status = model.StatusCancelled
			break
		}

		// Match orders at this price level (FIFO priority)
		elem := bestBidLimit.Orders.Front()
		for elem != nil && order.Quantity-order.FilledQuantity > 0 {
			next := elem.Next()
			matchedOrder := elem.Value.(*model.Order)

			// Tidak boleh bertransaksi dengan diri sendiri: sisa order baru dibatalkan.
			if matchedOrder.UserID == order.UserID {
				order.Status = model.StatusCancelled
				break matching
			}

			remIncoming := order.Quantity - order.FilledQuantity
			remMatched := matchedOrder.Quantity - matchedOrder.FilledQuantity
			execQty := min(remIncoming, remMatched)

			// Execute trade
			trade := &model.Trade{
				ID:            rand.Text(),
				BuyerID:       matchedOrder.UserID,
				SellerID:      order.UserID,
				Symbol:        ob.Symbol,
				PriceCents:    matchedOrder.PriceCents, // Executed at maker's price
				Quantity:      execQty,
				BuyerOrderID:  matchedOrder.ID,
				SellerOrderID: order.ID,
				ExecutedAt:    now(),
			}
			trades = append(trades, trade)

			order.FilledQuantity += execQty
			matchedOrder.FilledQuantity += execQty
			bestBidLimit.TotalQuantity -= execQty

			if matchedOrder.FilledQuantity >= matchedOrder.Quantity {
				matchedOrder.Status = model.StatusFilled
				bestBidLimit.Orders.Remove(elem)
				ob.bidOrders--
				delete(ob.ordersMap, matchedOrder.ID)
			} else {
				matchedOrder.Status = model.StatusPartiallyFilled
			}

			if order.FilledQuantity >= order.Quantity {
				order.Status = model.StatusFilled
			} else {
				order.Status = model.StatusPartiallyFilled
			}
			if ob.OnFill != nil {
				ob.OnFill(trade, matchedOrder, order)
			}
			if order.Status == model.StatusFilled {
				break
			}

			elem = next
		}

		// If all orders at this price level are filled, remove the limit node
		if bestBidLimit.Orders.Len() == 0 {
			ob.bids.Remove(bestBidLimit.Price)
			delete(ob.bidsMap, bestBidLimit.Price)
		}
	}

	// If the order is a LIMIT order and not fully filled, add it to the asks book
	if order.Status == model.StatusCancelled {
		return trades
	}
	if order.Type == model.OrderTypeLimit && !order.NoRest && order.Quantity-order.FilledQuantity > 0 {
		limit, exists := ob.asksMap[order.PriceCents]
		if !exists {
			limit = NewLimit(order.PriceCents)
			ob.asks.Insert(order.PriceCents, limit)
			ob.asksMap[order.PriceCents] = limit
		}
		element := limit.Orders.PushBack(order)
		ob.askOrders++
		limit.TotalQuantity += (order.Quantity - order.FilledQuantity)
		ob.ordersMap[order.ID] = element
	} else if order.Quantity-order.FilledQuantity > 0 {
		// Sisa order market, atau order yang tidak boleh menunggu, dibatalkan.
		order.Status = model.StatusCancelled
	}

	return trades
}

// CancelOrder removes an order from the book. Returns true if successful.
func (ob *OrderBook) CancelOrder(orderID string) bool {
	elem, exists := ob.ordersMap[orderID]
	if !exists {
		return false
	}

	order := elem.Value.(*model.Order)
	remQty := order.Quantity - order.FilledQuantity

	if order.Side == model.SideBuy {
		limit, exists := ob.bidsMap[order.PriceCents]
		if exists {
			limit.Orders.Remove(elem)
			ob.bidOrders--
			limit.TotalQuantity -= remQty
			if limit.Orders.Len() == 0 {
				ob.bids.Remove(order.PriceCents)
				delete(ob.bidsMap, order.PriceCents)
			}
		}
	} else {
		limit, exists := ob.asksMap[order.PriceCents]
		if exists {
			limit.Orders.Remove(elem)
			ob.askOrders--
			limit.TotalQuantity -= remQty
			if limit.Orders.Len() == 0 {
				ob.asks.Remove(order.PriceCents)
				delete(ob.asksMap, order.PriceCents)
			}
		}
	}

	delete(ob.ordersMap, orderID)
	order.Status = model.StatusCancelled
	return true
}

// Counts adalah jumlah order yang menunggu di tiap sisi.
func (ob *OrderBook) Counts() (bids, asks int) { return ob.bidOrders, ob.askOrders }

// Orders mengembalikan salinan semua order yang menunggu di book.
func (ob *OrderBook) Orders() []model.Order {
	orders := make([]model.Order, 0, len(ob.ordersMap))
	for _, elem := range ob.ordersMap {
		orders = append(orders, *elem.Value.(*model.Order))
	}
	return orders
}

// OrdersByUser menghitung order yang menunggu di book per pengguna.
func (ob *OrderBook) OrdersByUser() map[int64]int {
	counts := make(map[int64]int)
	for _, elem := range ob.ordersMap {
		counts[elem.Value.(*model.Order).UserID]++
	}
	return counts
}

// GetSnapshot returns the L2 order book snapshot up to the specified depth.
func (ob *OrderBook) GetSnapshot(depth int) *model.OrderBookSnapshot {
	bids := ob.bids.InOrderReverse()
	asks := ob.asks.InOrder()

	snapshot := &model.OrderBookSnapshot{
		Symbol:    ob.Symbol,
		Bids:      make([]model.PriceLevel, 0, depth),
		Asks:      make([]model.PriceLevel, 0, depth),
		Timestamp: time.Now(),
	}

	for i := 0; i < len(bids) && i < depth; i++ {
		snapshot.Bids = append(snapshot.Bids, model.PriceLevel{
			PriceCents: bids[i].Price,
			Quantity:   bids[i].TotalQuantity,
			Orders:     bids[i].Orders.Len(),
		})
	}

	for i := 0; i < len(asks) && i < depth; i++ {
		snapshot.Asks = append(snapshot.Asks, model.PriceLevel{
			PriceCents: asks[i].Price,
			Quantity:   asks[i].TotalQuantity,
			Orders:     asks[i].Orders.Len(),
		})
	}

	return snapshot
}

// GetOrder returns a pointer to the order if it is in the book.
func (ob *OrderBook) GetOrder(orderID string) (*model.Order, bool) {
	elem, exists := ob.ordersMap[orderID]
	if !exists {
		return nil, false
	}
	return elem.Value.(*model.Order), true
}

// Volume returns total active bids volume and asks volume.
func (ob *OrderBook) TotalVolume() (int64, int64) {
	bidVol := int64(0)
	for _, l := range ob.bidsMap {
		bidVol += l.TotalQuantity
	}
	askVol := int64(0)
	for _, l := range ob.asksMap {
		askVol += l.TotalQuantity
	}
	return bidVol, askVol
}
