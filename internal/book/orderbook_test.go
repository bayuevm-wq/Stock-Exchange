package book

import (
	"testing"

	"github.com/antigravity/exchange/internal/model"
)

func TestAVLTree(t *testing.T) {
	tree := NewAVLTree()

	// Insert elements
	tree.Insert(10050, NewLimit(10050))
	tree.Insert(5000, NewLimit(5000))
	tree.Insert(15000, NewLimit(15000))
	tree.Insert(7550, NewLimit(7550))

	if tree.Min().Price != 5000 {
		t.Errorf("Expected min price 5000, got %d", tree.Min().Price)
	}

	if tree.Max().Price != 15000 {
		t.Errorf("Expected max price 15000, got %d", tree.Max().Price)
	}

	// Remove element
	tree.Remove(5000)
	if tree.Min().Price != 7550 {
		t.Errorf("Expected min price 7550 after removal, got %d", tree.Min().Price)
	}

	// Test search
	limit := tree.Search(10050)
	if limit == nil || limit.Price != 10050 {
		t.Errorf("Expected to find limit 10050")
	}

	limitMissing := tree.Search(99990)
	if limitMissing != nil {
		t.Errorf("Expected search for missing price to return nil")
	}
}

func TestOrderBook_LimitOrderMatching(t *testing.T) {
	ob := NewOrderBook("AAPL")

	// Place Sell Limit Orders
	s1 := &model.Order{ID: "S1", UserID: 1, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 15000, Quantity: 10}
	s2 := &model.Order{ID: "S2", UserID: 2, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 15100, Quantity: 5}
	s3 := &model.Order{ID: "S3", UserID: 3, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 15000, Quantity: 8} // Same price as S1, should match after S1 (FIFO)

	ob.AddOrder(s1)
	ob.AddOrder(s2)
	ob.AddOrder(s3)

	bestBid, bestAsk, spread := ob.GetSpread()
	if bestBid != 0 || bestAsk != 15000 || spread != 0 {
		t.Errorf("Expected Best Ask 15000, got Bid %d Ask %d Spread %d", bestBid, bestAsk, spread)
	}

	// Place Buy Limit Order that matches partially
	b1 := &model.Order{ID: "B1", UserID: 4, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeLimit, PriceCents: 15000, Quantity: 12}
	trades, err := ob.AddOrder(b1)
	if err != nil {
		t.Fatalf("AddOrder failed: %v", err)
	}

	// Should execute 2 trades:
	// 1. 10 shares against S1 @ 150.0
	// 2. 2 shares against S3 @ 150.0 (due to FIFO priority S1 was first, then S3)
	if len(trades) != 2 {
		t.Fatalf("Expected 2 trades, got %d", len(trades))
	}

	t1, t2 := trades[0], trades[1]
	if t1.SellerOrderID != "S1" || t1.Quantity != 10 || t1.PriceCents != 15000 {
		t.Errorf("Unexpected trade 1: %+v", t1)
	}
	if t2.SellerOrderID != "S3" || t2.Quantity != 2 || t2.PriceCents != 15000 {
		t.Errorf("Unexpected trade 2: %+v", t2)
	}

	if b1.Status != model.StatusFilled || b1.FilledQuantity != 12 {
		t.Errorf("Expected buy order to be filled, got Status=%s, Filled=%d", b1.Status, b1.FilledQuantity)
	}

	s3Actual, ok := ob.GetOrder("S3")
	if !ok || s3Actual.FilledQuantity != 2 || s3Actual.Status != model.StatusPartiallyFilled {
		t.Errorf("Expected S3 to be partially filled with 2 shares, got ok=%v, Filled=%d, Status=%s", ok, s3Actual.FilledQuantity, s3Actual.Status)
	}

	_, s1Exists := ob.GetOrder("S1")
	if s1Exists {
		t.Errorf("Expected S1 to be removed from order book")
	}
}

func TestOrderBook_MarketOrder(t *testing.T) {
	ob := NewOrderBook("AAPL")

	// Place Sell Limit Orders
	ob.AddOrder(&model.Order{ID: "S1", UserID: 1, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 15000, Quantity: 10})
	ob.AddOrder(&model.Order{ID: "S2", UserID: 2, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 15500, Quantity: 5})

	// Place Buy Market Order
	b1 := &model.Order{ID: "B1", UserID: 3, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeMarket, Quantity: 12}
	trades, _ := ob.AddOrder(b1)

	// Should match 10 @ 150.0 and 2 @ 155.0
	if len(trades) != 2 {
		t.Fatalf("Expected 2 trades, got %d", len(trades))
	}

	if trades[0].PriceCents != 15000 || trades[0].Quantity != 10 {
		t.Errorf("Trade 1 wrong: %+v", trades[0])
	}
	if trades[1].PriceCents != 15500 || trades[1].Quantity != 2 {
		t.Errorf("Trade 2 wrong: %+v", trades[1])
	}

	if b1.Status != model.StatusFilled || b1.FilledQuantity != 12 {
		t.Errorf("Expected B1 to be filled, got status %s, filled %d", b1.Status, b1.FilledQuantity)
	}
}

func TestOrderBook_CancelOrder(t *testing.T) {
	ob := NewOrderBook("AAPL")

	o1 := &model.Order{ID: "O1", UserID: 1, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeLimit, PriceCents: 10000, Quantity: 10}
	ob.AddOrder(o1)

	_, ok := ob.GetOrder("O1")
	if !ok {
		t.Fatalf("Expected order to be in book")
	}

	cancelled := ob.CancelOrder("O1")
	if !cancelled {
		t.Errorf("CancelOrder failed")
	}

	_, ok = ob.GetOrder("O1")
	if ok {
		t.Errorf("Expected order to be removed from book")
	}

	bestBid, _, _ := ob.GetSpread()
	if bestBid != 0 {
		t.Errorf("Expected bids tree to be empty, got best bid %d", bestBid)
	}
}
