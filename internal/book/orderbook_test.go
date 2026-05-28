package book

import (
	"testing"

	"github.com/antigravity/exchange/internal/model"
)

func TestAVLTree(t *testing.T) {
	tree := NewAVLTree()

	// Insert elements
	tree.Insert(100.5, NewLimit(100.5))
	tree.Insert(50.0, NewLimit(50.0))
	tree.Insert(150.0, NewLimit(150.0))
	tree.Insert(75.5, NewLimit(75.5))

	if tree.Min().Price != 50.0 {
		t.Errorf("Expected min price 50.0, got %f", tree.Min().Price)
	}

	if tree.Max().Price != 150.0 {
		t.Errorf("Expected max price 150.0, got %f", tree.Max().Price)
	}

	// Remove element
	tree.Remove(50.0)
	if tree.Min().Price != 75.5 {
		t.Errorf("Expected min price 75.5 after removal, got %f", tree.Min().Price)
	}

	// Test search
	limit := tree.Search(100.5)
	if limit == nil || limit.Price != 100.5 {
		t.Errorf("Expected to find limit 100.5")
	}

	limitMissing := tree.Search(999.9)
	if limitMissing != nil {
		t.Errorf("Expected search for missing price to return nil")
	}
}

func TestOrderBook_LimitOrderMatching(t *testing.T) {
	ob := NewOrderBook("AAPL")

	// Place Sell Limit Orders
	s1 := &model.Order{ID: "S1", UserID: 1, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, Price: 150.0, Quantity: 10}
	s2 := &model.Order{ID: "S2", UserID: 2, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, Price: 151.0, Quantity: 5}
	s3 := &model.Order{ID: "S3", UserID: 3, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, Price: 150.0, Quantity: 8} // Same price as S1, should match after S1 (FIFO)

	ob.AddOrder(s1)
	ob.AddOrder(s2)
	ob.AddOrder(s3)

	bestBid, bestAsk, spread := ob.GetSpread()
	if bestBid != 0.0 || bestAsk != 150.0 || spread != 0.0 {
		t.Errorf("Expected Best Ask 150.0, got Bid %f Ask %f Spread %f", bestBid, bestAsk, spread)
	}

	// Place Buy Limit Order that matches partially
	b1 := &model.Order{ID: "B1", UserID: 4, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeLimit, Price: 150.0, Quantity: 12}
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
	if t1.SellerOrderID != "S1" || t1.Quantity != 10.0 || t1.Price != 150.0 {
		t.Errorf("Unexpected trade 1: %+v", t1)
	}
	if t2.SellerOrderID != "S3" || t2.Quantity != 2.0 || t2.Price != 150.0 {
		t.Errorf("Unexpected trade 2: %+v", t2)
	}

	if b1.Status != model.StatusFilled || b1.FilledQuantity != 12.0 {
		t.Errorf("Expected buy order to be filled, got Status=%s, Filled=%f", b1.Status, b1.FilledQuantity)
	}

	s3Actual, ok := ob.GetOrder("S3")
	if !ok || s3Actual.FilledQuantity != 2.0 || s3Actual.Status != model.StatusPartiallyFilled {
		t.Errorf("Expected S3 to be partially filled with 2 shares, got ok=%v, Filled=%f, Status=%s", ok, s3Actual.FilledQuantity, s3Actual.Status)
	}

	_, s1Exists := ob.GetOrder("S1")
	if s1Exists {
		t.Errorf("Expected S1 to be removed from order book")
	}
}

func TestOrderBook_MarketOrder(t *testing.T) {
	ob := NewOrderBook("AAPL")

	// Place Sell Limit Orders
	ob.AddOrder(&model.Order{ID: "S1", UserID: 1, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, Price: 150.0, Quantity: 10})
	ob.AddOrder(&model.Order{ID: "S2", UserID: 2, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, Price: 155.0, Quantity: 5})

	// Place Buy Market Order
	b1 := &model.Order{ID: "B1", UserID: 3, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeMarket, Quantity: 12}
	trades, _ := ob.AddOrder(b1)

	// Should match 10 @ 150.0 and 2 @ 155.0
	if len(trades) != 2 {
		t.Fatalf("Expected 2 trades, got %d", len(trades))
	}

	if trades[0].Price != 150.0 || trades[0].Quantity != 10.0 {
		t.Errorf("Trade 1 wrong: %+v", trades[0])
	}
	if trades[1].Price != 155.0 || trades[1].Quantity != 2.0 {
		t.Errorf("Trade 2 wrong: %+v", trades[1])
	}

	if b1.Status != model.StatusFilled || b1.FilledQuantity != 12.0 {
		t.Errorf("Expected B1 to be filled, got status %s, filled %f", b1.Status, b1.FilledQuantity)
	}
}

func TestOrderBook_CancelOrder(t *testing.T) {
	ob := NewOrderBook("AAPL")

	o1 := &model.Order{ID: "O1", UserID: 1, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeLimit, Price: 100.0, Quantity: 10}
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
	if bestBid != 0.0 {
		t.Errorf("Expected bids tree to be empty, got best bid %f", bestBid)
	}
}
