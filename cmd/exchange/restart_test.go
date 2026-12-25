package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

type positionView struct {
	Symbol   string `json:"symbol"`
	Quantity int64  `json:"quantity"`
	Reserved int64  `json:"reserved_quantity"`
	Cost     int64  `json:"cost_basis_cents"`
	Realized int64  `json:"realized_pnl_cents"`
}

type portfolioView struct {
	Balance   int64          `json:"balance_cents"`
	Reserved  int64          `json:"reserved_cents"`
	Equity    int64          `json:"total_equity_cents"`
	Positions []positionView `json:"positions"`
}

func (u *user) portfolio() (p portfolioView) {
	u.w.t.Helper()
	data := u.must(http.StatusOK, http.MethodGet, "/api/portfolio", "")
	if err := json.Unmarshal(data, &p); err != nil {
		u.w.t.Fatalf("portofolio: %s", data)
	}
	slices.SortFunc(p.Positions, func(a, b positionView) int { return strings.Compare(a.Symbol, b.Symbol) })
	return p
}

// list mengembalikan tiap elemen daftar JSON apa adanya, diurutkan.
func (u *user) list(path string) []string {
	u.w.t.Helper()
	var items []json.RawMessage
	data := u.must(http.StatusOK, http.MethodGet, path, "")
	if err := json.Unmarshal(data, &items); err != nil {
		u.w.t.Fatalf("%s: %s", path, data)
	}
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = string(item)
	}
	slices.Sort(out)
	return out
}

// snapshot adalah semua yang harus sama sesudah menyala ulang.
func (u *user) snapshot() string {
	u.w.t.Helper()
	// Cache riwayat diisi lewat antrean event, sesudah balasan order.
	time.Sleep(200 * time.Millisecond)
	p := u.portfolio()
	data, _ := json.MarshalIndent(map[string]any{
		"portfolio": p,
		"open":      u.list("/api/orders/open"),
		"history":   u.list("/api/orders/history"),
	}, "", " ")
	return string(data)
}

// Akun, saldo, posisi, order LIMIT dan STOP, serta riwayat tetap sama sesudah
// server mati normal maupun dimatikan paksa sedetik sesudah order terakhir.
func TestRestartKeepsEverything(t *testing.T) {
	for name, stop := range map[string]func(*server){
		"mati normal": (*server).shutdown,
		"kill":        func(s *server) { time.Sleep(time.Second); s.kill() },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			s := w.start(options{simulation: true})
			budi := w.signUp("Budi")

			time.Sleep(500 * time.Millisecond) // bot sudah mengisi book
			budi.order("BUY", "MARKET", 0, 10, 0)
			budi.order("SELL", "MARKET", 0, 3, 0)
			// Sisanya tanpa bot: market order bot bisa mengisi order yang jauh dari
			// pasar selagi market maker mengganti kuotasinya, sehingga datanya
			// berubah di antara foto dan kill. Pemulihan selagi bot aktif diuji
			// TestKillDuringLoad.
			s.shutdown()
			s = w.start(options{})
			limit := budi.order("BUY", "LIMIT", 1000, 5, 0)
			budi.must(http.StatusOK, http.MethodPut, "/api/orders/AAPL/"+limit, `{"price_cents":1100,"quantity":4}`)
			gone := budi.order("BUY", "LIMIT", 900, 1, 0)
			budi.must(http.StatusOK, http.MethodDelete, "/api/orders/AAPL/"+gone, "")
			budi.order("SELL", "STOP", 0, 2, 100) // stop $1: tidak terpicu

			before := budi.snapshot()
			p := budi.portfolio()
			if p.Reserved != 4400 || len(p.Positions) != 1 || p.Positions[0].Quantity != 7 || p.Positions[0].Reserved != 2 {
				t.Fatalf("keadaan awal: %+v", p)
			}
			if n := len(budi.list("/api/orders/open")); n != 2 {
				t.Fatalf("%d order aktif, seharusnya LIMIT dan STOP", n)
			}

			stop(s)
			w.start(options{})

			// Token lama tetap berlaku, dan login ulang juga bisa.
			if after := budi.snapshot(); after != before {
				t.Errorf("berubah sesudah menyala ulang.\nsebelum: %s\nsesudah: %s", before, after)
			}
			if code := budi.login(password); code != http.StatusOK {
				t.Errorf("login sesudah menyala ulang: %d", code)
			}
			// Order STOP yang dipulihkan masih bisa dibatalkan, dan kunciannya lepas.
			for _, raw := range budi.list("/api/orders/open") {
				var order struct{ ID string }
				json.Unmarshal([]byte(raw), &order)
				budi.must(http.StatusOK, http.MethodDelete, "/api/orders/AAPL/"+order.ID, "")
			}
			if p := budi.portfolio(); p.Reserved != 0 || p.Positions[0].Reserved != 0 {
				t.Errorf("kuncian tersisa: %+v", p)
			}
		})
	}
}

