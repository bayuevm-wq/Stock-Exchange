package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	kills     = 10
	loadUsers = 8
	// Saldo awal dalam sen.
	startingCents = 1_000_000
)

// trade mengirim order acak sampai ctx berakhir: market, limit dekat harga pasar
// (sebagian terisi belakangan oleh bot atau pengguna lain), stop, ubah, batal.
// Penolakan (saldo atau saham kurang) wajar.
func (u *user) trade(ctx context.Context, accepted *atomic.Int64) {
	// Koneksi ke server putaran sebelumnya sudah mati.
	u.http.CloseIdleConnections()
	// Order aktif yang dipulihkan ikut dikelola, supaya dana dan saham tidak
	// habis terkunci dari putaran ke putaran.
	var resting []string
	var open []struct{ ID, Symbol string }
	_, data := u.call(http.MethodGet, "/api/orders/open", "")
	json.Unmarshal(data, &open)
	for _, o := range open {
		resting = append(resting, o.Symbol+"/"+o.ID)
	}
	for ctx.Err() == nil {
		symbol := []string{"AAPL", "MSFT"}[rand.IntN(2)]
		mid := int64(17500)
		if symbol == "MSFT" {
			mid = 41500
		}
		side := []string{"BUY", "SELL"}[rand.IntN(2)]
		price, quantity := mid+rand.Int64N(201)-100, 1+rand.Int64N(4)

		var code int
		var data []byte
		switch roll := rand.IntN(13); {
		case roll < 5:
			code, data = u.call(http.MethodPost, "/api/orders", orderBody(symbol, side, "MARKET", 0, quantity, 0))
		case roll < 7:
			code, data = u.call(http.MethodPost, "/api/orders", orderBody(symbol, side, "LIMIT", price, quantity, 0))
		case roll == 7:
			code, data = u.call(http.MethodPost, "/api/orders", orderBody(symbol, side, "STOP", 0, quantity, price))
		case len(resting) > 0:
			i := rand.IntN(len(resting))
			if roll == 8 { // selebihnya (9 sampai 12) membatalkan
				u.call(http.MethodPut, "/api/orders/"+resting[i], fmt.Sprintf(`{"price_cents":%d,"quantity":%d}`, price, quantity))
			} else {
				u.call(http.MethodDelete, "/api/orders/"+resting[i], "")
				resting = append(resting[:i], resting[i+1:]...)
			}
		}
		if code == http.StatusAccepted {
			accepted.Add(1)
			var placed struct{ ID, Symbol, Status string }
			json.Unmarshal(data, &placed)
			if placed.Status == "PENDING" || placed.Status == "PARTIALLY_FILLED" {
				resting = append(resting, placed.Symbol+"/"+placed.ID)
			}
		}
		time.Sleep(time.Duration(rand.IntN(4)) * time.Millisecond)
	}
}

// inconsistent menghitung baris yang menyalahi aturan, untuk semua pengguna
// biasa. Tiap query satu snapshot database.
var consistency = map[string]string{
	"saldo tidak sama dengan $10.000 + penjualan - pembelian": `
		SELECT count(*) FROM users u WHERE NOT u.is_bot AND NOT u.is_admin AND u.balance_cents <> 1000000
			+ COALESCE((SELECT sum(price_cents * quantity) FROM trades WHERE seller_id = u.id), 0)
			- COALESCE((SELECT sum(price_cents * quantity) FROM trades WHERE buyer_id = u.id), 0)`,
	"jumlah saham tidak cocok dengan transaksi": `
		WITH moves AS (
			SELECT buyer_id AS user_id, symbol, quantity FROM trades
			UNION ALL SELECT seller_id, symbol, -quantity FROM trades),
		bought AS (
			SELECT m.user_id, m.symbol, sum(m.quantity) AS quantity FROM moves m
			JOIN users u ON u.id = m.user_id AND NOT u.is_bot GROUP BY m.user_id, m.symbol)
		SELECT count(*) FROM bought b FULL JOIN positions p USING (user_id, symbol)
		WHERE COALESCE(b.quantity, 0) <> COALESCE(p.quantity, 0)`,
	"ada data milik bot yang tersimpan": `
		SELECT (SELECT count(*) FROM orders o JOIN users u ON u.id = o.user_id AND u.is_bot)
			+ (SELECT count(*) FROM positions p JOIN users u ON u.id = p.user_id AND u.is_bot)
			+ (SELECT count(*) FROM users WHERE is_bot AND balance_cents <> 0)
			+ (SELECT count(*) FROM trades t JOIN users b ON b.id = t.buyer_id JOIN users s ON s.id = t.seller_id
				WHERE b.is_bot AND s.is_bot)`,
	// Transaksi antar-bot tidak disimpan, jadi candle boleh lebih besar daripada
	// transaksi tersimpan, tetapi tidak boleh kurang.
	"candle kehilangan transaksi tersimpan": `
		SELECT count(*) FROM (
			SELECT symbol, date_trunc('minute', executed_at) AS minute, sum(quantity) AS volume,
				max(price_cents) AS high, min(price_cents) AS low FROM trades GROUP BY 1, 2) t
		LEFT JOIN candles c USING (symbol, minute)
		WHERE c.volume IS NULL OR c.volume < t.volume OR c.high_cents < t.high OR c.low_cents > t.low`,
	"jumlah terisi order tidak cocok dengan transaksi": `
		SELECT count(*) FROM (
			SELECT o.id FROM orders o GROUP BY o.id
			HAVING sum(o.filled_quantity) <> COALESCE((SELECT sum(quantity) FROM trades t
				WHERE t.buyer_order_id = o.id OR t.seller_order_id = o.id), 0)) x`,
}

