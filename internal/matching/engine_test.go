package matching

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/model"
)

func TestEngine_LimitAndStopOrders(t *testing.T) {
	eventChan := make(chan *EngineEvent, 100)
	engine := NewEngine("AAPL", eventChan, noRisk{})
	engine.Start()
	defer engine.Stop()

	// Place sell limit orders
	o1 := &model.Order{ID: "S1", UserID: 1, Symbol: "AAPL", Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 15000, Quantity: 10}
	res1 := make(chan error, 1)
	engine.inChan <- &PlaceOrderCmd{Order: o1, Res: res1}
	if err := <-res1; err != nil {
		t.Fatalf("Failed to place limit order: %v", err)
	}

	// Place a buy stop order at 150.0 (triggered when last price reaches >= 150.0)
	stopOrder := &model.Order{ID: "STOP1", UserID: 2, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeStop, StopPriceCents: 15000, PriceCents: 15000, Quantity: 5}
	resStop := make(chan error, 1)
	engine.inChan <- &PlaceOrderCmd{Order: stopOrder, Res: resStop}
	if err := <-resStop; err != nil {
		t.Fatalf("Failed to place stop order: %v", err)
	}

	// The stop order should not be triggered yet because no trade has executed
	if len(engine.stopOrders) != 1 {
		t.Errorf("Expected 1 pending stop order, got %d", len(engine.stopOrders))
	}

	// Place a buy limit order at 150.0 for 5 shares to execute a trade and trigger the stop order
	o2 := &model.Order{ID: "B1", UserID: 3, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeLimit, PriceCents: 15000, Quantity: 5}
	res2 := make(chan error, 1)
	engine.inChan <- &PlaceOrderCmd{Order: o2, Res: res2}
	if err := <-res2; err != nil {
		t.Fatalf("Failed to place buy order: %v", err)
	}

	// Let the engine process events
	time.Sleep(100 * time.Millisecond)

	// The stop order should have triggered and matched against S1's remaining 5 shares
	if len(engine.stopOrders) != 0 {
		t.Errorf("Expected stop order to be triggered, but it is still pending")
	}

	// Gather events
	var trades []*model.Trade
	var accepts []string
	var books []*model.OrderBookSnapshot

	closeChan := make(chan bool)
	go func() {
		for {
			select {
			case ev := <-eventChan:
				switch ev.Type {
				case EventTrade:
					trades = append(trades, ev.Data.(*model.Trade))
				case EventOrderAccepted:
					accepts = append(accepts, ev.Data.(*model.Order).ID)
				case EventBookUpdate:
					books = append(books, ev.Data.(*model.OrderBookSnapshot))
				}
			case <-time.After(50 * time.Millisecond):
				closeChan <- true
				return
			}
		}
	}()
	<-closeChan

	// We expect 2 trades:
	// 1. B1 (5 shares) against S1 (10 shares) -> S1 has 5 remaining. Last price becomes 150.0
	// 2. Stop order triggered (5 shares) against S1 remaining (5 shares) -> S1 filled.
	if len(trades) != 2 {
		t.Errorf("Expected 2 trades, got %d", len(trades))
	}

	// Check final book is empty at 150.0
	snap := engine.GetLatestSnapshot()
	if len(snap.Asks) > 0 && snap.Asks[0].PriceCents == 15000 {
		t.Errorf("Expected book at 150.0 to be cleared, got ask: %+v", snap.Asks[0])
	}
}

func BenchmarkEngine_MatchingThroughput(b *testing.B) {
	eventChan := make(chan *EngineEvent, 100000)
	engine := NewEngine("AAPL", eventChan, noRisk{})
	engine.Start()
	defer engine.Stop()

	// Drain the event channel in background
	go func() {
		for range eventChan {
		}
	}()

	b.ResetTimer()
	var wg sync.WaitGroup

	// Inject b.N buy and sell orders at matching prices
	for i := 0; i < b.N; i++ {
		wg.Add(2)
		go func(id int) {
			defer wg.Done()
			resBuy := make(chan error, 1)
			engine.inChan <- &PlaceOrderCmd{
				Order: &model.Order{
					ID:         fmt.Sprintf("B-%d", id),
					UserID:     int64(id),
					Symbol:     "AAPL",
					Side:       model.SideBuy,
					Type:       model.OrderTypeLimit,
					PriceCents: 10000,
					Quantity:   1,
				},
				Res: resBuy,
			}
			<-resBuy
		}(i)

		go func(id int) {
			defer wg.Done()
			resSell := make(chan error, 1)
			engine.inChan <- &PlaceOrderCmd{
				Order: &model.Order{
					ID:         fmt.Sprintf("S-%d", id),
					UserID:     int64(-id - 1), // bukan pembelinya
					Symbol:     "AAPL",
					Side:       model.SideSell,
					Type:       model.OrderTypeLimit,
					PriceCents: 10000,
					Quantity:   1,
				},
				Res: resSell,
			}
			<-resSell
		}(i)
	}

	wg.Wait()
}