// Harga acuan bot mulai dari harga terakhir tersimpan, bukan harga awal.
func TestBotsResumeFromSavedPrice(t *testing.T) {
	w := newWorld(t)
	w.start(options{}).shutdown()
	w.sql(`INSERT INTO last_prices VALUES ('AAPL', 30000)`)
	w.start(options{simulation: true})

	viewer := w.client("penonton")
	var book struct {
		Asks []struct {
			Price int64 `json:"price_cents"`
		} `json:"asks"`
	}
	json.Unmarshal(viewer.must(http.StatusOK, http.MethodGet, "/api/market/orderbook/AAPL", ""), &book)
	if len(book.Asks) == 0 || book.Asks[0].Price < 29000 || book.Asks[0].Price > 31000 {
		t.Errorf("ask terbaik %+v, seharusnya di sekitar 30000", book.Asks)
	}
}

// seedShares memberi saham langsung di database, selagi server mati.
func (w *world) seedShares(u *user, quantity, cost int64) {
	w.t.Helper()
	w.sql(`INSERT INTO positions VALUES ($1, 'AAPL', $2, $3, 0)`, u.id, quantity, cost)
}

// Antrean di satu harga, jumlah terisi, dan posisi order yang diubah bertahan.
// Tanpa bot, seluruh angka termasuk ekuitas dan daftar transaksi harus sama.
func TestRestartKeepsQueueOrder(t *testing.T) {
	w := newWorld(t)
	s := w.start(options{})
	users := []*user{w.signUp("pertama"), w.signUp("kedua"), w.signUp("ketiga"), w.signUp("pembeli")}
	first, second, third, buyer := users[0], users[1], users[2], users[3]
	s.shutdown()
	for _, seller := range users[:3] {
		w.seedShares(seller, 10, 1000)
	}
	s = w.start(options{})

	firstOrder := first.order("SELL", "LIMIT", 5000, 5, 0)
	second.order("SELL", "LIMIT", 5000, 5, 0)
	third.order("SELL", "LIMIT", 5000, 5, 0)
	buyer.order("BUY", "LIMIT", 5000, 2, 0) // mengisi 2 dari order pertama
	// Diubah: pindah ke belakang antrean, di belakang order ketiga.
	first.must(http.StatusOK, http.MethodPut, "/api/orders/AAPL/"+firstOrder, `{"price_cents":5000,"quantity":3}`)
	buyer.order("BUY", "LIMIT", 5000, 1, 0) // mengisi 1 dari order kedua

	views := func() (out []string) {
		for _, u := range users {
			out = append(out, u.snapshot())
			p := u.portfolio()
			data, _ := json.Marshal(p)
			out = append(out, string(data))
		}
		return append(out, buyer.list("/api/market/trades/AAPL")...)
	}
	before := views()
	s.kill()
	w.start(options{})
	if after := views(); !slices.Equal(before, after) {
		t.Fatalf("berubah:\n%v\n%v", before, after)
	}

	remaining := func(u *user) (n int64) {
		for _, raw := range u.list("/api/orders/open") {
			var order struct {
				Quantity int64 `json:"quantity"`
				Filled   int64 `json:"filled_quantity"`
			}
			json.Unmarshal([]byte(raw), &order)
			n += order.Quantity - order.Filled
		}
		return n
	}
	check := func(a, b, c int64) {
		t.Helper()
		time.Sleep(200 * time.Millisecond)
		if got := []int64{remaining(first), remaining(second), remaining(third)}; !slices.Equal(got, []int64{a, b, c}) {
			t.Fatalf("sisa order = %v, seharusnya %v", got, []int64{a, b, c})
		}
	}
	check(3, 4, 5)
	buyer.order("BUY", "LIMIT", 5000, 4, 0) // sisa order kedua habis dulu
	check(3, 0, 5)
	buyer.order("BUY", "LIMIT", 5000, 5, 0) // lalu ketiga
	check(3, 0, 0)
	buyer.order("BUY", "LIMIT", 5000, 3, 0) // terakhir yang diubah
	check(0, 0, 0)
}

