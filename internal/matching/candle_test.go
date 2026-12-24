package matching

import (
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/model"
)

func TestCandlePerFullMinute(t *testing.T) {
	events := make(chan *EngineEvent, 10)
	engine := NewEngine("AAPL", events, noRisk{})
	start := time.Date(2026, 1, 1, 9, 15, 10, 0, time.UTC)

	engine.updateCandle(&model.Trade{Symbol: "AAPL", PriceCents: 100, Quantity: 1, ExecutedAt: start})
	engine.updateCandle(&model.Trade{Symbol: "AAPL", PriceCents: 200, Quantity: 1, ExecutedAt: start.Add(time.Hour)})

	if got := engine.currCandle; !got.Timestamp.Equal(start.Add(time.Hour).Truncate(time.Minute)) || got.OpenCents != 200 || got.Volume != 1 {
		t.Errorf("transaksi satu jam kemudian masuk candle lama: %+v", got)
	}
}
