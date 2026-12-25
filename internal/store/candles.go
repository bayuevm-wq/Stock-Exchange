package store

import (
	"context"
	"log"
	"time"
)

const (
	// CandleRetention adalah lama candle disimpan.
	CandleRetention = 30 * 24 * time.Hour
	pruneInterval   = time.Hour
	// loadedCandles menit terakhir tiap saham dimuat saat menyala: cukup untuk
	// ticker 24 jam, yang juga mencakup grafik.
	loadedCandles = 24*60 + 1
)

// PruneCandles menghapus candle yang lebih tua dari CandleRetention.
func (s *Store) PruneCandles(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM candles WHERE minute < $1`, time.Now().Add(-CandleRetention))
	return tag.RowsAffected(), err
}

// StartPruning menghapus candle lama sekarang, lalu berkala sampai stop dipanggil.
func (s *Store) StartPruning() (stop func()) { return s.startPruning(pruneInterval) }

func (s *Store) startPruning(interval time.Duration) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			attempt, finish := context.WithTimeout(ctx, saveTimeout)
			_, err := s.PruneCandles(attempt)
			finish()
			if err != nil && ctx.Err() == nil {
				log.Printf("[DATABASE] candle lama belum terhapus: %s", Describe(err))
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
