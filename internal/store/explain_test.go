package store

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/antigravity/exchange/internal/testdb"
)

// Dengan 100.000 order dan transaksi, tiap halaman riwayat harus lewat indeks,
// di halaman pertama maupun yang terdalam.
func TestHistoryQueriesUseIndexes(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t))
	defer s.Close()
	owner, other := users(t, s)
	for _, query := range []string{
		// Seperlima milik pengguna lain, berselang-seling.
		`INSERT INTO orders (id, revision, user_id, symbol, side, type, price_cents, stop_price_cents, limit_cents,
				quantity, filled_quantity, status, created_at, seq, closed_seq)
			SELECT 'o' || i, 0, CASE WHEN i % 5 = 0 THEN $2::bigint ELSE $1 END, 'AAPL', 'BUY', 'LIMIT', 100, 0, 100,
				1, 0, 'CANCELLED', now(), 2 * i - 1, 2 * i
			FROM generate_series(1, 125000) i`,
		`INSERT INTO trades (id, buyer_id, seller_id, symbol, price_cents, quantity, buyer_order_id, seller_order_id,
				executed_at, seq)
			SELECT 't' || i, CASE WHEN i % 2 = 0 THEN $1::bigint ELSE $2 END, CASE WHEN i % 2 = 0 THEN $2::bigint ELSE $1 END,
				'AAPL', 100, 1, 'b', 's', now(), i
			FROM generate_series(1, 100000) i`,
	} {
		if _, err := s.pool.Exec(ctx, query, owner, other); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO last_prices VALUES ('AAPL', 100)`); err != nil {
		t.Fatal(err)
	}
	// Nomor urut antrean berlanjut dari yang terbesar, tanpa memuat riwayatnya.
	state, err := s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Seq != 250_000 || len(state.Active) != 0 || len(state.Trades) != recentTrades {
		t.Fatalf("seq %d, %d order, %d transaksi", state.Seq, len(state.Active), len(state.Trades))
	}
	if _, err := s.pool.Exec(ctx, `ANALYZE`); err != nil {
		t.Fatal(err)
	}
	var mine int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE user_id = $1`, owner).Scan(&mine); err != nil || mine != 100_000 {
		t.Fatalf("%d order: %v", mine, err)
	}

	explain := func(query string, before int64) string {
		t.Helper()
		rows, err := s.pool.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+query, owner, before, 51)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var plan strings.Builder
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(line + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return plan.String()
	}
	for name, check := range map[string]struct {
		query   string
		indexes []string
	}{
		"order":     {orderHistoryQuery, []string{"orders_user"}},
		"transaksi": {tradeHistoryQuery, []string{"trades_buyer", "trades_seller"}},
	} {
		for page, before := range map[string]int64{"pertama": math.MaxInt64, "terdalam": 200} {
			plan := explain(check.query, before)
			t.Logf("%s, halaman %s:\n%s", name, page, plan)
			for _, index := range check.indexes {
				if !strings.Contains(plan, index) {
					t.Errorf("%s, halaman %s: indeks %s tidak dipakai", name, page, index)
				}
			}
			if strings.Contains(plan, "Seq Scan") {
				t.Errorf("%s, halaman %s: memindai seluruh tabel", name, page)
			}
		}
	}
}
