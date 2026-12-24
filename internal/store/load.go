package store

import (
	"context"
	"strconv"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/jackc/pgx/v5"
)

// recentTrades adalah jumlah transaksi terakhir per saham yang dimuat.
const recentTrades = 100

// State adalah semua yang dipulihkan saat menyala. Bot tidak ikut.
type State struct {
	Users      []model.User
	Positions  []model.Position
	Active     []model.Order // urut antrean
	History    []model.Order // order final, urut menjadi final
	Trades     []model.Trade // urut terjadi
	LastPrices map[string]int64
	Seq        int64 // nomor urut terbesar yang sudah tersimpan
}

func (s *Store) Load(ctx context.Context) (*State, error) {
	state := &State{LastPrices: map[string]int64{}}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// each menjalankan query dan memanggil scan untuk tiap baris.
	each := func(sql string, scan func(pgx.Rows) error) {
		if err != nil {
			return
		}
		var rows pgx.Rows
		if rows, err = tx.Query(ctx, sql); err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			if err = scan(rows); err != nil {
				return
			}
		}
		err = rows.Err()
	}

	each(`SELECT id, username, password_hash, balance_cents, is_admin FROM users WHERE NOT is_bot ORDER BY id`,
		func(rows pgx.Rows) error {
			var u model.User
			scanErr := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.BalanceCents, &u.IsAdmin)
			state.Users = append(state.Users, u)
			return scanErr
		})
	each(`SELECT user_id, symbol, quantity, cost_basis_cents, realized_pnl_cents FROM positions`,
		func(rows pgx.Rows) error {
			var p model.Position
			scanErr := rows.Scan(&p.UserID, &p.Symbol, &p.Quantity, &p.CostBasisCents, &p.RealizedPnLCents)
			state.Positions = append(state.Positions, p)
			return scanErr
		})

	const orderColumns = `SELECT id, revision, user_id, symbol, side, type, price_cents, stop_price_cents,
		limit_cents, quantity, filled_quantity, status, created_at, seq FROM orders`
	scanOrders := func(into *[]model.Order) func(pgx.Rows) error {
		return func(rows pgx.Rows) error {
			var o model.Order
			var created *time.Time
			scanErr := rows.Scan(&o.ID, &o.Revision, &o.UserID, &o.Symbol, &o.Side, &o.Type, &o.PriceCents,
				&o.StopPriceCents, &o.LimitCents, &o.Quantity, &o.FilledQuantity, &o.Status, &created, &o.Seq)
			if created != nil {
				o.CreatedAt = *created
			}
			*into = append(*into, o)
			return scanErr
		}
	}
	each(orderColumns+` WHERE status IN ('PENDING', 'PARTIALLY_FILLED') ORDER BY seq`, scanOrders(&state.Active))
	each(orderColumns+` WHERE status NOT IN ('PENDING', 'PARTIALLY_FILLED') ORDER BY closed_seq`, scanOrders(&state.History))

	each(`SELECT id, buyer_id, seller_id, symbol, price_cents, quantity, buyer_order_id, seller_order_id, executed_at
		FROM (SELECT *, row_number() OVER (PARTITION BY symbol ORDER BY seq DESC) AS age FROM trades) t
		WHERE age <= `+strconv.Itoa(recentTrades)+` ORDER BY seq`,
		func(rows pgx.Rows) error {
			var t model.Trade
			scanErr := rows.Scan(&t.ID, &t.BuyerID, &t.SellerID, &t.Symbol, &t.PriceCents, &t.Quantity,
				&t.BuyerOrderID, &t.SellerOrderID, &t.ExecutedAt)
			state.Trades = append(state.Trades, t)
			return scanErr
		})
	each(`SELECT symbol, price_cents FROM last_prices`, func(rows pgx.Rows) error {
		var symbol string
		var price int64
		scanErr := rows.Scan(&symbol, &price)
		state.LastPrices[symbol] = price
		return scanErr
	})
	each(`SELECT GREATEST((SELECT max(seq) FROM orders), (SELECT max(closed_seq) FROM orders),
		(SELECT max(seq) FROM trades), 0)`,
		func(rows pgx.Rows) error { return rows.Scan(&state.Seq) })

	return state, err
}