// Server sungguhan dimatikan paksa di tengah banyak transaksi, berulang kali.
// Sesudah tiap kali menyala, data setiap pengguna cocok dengan transaksinya.
func TestKillDuringLoad(t *testing.T) {
	w := newWorld(t)
	var users []*user
	s := w.start(options{})
	for i := range loadUsers {
		users = append(users, w.signUp(fmt.Sprintf("beban%d", i)))
	}
	s.shutdown()

	for round := 1; round <= kills; round++ {
		s = w.start(options{simulation: true})
		before := w.number(`SELECT count(*) FROM trades`)

		ctx, cancel := context.WithCancel(context.Background())
		var accepted atomic.Int64
		var wg sync.WaitGroup
		for _, u := range users {
			wg.Add(1)
			go func() {
				defer wg.Done()
				u.trade(ctx, &accepted)
			}()
		}
		// Mati paksa selagi semua pengguna masih mengirim order.
		time.Sleep(1500*time.Millisecond + time.Duration(rand.IntN(1500))*time.Millisecond)
		s.kill()
		cancel()
		wg.Wait()

		// Menyala tanpa bot, supaya keadaannya diam selagi diperiksa.
		s = w.start(options{})
		time.Sleep(200 * time.Millisecond)
		trades := w.number(`SELECT count(*) FROM trades`) - before
		if trades < 20 {
			t.Fatalf("putaran %d: hanya %d transaksi, beban terlalu kecil untuk menguji apa pun", round, trades)
		}
		for rule, query := range consistency {
			if n := w.number(query); n != 0 {
				t.Fatalf("putaran %d: %s (%d baris)\n%s", round, rule, n, s.log)
			}
		}
		// Grafik dan ticker yang dipulihkan sama dengan candle tersimpan.
		for _, symbol := range []string{"AAPL", "MSFT"} {
			var chart int64
			for _, c := range users[0].candles(symbol) {
				chart += c.Volume
			}
			stored := w.number(`SELECT sum(volume)::bigint FROM candles WHERE symbol = $1`, symbol)
			if ticker := users[0].ticker(symbol); ticker.Volume == nil || *ticker.Volume != stored || chart != stored {
				t.Fatalf("putaran %d, %s: volume tersimpan %d, grafik %d, ticker %+v", round, symbol, stored, chart, ticker)
			}
		}
		// Yang dilayani API sama dengan yang tersimpan, dan dana terkunci sama
		// dengan kebutuhan order beli aktif.
		var reservedTotal int64
		for _, u := range users {
			p := u.portfolio()
			balance := startingCents +
				w.number(`SELECT COALESCE(sum(price_cents * quantity), 0)::bigint FROM trades WHERE seller_id = $1`, u.id) -
				w.number(`SELECT COALESCE(sum(price_cents * quantity), 0)::bigint FROM trades WHERE buyer_id = $1`, u.id)
			reserved := w.number(`SELECT COALESCE(sum(limit_cents * (quantity - filled_quantity)), 0)::bigint FROM orders
				WHERE user_id = $1 AND side = 'BUY' AND status IN ('PENDING', 'PARTIALLY_FILLED')`, u.id)
			if p.Balance != balance || p.Reserved != reserved {
				t.Fatalf("putaran %d, %s: saldo %d terkunci %d, seharusnya %d dan %d", round, u.name, p.Balance, p.Reserved, balance, reserved)
			}
			for _, pos := range p.Positions {
				locked := w.number(`SELECT COALESCE(sum(quantity - filled_quantity), 0)::bigint FROM orders
					WHERE user_id = $1 AND symbol = $2 AND side = 'SELL' AND status IN ('PENDING', 'PARTIALLY_FILLED')`, u.id, pos.Symbol)
				if pos.Reserved != locked {
					t.Fatalf("putaran %d, %s %s: saham terkunci %d, seharusnya %d", round, u.name, pos.Symbol, pos.Reserved, locked)
				}
			}
			reservedTotal += p.Reserved
		}
		t.Logf("putaran %d: %d order diterima, %d transaksi pengguna tersimpan, %d order aktif dipulihkan, $%d terkunci",
			round, accepted.Load(), trades,
			w.number(`SELECT count(*) FROM orders WHERE status IN ('PENDING', 'PARTIALLY_FILLED')`), reservedTotal/100)
		s.shutdown()
	}
}
