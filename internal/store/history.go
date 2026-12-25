package store

import (
	"context"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/jackc/pgx/v5"
)

// Riwayat dibaca per halaman dengan kursor: baris dengan nomor urut di bawah
// before, terbaru dulu. Biayanya sama untuk halaman pertama maupun terdalam.
const (
	orderHistoryQuery = `SELECT id, user_id, symbol, side, type, price_cents, stop_price_cents, quantity,
			filled_quantity, status, created_at, closed_seq
		FROM orders WHERE user_id = $1 AND closed_seq < $2 ORDER BY closed_seq DESC LIMIT $3`

	// Dua pencarian terpisah, masing-masing memakai indeksnya sendiri. Lawan
	// transaksinya sengaja tidak diambil.
	tradeHistoryQuery = `SELECT seq, executed_at, symbol, side, price_cents, quantity FROM (
			(SELECT seq, executed_at, symbol, 'BUY' AS side, price_cents, quantity FROM trades
				WHERE buyer_id = $1 AND seq < $2 ORDER BY seq DESC LIMIT $3)
			UNION ALL
			(SELECT seq, executed_at, symbol, 'SELL' AS side, price_cents, quantity FROM trades
				WHERE seller_id = $1 AND seq < $2 ORDER BY seq DESC LIMIT $3)
		) t ORDER BY seq DESC LIMIT $3`
)

// OrderHistory mengembalikan order final milik userID.
func (s *Store) OrderHistory(ctx context.Context, userID, before int64, limit int) ([]model.HistoryOrder, error) {
	rows, err := s.pool.Query(ctx, orderHistoryQuery, userID, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.HistoryOrder, error) {
		var o model.HistoryOrder
		var created *time.Time
		err := row.Scan(&o.ID, &o.UserID, &o.Symbol, &o.Side, &o.Type, &o.PriceCents, &o.StopPriceCents,
			&o.Quantity, &o.FilledQuantity, &o.Status, &created, &o.ClosedSeq)
		if created != nil {
			o.CreatedAt = *created
		}
		return o, err
	})
}

// TradeHistory mengembalikan transaksi milik userID.
func (s *Store) TradeHistory(ctx context.Context, userID, before int64, limit int) ([]model.UserTrade, error) {
	rows, err := s.pool.Query(ctx, tradeHistoryQuery, userID, before, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (model.UserTrade, error) {
		var t model.UserTrade
		err := row.Scan(&t.Seq, &t.ExecutedAt, &t.Symbol, &t.Side, &t.PriceCents, &t.Quantity)
		t.ValueCents = t.PriceCents * t.Quantity
		return t, err
	})
}