// Keadaan di tengah sebuah perintah: order MARKET yang belum selesai dibatalkan,
// dan order yang seharusnya sudah bertemu dituntaskan saat menyala.
func TestRestartFinishesInterruptedCommands(t *testing.T) {
	w := newWorld(t)
	s := w.start(options{})
	seller, buyer := w.signUp("penjual"), w.signUp("pembeli")
	s.shutdown()
	w.seedShares(seller, 10, 1000)
	insert := `INSERT INTO orders (id, revision, user_id, symbol, side, type, price_cents, stop_price_cents,
		limit_cents, quantity, filled_quantity, status, created_at, seq)
		VALUES ($1, 0, $2, 'AAPL', $3, $4, $5, 0, $6, $7, 0, 'PENDING', now(), $8)`
	w.sql(insert, "JUAL", seller.id, "SELL", "LIMIT", 2000, 0, 2, 1)
	w.sql(insert, "BELI", buyer.id, "BUY", "LIMIT", 2500, 2500, 3, 2) // bertemu JUAL, sisa 1
	w.sql(insert, "PASAR", buyer.id, "BUY", "MARKET", 0, 9000, 1, 3)

	w.start(options{})
	time.Sleep(300 * time.Millisecond)
	p := buyer.portfolio()
	if p.Balance != 1_000_000-4000 || p.Reserved != 2500 || len(p.Positions) != 1 || p.Positions[0].Quantity != 2 {
		t.Errorf("pembeli: %+v", p)
	}
	if got := seller.portfolio(); got.Balance != 1_004_000 || got.Positions[0].Quantity != 8 || got.Positions[0].Reserved != 0 {
		t.Errorf("penjual: %+v", got)
	}
	history := strings.Join(buyer.list("/api/orders/history"), "")
	if !strings.Contains(history, `"id":"PASAR"`) || !strings.Contains(history, `"status":"CANCELLED"`) {
		t.Errorf("order MARKET tidak dibatalkan: %s", history)
	}
	if n := w.number(`SELECT count(*) FROM orders WHERE id = 'PASAR' AND status = 'CANCELLED'`); n != 1 {
		t.Error("pembatalan order MARKET tidak tersimpan")
	}
}

// Dana terkunci sesudah menyala sama dengan kebutuhan order beli aktif, dan ID
// pengguna tidak pernah dipakai ulang.
func TestUserIDsComeFromDatabase(t *testing.T) {
	w := newWorld(t)
	s := w.start(options{})
	one, two := w.signUp("satu"), w.signUp("dua")
	if one.id != 1001 || two.id != 1002 {
		t.Fatalf("ID = %d, %d", one.id, two.id)
	}
	two.must(http.StatusBadRequest, http.MethodPost, "/api/register", w.client("SATU").credentials(password))
	s.shutdown()
	w.sql(`DELETE FROM users WHERE id = $1`, two.id)
	w.start(options{})
	// ID yang terpakai pendaftaran gagal pun tidak diulang.
	if three := w.signUp("tiga"); three.id <= two.id {
		t.Errorf("ID %d dipakai ulang", three.id)
	}
	// Token akun yang dihapus ditolak; yang lain tetap berlaku.
	two.must(http.StatusUnauthorized, http.MethodGet, "/api/portfolio", "")
	one.must(http.StatusOK, http.MethodGet, "/api/portfolio", "")
}

func TestAdminPasswordFollowsEnvironment(t *testing.T) {
	w := newWorld(t)
	const first, second = "password-pertama", "password-kedua-1"
	admin := w.client("admin")

	s := w.start(options{adminPassword: first})
	if code := admin.login(first); code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	s.shutdown()

	s = w.start(options{adminPassword: second})
	if code := w.client("admin").login(first); code != http.StatusUnauthorized {
		t.Errorf("password lama: %d", code)
	}
	if code := admin.login(second); code != http.StatusOK {
		t.Errorf("password baru: %d", code)
	}
	admin.must(http.StatusOK, http.MethodGet, "/api/portfolio", "")
	s.shutdown()

	w.start(options{})
	if code := w.client("admin").login(second); code != http.StatusUnauthorized {
		t.Errorf("tanpa ADMIN_PASSWORD: %d", code)
	}
	admin.must(http.StatusUnauthorized, http.MethodGet, "/api/portfolio", "")
}
