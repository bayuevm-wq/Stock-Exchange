package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/testdb"
)

func open(t *testing.T, database string) *Store {
	t.Helper()
	s, err := Open(context.Background(), database)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// users membuat dua pengguna dan mengembalikan ID-nya.
func users(t *testing.T, s *Store) (int64, int64) {
	t.Helper()
	var ids [2]int64
	for i, name := range []string{"Budi", "siti"} {
		id, err := s.CreateUser(context.Background(), name, "hash", 1_000_000)
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
	}
	return ids[0], ids[1]
}

// batch adalah dua perubahan berurutan: order dipasang, lalu terisi.
func batch(buyer, seller int64) []model.Change {
	at := time.Now().Truncate(time.Microsecond)
	order := model.Order{ID: "O1", UserID: buyer, Symbol: "AAPL", Side: model.SideBuy, Type: model.OrderTypeLimit,
		PriceCents: 1000, LimitCents: 1000, Quantity: 5, Status: model.StatusPending, CreatedAt: at, Seq: 1}
	filled := order
	filled.FilledQuantity, filled.Status = 5, model.StatusFilled
	return []model.Change{
		{Orders: []model.OrderState{{Order: order}}},
		{
			Orders:   []model.OrderState{{Order: filled, ClosedSeq: 3}},
			Balances: []model.Balance{{UserID: buyer, BalanceCents: 995_000}, {UserID: seller, BalanceCents: 1_005_000}},
			Positions: []model.Position{
				{UserID: buyer, Symbol: "AAPL", Quantity: 5, CostBasisCents: 5000},
				{UserID: seller, Symbol: "AAPL", Quantity: 0, RealizedPnLCents: 100},
			},
			Trade: &model.Trade{ID: "T1", BuyerID: buyer, SellerID: seller, Symbol: "AAPL", PriceCents: 1000,
				Quantity: 5, BuyerOrderID: "O1", SellerOrderID: "bot", ExecutedAt: at},
			TradeSeq: 2,
		},
	}
}

// dump adalah seluruh isi tabel ledger.
func dump(t *testing.T, s *Store) string {
	t.Helper()
	var out strings.Builder
	for _, table := range []string{"users", "positions", "orders", "trades", "last_prices", "candles"} {
		var rows string
		if err := s.pool.QueryRow(context.Background(),
			`SELECT COALESCE(string_agg(t::text, E'\n' ORDER BY t::text), '') FROM `+table+` t`).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		out.WriteString(table + ":\n" + rows + "\n")
	}
	return out.String()
}

func TestMigrateTwice(t *testing.T) {
	database := testdb.New(t)
	first := open(t, database)
	id, _ := users(t, first)
	first.Close()

	second := open(t, database)
	defer second.Close()
	if user, err := second.FindUser(context.Background(), "BUDI"); err != nil || user.ID != id {
		t.Fatalf("data sesudah migrasi kedua: %+v %v", user, err)
	}
}

func TestDatabaseConstraints(t *testing.T) {
	s := open(t, testdb.New(t))
	defer s.Close()
	buyer, _ := users(t, s)

	if _, err := s.CreateUser(context.Background(), "bUDI", "hash", 1); !errors.Is(err, model.ErrUsernameTaken) {
		t.Errorf("username beda huruf besar: %v", err)
	}
	for _, query := range []string{
		`UPDATE users SET balance_cents = -1 WHERE id = $1`,
		`INSERT INTO positions VALUES ($1, 'AAPL', -1, 0, 0)`,
		`INSERT INTO positions VALUES ($1, 'AAPL', 0, -1, 0)`,
	} {
		if _, err := s.pool.Exec(context.Background(), query, buyer); err == nil {
			t.Errorf("diterima: %s", query)
		}
	}
}

// Koneksi bisa putus sesudah commit berhasil, jadi potongan yang sama dikirim
// lagi. Hasilnya tidak boleh berubah.
func TestSavingTwiceChangesNothing(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t))
	defer s.Close()
	buyer, seller := users(t, s)
	changes, prices := batch(buyer, seller), map[string]int64{"AAPL": 1000}

	if err := s.save(ctx, changes, prices); err != nil {
		t.Fatal(err)
	}
	once := dump(t, s)
	for _, again := range [][]model.Change{changes, changes} {
		if err := s.save(ctx, again, prices); err != nil {
			t.Fatal(err)
		}
	}
	if twice := dump(t, s); twice != once {
		t.Errorf("berubah:\n%s\n%s", once, twice)
	}
	if !strings.Contains(once, "995000") || !strings.Contains(once, "T1") {
		t.Fatalf("tidak tersimpan:\n%s", once)
	}
}

