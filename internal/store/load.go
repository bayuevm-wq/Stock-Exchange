package store

import (
	"context"
	"strconv"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/jackc/pgx/v5"
)

// Riwayat order tidak dimuat; dibaca per halaman saat diminta.

// recentTrades adalah jumlah transaksi terakhir per saham yang dimuat.
const recentTrades = 100

// State adalah semua yang dipulihkan saat menyala. Bot tidak ikut.
type State struct {
	Users      []model.User
	Positions  []model.Position
	Active     []model.Order       // urut antrean
	Trades     []model.Trade       // urut terjadi
	Candles    []model.Candlestick // per saham, urut naik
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

	// Per saham lewat indeks, supaya tidak membaca seluruh transaksi. Saham yang
	// pernah bertransaksi selalu ada di last_prices.
	each(`SELECT t.id, t.buyer_id, t.seller_id, t.symbol, t.price_cents, t.quantity, t.buyer_order_id,
			t.seller_order_id, t.executed_at
		FROM last_prices p CROSS JOIN LATERAL (
			SELECT * FROM trades WHERE symbol = p.symbol ORDER BY seq DESC LIMIT `+strconv.Itoa(recentTrades)+`) t
		ORDER BY t.seq`,
		func(rows pgx.Rows) error {
			var t model.Trade
			scanErr := rows.Scan(&t.ID, &t.BuyerID, &t.SellerID, &t.Symbol, &t.PriceCents, &t.Quantity,
				&t.BuyerOrderID, &t.SellerOrderID, &t.ExecutedAt)
			state.Trades = append(state.Trades, t)
			return scanErr
		})
	each(`SELECT c.symbol, c.minute, c.open_cents, c.high_cents, c.low_cents, c.close_cents, c.volume, c.vwap_cents
		FROM last_prices p CROSS JOIN LATERAL (
			SELECT * FROM candles WHERE symbol = p.symbol ORDER BY minute DESC LIMIT `+strconv.Itoa(loadedCandles)+`) c
		ORDER BY c.symbol, c.minute`,
		func(rows pgx.Rows) error {
			var c model.Candlestick
			scanErr := rows.Scan(&c.Symbol, &c.Timestamp, &c.OpenCents, &c.HighCents, &c.LowCents, &c.CloseCents, &c.Volume, &c.VWAPCents)
			state.Candles = append(state.Candles, c)
			return scanErr
		})
	each(`SELECT symbol, price_cents FROM last_prices`, func(rows pgx.Rows) error {
		var symbol string
		var price int64
		scanErr := rows.Scan(&symbol, &price)
		state.LastPrices[symbol] = price
		return scanErr
	})
	// Nomor urut order final selalu di bawah closed_seq-nya.
	each(`SELECT GREATEST(
			(SELECT max(seq) FROM orders WHERE status IN ('PENDING', 'PARTIALLY_FILLED')),
			-- Per pengguna lewat orders_user. Indeks khusus closed_seq akan
			-- menggoda planner memakainya untuk halaman riwayat.
			(SELECT max(o.seq) FROM users u CROSS JOIN LATERAL (
				SELECT max(closed_seq) AS seq FROM orders WHERE user_id = u.id) o),
			(SELECT max(t.seq) FROM last_prices p CROSS JOIN LATERAL (
				SELECT seq FROM trades WHERE symbol = p.symbol ORDER BY seq DESC LIMIT 1) t),
			0)`,
		func(rows pgx.Rows) error { return rows.Scan(&state.Seq) })

	return state, err
}
