package store

import (
	"context"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/testdb"
)

func candle(minute time.Time, volume int64) model.Candlestick {
	return model.Candlestick{Symbol: "AAPL", Timestamp: minute, OpenCents: 100, HighCents: 110, LowCents: 90,
		CloseCents: 105, Volume: volume}
}

func TestOldCandlesArePruned(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t))
	defer s.Close()
	now := time.Now().Truncate(time.Minute)
	insert := func(age time.Duration) {
		t.Helper()
		if err := s.save(ctx, []model.Change{{Candles: []model.Candlestick{candle(now.Add(-age), 1)}}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	count := func() (n int) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM candles`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	insert(0)
	insert(CandleRetention - time.Hour)
	insert(CandleRetention + time.Hour)
	if n, err := s.PruneCandles(ctx); err != nil || n != 1 || count() != 2 {
		t.Fatalf("terhapus %d (%v), tersisa %d", n, err, count())
	}

	// Berkala: candle yang menjadi tua sesudah server menyala juga terhapus.
	stop := s.startPruning(20 * time.Millisecond)
	defer stop()
	time.Sleep(100 * time.Millisecond)
	insert(CandleRetention + 2*time.Hour)
	for deadline := time.Now().Add(5 * time.Second); count() != 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("tidak terhapus berkala: %d candle", count())
		}
	}
}

// Transaksi antar-bot hanya membawa candle. Antreannya tidak boleh tumbuh per
// transaksi, dan yang sedang disimpan tidak boleh diubah.
func TestWriterMergesCandlesIntoTheQueueTail(t *testing.T) {
	minute := time.Now().Truncate(time.Minute)
	var saved [][]model.Change
	var during func()
	w := newWriter(func(_ context.Context, changes []model.Change, _ map[string]int64) error {
		saved = append(saved, changes)
		if during != nil {
			during()
			during = nil
		}
		return nil
	}, nil)
	add := func(at time.Time, volume int64) {
		w.Append(model.Change{Candles: []model.Candlestick{candle(at, volume)}})
	}
	add(minute, 1)
	add(minute, 2)
	add(minute.Add(time.Minute), 3)
	if w.Pending() != 1 || len(w.pending[0].change.Candles) != 2 || w.pending[0].change.Candles[0].Volume != 2 {
		t.Fatalf("antrean %d: %+v", w.Pending(), w.pending)
	}
	// Candle yang datang selagi potongan disimpan menunggu potongan berikutnya.
	during = func() { add(minute.Add(time.Minute), 4) }
	if err := w.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := saved[0][0].Candles[1].Volume; got != 3 || w.Pending() != 1 {
		t.Fatalf("potongan pertama berubah (volume %d) atau antrean %d", got, w.Pending())
	}
	if err := w.flush(context.Background()); err != nil || w.Pending() != 0 || saved[1][0].Candles[0].Volume != 4 {
		t.Fatalf("potongan kedua: %v %+v", err, saved)
	}
}
