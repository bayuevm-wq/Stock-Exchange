package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"
)

type historyPage struct {
	Items []json.RawMessage `json:"items"`
	Next  *string           `json:"next_cursor"`
}

type historyItem struct {
	ID     string `json:"id"`
	Seq    int64  `json:"seq"`
	Status string `json:"status"`
	Symbol string `json:"symbol"`
	Side   string `json:"side"`
	Price  int64  `json:"price_cents"`
	Qty    int64  `json:"quantity"`
	Value  int64  `json:"value_cents"`
}

func (u *user) page(path string) (items []historyItem, next *string) {
	u.w.t.Helper()
	var page historyPage
	data := u.must(http.StatusOK, http.MethodGet, path, "")
	if err := json.Unmarshal(data, &page); err != nil || page.Items == nil {
		u.w.t.Fatalf("%s: %s", path, data)
	}
	for _, raw := range page.Items {
		var item historyItem
		json.Unmarshal(raw, &item)
		items = append(items, item)
	}
	return items, page.Next
}

// all mengembalikan semua halaman riwayat apa adanya, terbaru dulu.
func (u *user) all(path string) (items []string) {
	u.w.t.Helper()
	query := path
	for {
		var page historyPage
		data := u.must(http.StatusOK, http.MethodGet, query, "")
		if err := json.Unmarshal(data, &page); err != nil {
			u.w.t.Fatalf("%s: %s", query, data)
		}
		for _, raw := range page.Items {
			items = append(items, string(raw))
		}
		if page.Next == nil {
			return items
		}
		query = path + "?cursor=" + *page.Next
	}
}

// Penulisan tertinggal dari balasan, tetapi order yang baru selesai harus sudah
// ada di riwayat saat diminta.
func TestFinishedOrderIsInHistoryImmediately(t *testing.T) {
	w := newWorld(t)
	w.start(options{})
	budi := w.signUp("budi")
	for i := range 40 {
		id := budi.order("BUY", "LIMIT", 1000, 1, 0)
		budi.must(http.StatusOK, http.MethodDelete, "/api/orders/AAPL/"+id, "")
		items, _ := budi.page("/api/orders/history?limit=1")
		if len(items) != 1 || items[0].ID != id || items[0].Status != "CANCELLED" {
			t.Fatalf("pembatalan ke-%d belum ada di riwayat: %+v", i+1, items)
		}
	}
}

