package store

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/jackc/pgx/v5"
)

const (
	flushInterval = 50 * time.Millisecond
	heartbeat     = 500 * time.Millisecond // saat antrean kosong
	retryDelay    = 200 * time.Millisecond
	saveTimeout   = 5 * time.Second
	maxBatch      = 2000 // perubahan per transaksi database
	// Order baru ditolak bila antrean sepanjang ini, atau perubahan tertuanya
	// sudah menunggu selama ini.
	maxPending = 20_000
	maxLag     = time.Second
)

type entry struct {
	change model.Change
	at     time.Time
}

// Writer adalah antrean tulis: menerima perubahan ledger sesuai urutannya
// (model.Journal) dan menyimpannya per potongan berurutan, tiap potongan satu
// transaksi database.
type Writer struct {
	mu      sync.Mutex
	pending []entry
	prices  map[string]int64 // harga terakhir yang belum tersimpan
	failed  bool             // penyimpanan terakhir gagal
	// appended dan saved menghitung perubahan yang masuk dan yang tersimpan.
	// progress ditutup lalu diganti tiap ada yang tersimpan.
	appended, saved int64
	progress        chan struct{}
	// inflight adalah jumlah perubahan terdepan yang sedang disimpan.
	inflight int

	// save menyimpan satu potongan; tanpa potongan, hanya memeriksa koneksi.
	save func(ctx context.Context, changes []model.Change, prices map[string]int64) error
	// onStale dipanggil bila keadaan di memori tidak boleh ditulis lagi.
	onStale func(error)

	stop chan struct{}
	done chan struct{}
}

// NewWriter membuat antrean di atas store. onStale harus mematikan server.
func (s *Store) NewWriter(onStale func(error)) *Writer {
	return newWriter(s.save, onStale)
}

func newWriter(save func(context.Context, []model.Change, map[string]int64) error, onStale func(error)) *Writer {
	return &Writer{save: save, onStale: onStale, prices: map[string]int64{},
		progress: make(chan struct{}), stop: make(chan struct{}), done: make(chan struct{})}
}

func (w *Writer) Append(change model.Change) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Transaksi antar-bot hanya membawa candle: digabung ke ekor antrean, supaya
	// antrean tidak tumbuh per transaksi. Urutannya tetap, jadi candle tidak
	// pernah tersimpan lebih dulu daripada transaksinya.
	candleOnly := len(change.Orders) == 0 && len(change.Balances) == 0 && change.Trade == nil && len(change.Candles) > 0
	if candleOnly && len(w.pending) > w.inflight {
		tail := &w.pending[len(w.pending)-1].change
		for _, candle := range change.Candles {
			tail.Candles = mergeCandle(tail.Candles, candle)
		}
		return
	}
	w.pending = append(w.pending, entry{change, time.Now()})
	w.appended++
}

// mergeCandle mengganti candle menit yang sama, atau menambahkannya.
func mergeCandle(candles []model.Candlestick, next model.Candlestick) []model.Candlestick {
	for i := range candles {
		if candles[i].Symbol == next.Symbol && candles[i].Timestamp.Equal(next.Timestamp) {
			candles[i] = next
			return candles
		}
	}
	return append(candles, next)
}

// WaitSaved menunggu sampai semua perubahan yang sudah masuk saat dipanggil
// tersimpan. Yang masuk sesudahnya tidak ditunggu.
func (w *Writer) WaitSaved(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for target := w.appended; w.saved < target; {
		progress := w.progress
		w.mu.Unlock()
		select {
		case <-progress:
			w.mu.Lock()
		case <-ctx.Done():
			w.mu.Lock()
			return ctx.Err()
		}
	}
	return nil
}

func (w *Writer) SetPrice(symbol string, priceCents int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prices[symbol] = priceCents
}

// Healthy false berarti order baru harus ditolak: database tidak bisa ditulisi,
// atau antreannya tertinggal jauh.
func (w *Writer) Healthy() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.failed && len(w.pending) < maxPending &&
		(len(w.pending) == 0 || time.Since(w.pending[0].at) < maxLag)
}