// Lewat Writer: commit berhasil tetapi jawabannya hilang.
func TestWriterRetriesAfterLostAnswer(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t))
	defer s.Close()
	buyer, seller := users(t, s)

	saves := 0
	lost := func(ctx context.Context, changes []model.Change, prices map[string]int64) error {
		if err := s.save(ctx, changes, prices); err != nil {
			return err
		}
		if saves++; saves == 1 {
			return errors.New("koneksi putus sesudah commit")
		}
		return nil
	}
	w := newWriter(lost, func(err error) { t.Error(err) })
	for _, change := range batch(buyer, seller) {
		w.Append(change)
	}
	w.SetPrice("AAPL", 1000)

	if err := w.flush(ctx); err == nil || w.Healthy() || w.Pending() != 2 {
		t.Fatalf("sesudah gagal: err %v, sehat %v, antrean %d", err, w.Healthy(), w.Pending())
	}
	once := dump(t, s)
	if err := w.flush(ctx); err != nil || !w.Healthy() || w.Pending() != 0 {
		t.Fatalf("percobaan kedua: err %v, antrean %d", err, w.Pending())
	}
	if twice := dump(t, s); twice != once {
		t.Errorf("berubah:\n%s\n%s", once, twice)
	}
}

// Server lama yang kehilangan lock tidak boleh menimpa data server baru.
func TestStaleServerCannotWrite(t *testing.T) {
	ctx := context.Background()
	database := testdb.New(t)
	old := open(t, database)
	defer old.Close()
	old.conn.Close(ctx) // lock lepas, seperti koneksi yang putus

	open(t, database).Close()
	if err := old.save(ctx, nil, nil); !errors.Is(err, ErrStale) {
		t.Fatalf("err = %v, seharusnya ErrStale", err)
	}
}

// Antrean yang tidak bisa disimpan membuat order ditolak, sebelum tumbuh tanpa
// batas. Tidak butuh database.
func TestUnsavedQueueMakesWriterUnhealthy(t *testing.T) {
	broken := errors.New("database mati")
	w := newWriter(func(context.Context, []model.Change, map[string]int64) error { return broken }, nil)
	if !w.Healthy() {
		t.Fatal("antrean kosong harus sehat")
	}
	for range maxPending {
		w.Append(model.Change{})
	}
	if w.Healthy() {
		t.Error("antrean penuh masih dianggap sehat")
	}

	w = newWriter(w.save, nil)
	w.Append(model.Change{})
	w.pending[0].at = time.Now().Add(-2 * maxLag)
	if w.Healthy() {
		t.Error("penulisan yang macet masih dianggap sehat")
	}

	// Potongan yang gagal tetap di antrean, dan harga lama tidak menimpa yang baru.
	w.SetPrice("AAPL", 1)
	w.save = func(context.Context, []model.Change, map[string]int64) error {
		w.SetPrice("AAPL", 2)
		return broken
	}
	if err := w.flush(context.Background()); err == nil || w.Pending() != 1 || w.prices["AAPL"] != 2 {
		t.Errorf("err %v, antrean %d, harga %d", err, w.Pending(), w.prices["AAPL"])
	}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	w.Start()
	if err := w.Close(ctx); err == nil || !strings.Contains(err.Error(), "1 perubahan belum tersimpan") {
		t.Errorf("Close: %v", err)
	}
}