// Selagi penulisan tertahan, riwayat menunggu paling lama sedetik lalu 503.
func TestHistoryWaitsForTheWriteQueue(t *testing.T) {
	w := newWorld(t)
	w.start(options{})
	budi := w.signUp("budi")
	id := budi.order("BUY", "LIMIT", 1000, 1, 0)

	ctx := context.Background()
	conn := w.connect()
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Membaca tetap bisa; menulis order tertahan.
	if _, err := tx.Exec(ctx, `LOCK TABLE orders IN EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	budi.must(http.StatusOK, http.MethodDelete, "/api/orders/AAPL/"+id, "")
	for _, path := range []string{"/api/orders/history", "/api/trades/history"} {
		start := time.Now()
		code, body := budi.call(http.MethodGet, path, "")
		if waited := time.Since(start); code != http.StatusServiceUnavailable || waited < 900*time.Millisecond || waited > 2*time.Second {
			t.Errorf("%s: %d sesudah %v: %s", path, code, waited, body)
		}
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if items, _ := budi.page("/api/orders/history"); len(items) != 1 || items[0].ID != id {
		t.Errorf("sesudah penulisan jalan lagi: %+v", items)
	}
}

// seedHistory menulis order final dan transaksi langsung ke database, selagi
// server mati. Nomor urut i dipakai untuk keduanya; ganjil membeli, genap menjual.
func (w *world) seedHistory(owner, other *user, count int) {
	w.t.Helper()
	w.sql(`INSERT INTO orders (id, revision, user_id, symbol, side, type, price_cents, stop_price_cents,
			limit_cents, quantity, filled_quantity, status, created_at, seq, closed_seq)
		SELECT 'lama-' || $1::bigint || '-' || i, 0, $1, 'AAPL', 'BUY', 'LIMIT', 1000 + i % 100, 0,
			1000 + i % 100, 1, 0, 'CANCELLED', now() - make_interval(secs => $2::int - i), 2 * i - 1, 2 * i
		FROM generate_series(1, $2::int) i`, owner.id, count)
	w.sql(`INSERT INTO trades (id, buyer_id, seller_id, symbol, price_cents, quantity, buyer_order_id,
			seller_order_id, executed_at, seq)
		SELECT 'trx-' || $1::bigint || '-' || i,
			CASE WHEN i % 2 = 1 THEN $1 ELSE $2 END, CASE WHEN i % 2 = 1 THEN $2 ELSE $1 END,
			'AAPL', 1000 + i % 100, 1 + i % 3, 'b', 's', now() - make_interval(secs => $3::int - i), 2 * i - 1
		FROM generate_series(1, $3::int) i`, owner.id, other.id, count)
}

func TestHistoryPages(t *testing.T) {
	w := newWorld(t)
	s := w.start(options{})
	budi, siti, lain := w.signUp("budi"), w.signUp("siti"), w.signUp("lain")
	s.shutdown()
	w.seedHistory(budi, siti, 130)
	w.sql(`INSERT INTO last_prices VALUES ('AAPL', 1000)`)
	w.start(options{})

	// pages menelusuri semua halaman dan menuntut urutan turun tanpa kembar.
	pages := func(path string) (sizes []int, seqs []int64) {
		query := path
		for {
			items, next := budi.page(query)
			sizes = append(sizes, len(items))
			for _, item := range items {
				if len(seqs) > 0 && item.Seq >= seqs[len(seqs)-1] {
					t.Fatalf("%s: urutan %d sesudah %d", path, item.Seq, seqs[len(seqs)-1])
				}
				seqs = append(seqs, item.Seq)
			}
			if next == nil {
				return sizes, seqs
			}
			query = path + "&cursor=" + *next
		}
	}
	for _, path := range []string{"/api/orders/history?", "/api/trades/history?"} {
		if sizes, seqs := pages(path); !slices.Equal(sizes, []int{50, 50, 30}) || len(seqs) != 130 {
			t.Errorf("%s bawaan: halaman %v, %d baris", path, sizes, len(seqs))
		}
		if sizes, _ := pages(path + "limit=1000"); !slices.Equal(sizes, []int{100, 30}) {
			t.Errorf("%s limit=1000: halaman %v", path, sizes)
		}
		// Halaman yang penuh pas di akhir tidak menjanjikan halaman kosong.
		if sizes, _ := pages(path + "limit=65"); !slices.Equal(sizes, []int{65, 65}) {
			t.Errorf("%s limit=65: halaman %v", path, sizes)
		}
		for _, bad := range []string{"limit=0", "limit=-1", "limit=abc", "cursor=abc", "cursor=-5"} {
			budi.must(http.StatusBadRequest, http.MethodGet, path+bad, "")
		}
		lain.must(http.StatusOK, http.MethodGet, path, "")
		if items, next := lain.page(path); len(items) != 0 || next != nil {
			t.Errorf("%s: pengguna lain melihat %d baris", path, len(items))
		}
		w.client("tamu").must(http.StatusUnauthorized, http.MethodGet, path, "")
	}

	// Order baru di antara dua halaman tidak menggeser halaman berikutnya.
	_, next := budi.page("/api/orders/history")
	second, _ := budi.page("/api/orders/history?cursor=" + *next)
	id := budi.order("BUY", "LIMIT", 100, 1, 0)
	budi.must(http.StatusOK, http.MethodDelete, "/api/orders/AAPL/"+id, "")
	if again, _ := budi.page("/api/orders/history?cursor=" + *next); !slices.Equal(second, again) {
		t.Error("halaman kedua berubah sesudah ada order baru")
	}
	if first, _ := budi.page("/api/orders/history"); first[0].ID != id {
		t.Errorf("order baru tidak di paling atas: %+v", first[0])
	}

	// Transaksi: sisi dan nilai dari sudut pemilik, tanpa lawannya.
	trades, _ := budi.page("/api/trades/history?limit=2")
	// Baris ke-130 genap (jual), ke-129 ganjil (beli).
	want := []historyItem{
		{Seq: 259, Symbol: "AAPL", Side: "SELL", Price: 1030, Qty: 2, Value: 2060},
		{Seq: 257, Symbol: "AAPL", Side: "BUY", Price: 1029, Qty: 1, Value: 1029},
	}
	if !slices.Equal(trades, want) {
		t.Errorf("transaksi terbaru: %+v", trades)
	}
	// Persis kolom ini, jadi tidak ada ID pengguna, order, atau transaksi.
	allowed := []string{"executed_at", "price_cents", "quantity", "seq", "side", "symbol", "value_cents"}
	for _, raw := range budi.all("/api/trades/history") {
		var fields map[string]any
		json.Unmarshal([]byte(raw), &fields)
		if got := slices.Sorted(maps.Keys(fields)); !slices.Equal(got, allowed) {
			t.Fatalf("kolom riwayat transaksi: %v", got)
		}
	}
}