// Pending adalah jumlah perubahan yang belum tersimpan.
func (w *Writer) Pending() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.pending)
}

// OldestAge adalah lama menunggu perubahan tertua yang belum tersimpan; nol bila
// antrean kosong.
func (w *Writer) OldestAge() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.pending) == 0 {
		return 0
	}
	return time.Since(w.pending[0].at)
}

func (w *Writer) Start() { go w.run() }

func (w *Writer) run() {
	defer close(w.done)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	last := time.Now()
	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
		}
		w.mu.Lock()
		idle := len(w.pending) == 0 && len(w.prices) == 0 && !w.failed
		w.mu.Unlock()
		if idle && time.Since(last) < heartbeat {
			continue
		}
		if err := w.flush(context.Background()); err != nil {
			select {
			case <-w.stop:
				return
			case <-time.After(retryDelay):
			}
		}
		last = time.Now()
	}
}

// flush menyimpan antrean sampai habis, atau sampai satu potongan gagal. Potongan
// yang gagal tetap di depan antrean dan dikirim ulang apa adanya.
func (w *Writer) flush(ctx context.Context) error {
	for {
		w.mu.Lock()
		changes := make([]model.Change, min(len(w.pending), maxBatch))
		for i := range changes {
			changes[i] = w.pending[i].change
		}
		prices := w.prices
		w.prices = map[string]int64{}
		w.inflight = len(changes)
		w.mu.Unlock()

		attempt, cancel := context.WithTimeout(ctx, saveTimeout)
		err := w.save(attempt, changes, prices)
		cancel()

		w.mu.Lock()
		w.inflight = 0
		if err != nil {
			for symbol, price := range prices {
				if _, newer := w.prices[symbol]; !newer {
					w.prices[symbol] = price
				}
			}
			first := !w.failed
			w.failed = true
			w.mu.Unlock()
			if errors.Is(err, ErrStale) {
				w.onStale(err)
			} else if first {
				log.Printf("[DATABASE] penyimpanan gagal, order baru ditolak: %s", Describe(err))
			}
			return err
		}
		w.pending = w.pending[len(changes):]
		if len(changes) > 0 {
			w.saved += int64(len(changes))
			close(w.progress)
			w.progress = make(chan struct{})
		}
		remaining := len(w.pending)
		recovered := w.failed && remaining < maxBatch
		if recovered {
			w.failed = false
		}
		w.mu.Unlock()
		if recovered {
			log.Println("[DATABASE] tersambung lagi, antrean tersimpan")
		}
		if remaining < maxBatch {
			return nil
		}
	}
}

// Close menghentikan penulis lalu menghabiskan antrean, mencoba lagi sampai ctx
// berakhir. Dipanggil sesudah tidak ada lagi yang mengubah ledger.
func (w *Writer) Close(ctx context.Context) error {
	close(w.stop)
	<-w.done
	for {
		err := w.flush(ctx)
		if err == nil && w.Pending() == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%d perubahan belum tersimpan: %s", w.Pending(), Describe(err))
		case <-time.After(retryDelay):
		}
	}
}

