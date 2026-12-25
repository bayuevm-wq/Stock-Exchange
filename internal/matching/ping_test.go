package matching

import (
	"context"
	"testing"
	"time"
)

func TestPingNeedsEveryEngineToAnswer(t *testing.T) {
	coord, _ := NewEngineCoordinator([]string{"AAPL", "MSFT"}, noRisk{})
	ping := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		return coord.Ping(ctx)
	}
	coord.engines["AAPL"].Start()
	if err := ping(); err == nil {
		t.Error("engine MSFT belum jalan, tetapi ping berhasil")
	}
	coord.engines["MSFT"].Start()
	defer coord.Stop()
	if err := ping(); err != nil {
		t.Errorf("semua engine jalan: %v", err)
	}
}
