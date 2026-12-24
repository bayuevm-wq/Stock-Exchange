package matching

import (
	"testing"

	"github.com/antigravity/exchange/internal/model"
)

// Ditulis sebagai teks supaya tes ini bisa dikompilasi pada kode sebelum perbaikan.
const orderUpdated = EventType("ORDER_UPDATED")

func drain(ch chan *EngineEvent) []*EngineEvent {
	var events []*EngineEvent
	for {
		select {
		case ev := <-ch:
			events = append(events, ev)
		default:
			return events
		}
	}
}

func place(t *testing.T, ec *EngineCoordinator, id string, user int64, side model.Side, typ model.OrderType, priceCents, qty int64) {
	t.Helper()
	ec.PlaceOrder(&model.Order{ID: id, UserID: user, Symbol: "AAPL", Side: side, Type: typ, PriceCents: priceCents, Quantity: qty})
}

// Data di event tidak boleh berubah setelah event dikirim.
func TestEventsCarryCopies(t *testing.T) {
	ec, ch := NewEngineCoordinator([]string{"AAPL"}, noRisk{})
	ec.Start()
	defer ec.Stop()

	place(t, ec, "S1", 1, model.SideSell, model.OrderTypeLimit, 15000, 10)
	first := drain(ch)
	place(t, ec, "B1", 2, model.SideBuy, model.OrderTypeLimit, 15000, 3)
	second := drain(ch)
	var candle *model.Candlestick
	for _, ev := range second {
		if ev.Type == EventCandleUpdate {
			candle = ev.Data.(*model.Candlestick)
		}
	}
	place(t, ec, "B2", 2, model.SideBuy, model.OrderTypeLimit, 15000, 4)

	accepted := first[0].Data.(*model.Order)
	if accepted.FilledQuantity != 0 || accepted.Status != model.StatusPending {
		t.Errorf("event lama ikut berubah: filled=%v status=%s", accepted.FilledQuantity, accepted.Status)
	}
	if candle == nil || candle.Volume != 3 {
		t.Errorf("candle di event lama ikut berubah: %+v", candle)
	}
}

// Setiap kali terisi, maker dan taker mendapat event pembaruan order.
func TestEveryFillUpdatesMakerAndTaker(t *testing.T) {
	ec, ch := NewEngineCoordinator([]string{"AAPL"}, noRisk{})
	ec.Start()
	defer ec.Stop()

	place(t, ec, "S1", 1, model.SideSell, model.OrderTypeLimit, 15000, 2)
	place(t, ec, "S2", 1, model.SideSell, model.OrderTypeLimit, 15100, 2)
	drain(ch)
	place(t, ec, "B1", 2, model.SideBuy, model.OrderTypeMarket, 0, 5)

	got := map[string][]model.Order{}
	var last *model.Order
	for _, ev := range drain(ch) {
		if o, ok := ev.Data.(*model.Order); ok {
			last = o
			if ev.Type == orderUpdated {
				got[o.ID] = append(got[o.ID], *o)
			}
		}
	}

	for _, id := range []string{"S1", "S2"} {
		if len(got[id]) != 1 || got[id][0].Status != model.StatusFilled {
			t.Errorf("maker %s: pembaruan = %+v", id, got[id])
		}
	}
	if len(got["B1"]) != 2 || got["B1"][0].FilledQuantity != 2 || got["B1"][1].FilledQuantity != 4 {
		t.Errorf("taker: pembaruan = %+v", got["B1"])
	}
	if last == nil || last.ID != "B1" || last.Status != model.StatusCancelled || last.FilledQuantity != 4 {
		t.Errorf("sisa order market harus berakhir CANCELLED, got %+v", last)
	}
}