// save menulis satu potongan dalam satu transaksi, di koneksi pemegang lock.
func (s *Store) save(ctx context.Context, changes []model.Change, prices map[string]int64) error {
	if s.conn == nil || s.conn.IsClosed() {
		conn, err := lockedConn(ctx, s.config)
		if err != nil {
			return err
		}
		s.conn = conn
	}
	tx, err := s.conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	var epoch int64
	if err := tx.QueryRow(ctx, `SELECT epoch FROM server_epoch`).Scan(&epoch); err != nil {
		return err
	}
	if epoch != s.epoch {
		return ErrStale
	}
	if batch := statements(changes, prices); batch.Len() > 0 {
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// statements menggabungkan perubahan berurutan: untuk tiap baris cukup nilai
// akhirnya. Semua pernyataan aman dijalankan ulang.
func statements(changes []model.Change, prices map[string]int64) *pgx.Batch {
	type orderKey struct {
		id       string
		revision int
	}
	type positionKey struct {
		userID int64
		symbol string
	}
	orders := map[orderKey]model.OrderState{}
	balances := map[int64]int64{}
	positions := map[positionKey]model.Position{}
	type candleKey struct {
		symbol string
		minute int64
	}
	candles := map[candleKey]model.Candlestick{}
	batch := &pgx.Batch{}

	for _, change := range changes {
		for _, o := range change.Orders {
			orders[orderKey{o.ID, o.Revision}] = o
		}
		for _, b := range change.Balances {
			balances[b.UserID] = b.BalanceCents
		}
		for _, p := range change.Positions {
			positions[positionKey{p.UserID, p.Symbol}] = p
		}
		for _, c := range change.Candles {
			candles[candleKey{c.Symbol, c.Timestamp.Unix()}] = c
		}
		if t := change.Trade; t != nil {
			batch.Queue(`INSERT INTO trades (id, buyer_id, seller_id, symbol, price_cents, quantity,
					buyer_order_id, seller_order_id, executed_at, seq)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT (id) DO NOTHING`,
				t.ID, t.BuyerID, t.SellerID, t.Symbol, t.PriceCents, t.Quantity,
				t.BuyerOrderID, t.SellerOrderID, t.ExecutedAt, change.TradeSeq)
		}
	}
	for userID, balance := range balances {
		batch.Queue(`UPDATE users SET balance_cents = $2 WHERE id = $1`, userID, balance)
	}
	for _, p := range positions {
		batch.Queue(`INSERT INTO positions (user_id, symbol, quantity, cost_basis_cents, realized_pnl_cents)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (user_id, symbol) DO UPDATE SET quantity = EXCLUDED.quantity,
				cost_basis_cents = EXCLUDED.cost_basis_cents, realized_pnl_cents = EXCLUDED.realized_pnl_cents`,
			p.UserID, p.Symbol, p.Quantity, p.CostBasisCents, p.RealizedPnLCents)
	}
	for _, o := range orders {
		var created *time.Time
		if !o.CreatedAt.IsZero() {
			created = &o.CreatedAt
		}
		var closed *int64
		if o.ClosedSeq > 0 {
			closed = &o.ClosedSeq
		}
		batch.Queue(`INSERT INTO orders (id, revision, user_id, symbol, side, type, price_cents, stop_price_cents,
				limit_cents, quantity, filled_quantity, status, created_at, seq, closed_seq)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
			ON CONFLICT (id, revision) DO UPDATE SET type = EXCLUDED.type, filled_quantity = EXCLUDED.filled_quantity,
				status = EXCLUDED.status, created_at = EXCLUDED.created_at, seq = EXCLUDED.seq,
				closed_seq = EXCLUDED.closed_seq`,
			o.ID, o.Revision, o.UserID, o.Symbol, o.Side, o.Type, o.PriceCents, o.StopPriceCents,
			o.LimitCents, o.Quantity, o.FilledQuantity, o.Status, created, o.Seq, closed)
	}
	for _, c := range candles {
		batch.Queue(`INSERT INTO candles (symbol, minute, open_cents, high_cents, low_cents, close_cents, volume, vwap_cents)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (symbol, minute) DO UPDATE SET open_cents = EXCLUDED.open_cents,
				high_cents = EXCLUDED.high_cents, low_cents = EXCLUDED.low_cents,
				close_cents = EXCLUDED.close_cents, volume = EXCLUDED.volume, vwap_cents = EXCLUDED.vwap_cents`,
			c.Symbol, c.Timestamp, c.OpenCents, c.HighCents, c.LowCents, c.CloseCents, c.Volume, c.VWAPCents)
	}
	for symbol, price := range prices {
		batch.Queue(`INSERT INTO last_prices (symbol, price_cents) VALUES ($1, $2)
			ON CONFLICT (symbol) DO UPDATE SET price_cents = EXCLUDED.price_cents`, symbol, price)
	}
	return batch
}
