package risk_test

import (
	crand "crypto/rand"
	"errors"
	"testing"

	"github.com/antigravity/exchange/internal/book"
	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

const buyer, seller, other = 1, 2, 3

// market adalah engine AAPL dengan tiga pengguna: masing-masing $1.000 dan 100 lembar.
type market struct {
	t     *testing.T
	pm    *risk.PortfolioManager
	coord *matching.EngineCoordinator
}

func newMarket(t *testing.T) market {
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	coord.Start()
	go func() {
		for range events {
		}
	}()
	t.Cleanup(coord.Stop)
	for _, id := range []int64{buyer, seller, other} {
		pm.AddUser(&model.User{ID: id, BalanceCents: 100_000})
		pm.GrantShares(id, "AAPL", 100, 100_000)
	}
	return market{t, pm, coord}
}

func (m market) place(user int64, side model.Side, typ model.OrderType, price, stop, qty int64) (model.Order, error) {
	return m.coord.PlaceOrder(&model.Order{ID: crand.Text(), UserID: user, Symbol: "AAPL",
		Side: side, Type: typ, PriceCents: price, StopPriceCents: stop, Quantity: qty})
}

func (m market) must(user int64, side model.Side, typ model.OrderType, price, stop, qty int64) model.Order {
	m.t.Helper()
	order, err := m.place(user, side, typ, price, stop, qty)
	if err != nil {
		m.t.Fatal(err)
	}
	return order
}

// limit memasang order LIMIT.
func (m market) limit(user int64, side model.Side, price, qty int64) model.Order {
	m.t.Helper()
	return m.must(user, side, model.OrderTypeLimit, price, 0, qty)
}

// want memeriksa saldo, dana terkunci, jumlah lembar, dan lembar terkunci.
func (m market) want(user, balance, reserved, shares, locked int64) {
	m.t.Helper()
	account, err := m.pm.GetAccount(user)
	if err != nil || len(account.Positions) != 1 {
		m.t.Fatalf("akun %d: %+v %v", user, account, err)
	}
	p := account.Positions[0]
	got := [4]int64{account.BalanceCents, account.ReservedCents, p.Quantity, p.ReservedQuantity}
	if want := [4]int64{balance, reserved, shares, locked}; got != want {
		m.t.Errorf("pengguna %d: saldo/terkunci/lembar/terkunci = %v, seharusnya %v", user, got, want)
	}
}

func (m market) cancel(user int64, order model.Order) {
	m.t.Helper()
	if ok, err := m.coord.CancelOrder("AAPL", order.ID, user); err != nil || !ok {
		m.t.Fatalf("batal: %v %v", ok, err)
	}
	// Batal kedua tidak boleh melepas kuncian lagi.
	if ok, _ := m.coord.CancelOrder("AAPL", order.ID, user); ok {
		m.t.Fatal("order dibatalkan dua kali")
	}
}

const buy, sell = model.SideBuy, model.SideSell

func TestLimitBuy(t *testing.T) {
	m := newMarket(t)
	order := m.limit(buyer, buy, 1000, 10)
	m.want(buyer, 100_000, 10_000, 100, 0) // kunci
	m.limit(seller, sell, 1000, 4)
	m.want(buyer, 96_000, 6_000, 104, 0) // terisi sebagian
	m.cancel(buyer, order)
	m.want(buyer, 96_000, 0, 104, 0) // batal
}

func TestLimitBuyFilledCheaperReleasesTheDifference(t *testing.T) {
	m := newMarket(t)
	m.limit(seller, sell, 700, 10)
	m.limit(buyer, buy, 1000, 10)
	m.want(buyer, 93_000, 0, 110, 0)
}

func TestLimitSell(t *testing.T) {
	m := newMarket(t)
	order := m.limit(seller, sell, 1000, 30)
	m.want(seller, 100_000, 0, 100, 30)
	m.limit(buyer, buy, 1000, 10)
	m.want(seller, 110_000, 0, 90, 20)
	m.cancel(seller, order)
	m.want(seller, 110_000, 0, 90, 0)
}

func TestMarketBuyLocksFivePercentAboveBestAsk(t *testing.T) {
	m := newMarket(t)
	m.limit(seller, sell, 1001, 5) // ask terbaik; batas = ceil(1001*1,05) = 1052
	m.limit(seller, sell, 1052, 5) // tepat di batas
	m.limit(seller, sell, 1053, 5) // di atas batas, tidak boleh disentuh
	order := m.must(buyer, buy, model.OrderTypeMarket, 0, 0, 20)
	if order.FilledQuantity != 10 || order.Status != model.StatusCancelled {
		t.Errorf("order: terisi %d status %s", order.FilledQuantity, order.Status)
	}
	m.want(buyer, 100_000-5*1001-5*1052, 0, 110, 0) // sisa hangus, kuncian lepas
}

func TestMarketBuyRejections(t *testing.T) {
	m := newMarket(t)
	if _, err := m.place(buyer, buy, model.OrderTypeMarket, 0, 0, 1); !errors.Is(err, risk.ErrNoLiquidity) {
		t.Errorf("tanpa ask: %v", err)
	}
	m.limit(seller, sell, 10_000, 10)
	// 10 lembar di harga 10.000 cukup, tetapi batas 10.500 tidak.
	if _, err := m.place(buyer, buy, model.OrderTypeMarket, 0, 0, 10); !errors.Is(err, risk.ErrInsufficientBalance) {
		t.Errorf("dana untuk batas harga kurang: %v", err)
	}
	m.want(buyer, 100_000, 0, 100, 0)
}

func TestMarketSell(t *testing.T) {
	m := newMarket(t)
	m.limit(buyer, buy, 1000, 4)
	m.must(seller, sell, model.OrderTypeMarket, 0, 0, 10) // 6 sisanya hangus
	m.want(seller, 104_000, 0, 96, 0)
	if _, err := m.place(seller, sell, model.OrderTypeMarket, 0, 0, 97); !errors.Is(err, risk.ErrInsufficientPosition) {
		t.Errorf("menjual lebih dari milik: %v", err)
	}
}

// trigger membuat satu transaksi di harga price di antara dua pengguna lain.
func (m market) trigger(price int64) {
	m.t.Helper()
	m.limit(other, sell, price, 1)
	m.limit(seller, buy, price, 1)
}

func TestStopBuyWithoutLimitPrice(t *testing.T) {
	m := newMarket(t)
	order := m.must(buyer, buy, model.OrderTypeStop, 0, 1001, 10)
	m.want(buyer, 100_000, 10_520, 100, 0) // ceil(1001*1,05) = 1052
	m.cancel(buyer, order)
	m.want(buyer, 100_000, 0, 100, 0)

	m.must(buyer, buy, model.OrderTypeStop, 0, 1001, 10)
	m.limit(other, sell, 1002, 3)
	m.limit(other, sell, 2000, 10) // di atas batas saat dieksekusi
	m.trigger(1001)                // transaksi 1002 tidak terjadi: ask 1001 habis dulu
	m.want(buyer, 100_000-3*1002, 0, 103, 0)
}

func TestStopBuyWithLimitPrice(t *testing.T) {
	m := newMarket(t)
	order := m.must(buyer, buy, model.OrderTypeStop, 1040, 1000, 10)
	m.want(buyer, 100_000, 10_400, 100, 0)
	m.trigger(1000) // jadi LIMIT 1040 yang menunggu di book
	m.want(buyer, 100_000, 10_400, 100, 0)
	m.limit(other, sell, 1020, 4)
	m.want(buyer, 95_840, 6_240, 104, 0) // terisi di harga maker 1040
	m.cancel(buyer, order)
	m.want(buyer, 95_840, 0, 104, 0)
}

func TestStopSellLocksSharesWhileWaiting(t *testing.T) {
	m := newMarket(t)
	order := m.must(buyer, sell, model.OrderTypeStop, 0, 900, 100)
	m.want(buyer, 100_000, 0, 100, 100)
	if _, err := m.place(buyer, sell, model.OrderTypeLimit, 1000, 0, 1); !errors.Is(err, risk.ErrInsufficientPosition) {
		t.Errorf("saham yang terkunci STOP dijual lagi: %v", err)
	}
	if ok, _ := m.coord.CancelOrder("AAPL", order.ID, seller); ok {
		t.Error("pengguna lain membatalkan order STOP")
	}
	if err := m.coord.ModifyOrder("AAPL", order.ID, seller, 1000, 1); !errors.Is(err, book.ErrOrderNotFound) {
		t.Errorf("pengguna lain mengubah order STOP: %v", err)
	}
	if err := m.coord.ModifyOrder("AAPL", order.ID, buyer, 1000, 1); !errors.Is(err, matching.ErrStopModify) {
		t.Errorf("ubah STOP sendiri: %v", err)
	}
	m.cancel(buyer, order)
	m.want(buyer, 100_000, 0, 100, 0)
}

// Order yang akan bertemu order sendiri: sisanya dibatalkan, yang sudah terisi tetap.
func TestNoSelfTrade(t *testing.T) {
	for _, side := range []model.Side{buy, sell} {
		for _, typ := range []model.OrderType{model.OrderTypeLimit, model.OrderTypeMarket} {
			m := newMarket(t)
			opposite, price := sell, int64(1000)
			if side == sell {
				opposite = buy
			}
			m.limit(other, opposite, 1000, 2)
			own := m.limit(buyer, opposite, 1000, 3)
			if typ == model.OrderTypeMarket {
				price = 0
			}
			order := m.must(buyer, side, typ, price, 0, 10)
			if order.FilledQuantity != 2 || order.Status != model.StatusCancelled {
				t.Errorf("%s %s: terisi %d status %s", side, typ, order.FilledQuantity, order.Status)
			}
			m.cancel(buyer, own) // order lama tetap ada
			account, _ := m.pm.GetAccount(buyer)
			if account.ReservedCents != 0 || account.Positions[0].ReservedQuantity != 0 {
				t.Errorf("%s %s: kuncian tersisa %+v", side, typ, account)
			}
		}
	}
}

// Ubah order: kuncian lama dan baru ditukar sekaligus; bila gagal, order lama
// tetap di posisi antreannya.
func TestModifySwapsReservation(t *testing.T) {
	m := newMarket(t)
	first := m.limit(buyer, buy, 1000, 50)
	m.limit(other, buy, 1000, 50)
	m.limit(buyer, buy, 500, 100) // seluruh $1.000 sekarang terkunci
	for name, change := range map[string][2]int64{"harga": {1001, 50}, "jumlah": {1000, 51}} {
		if err := m.coord.ModifyOrder("AAPL", first.ID, buyer, change[0], change[1]); !errors.Is(err, risk.ErrInsufficientBalance) {
			t.Errorf("%s: %v", name, err)
		}
	}
	m.want(buyer, 100_000, 100_000, 100, 0)
	m.limit(seller, sell, 1000, 10)
	m.want(buyer, 90_000, 90_000, 110, 0) // yang pertama antre tetap terisi dulu
	m.want(other, 100_000, 50_000, 100, 0)

	// Turun harga melepas selisihnya, dan dana lama ikut dihitung untuk yang baru.
	if err := m.coord.ModifyOrder("AAPL", first.ID, buyer, 800, 50); err != nil {
		t.Fatal(err)
	}
	m.want(buyer, 90_000, 90_000, 110, 0)

	ask := m.limit(seller, sell, 2000, 60)
	if err := m.coord.ModifyOrder("AAPL", ask.ID, seller, 2000, 90); err != nil {
		t.Fatal(err) // 90 = 30 yang bebas + 60 yang sedang terkunci
	}
	if err := m.coord.ModifyOrder("AAPL", ask.ID, seller, 2000, 91); !errors.Is(err, risk.ErrInsufficientPosition) {
		t.Errorf("menjual lebih dari milik: %v", err)
	}
	m.want(seller, 110_000, 0, 90, 90)
}

func TestModifyIntoFillSettlesBeforeReply(t *testing.T) {
	m := newMarket(t)
	m.limit(seller, sell, 900, 5)
	order := m.limit(buyer, buy, 800, 5)
	if err := m.coord.ModifyOrder("AAPL", order.ID, buyer, 1000, 5); err != nil {
		t.Fatal(err)
	}
	m.want(buyer, 95_500, 0, 105, 0)
	m.want(seller, 104_500, 0, 95, 0)
}

func TestRejectionsLockNothing(t *testing.T) {
	m := newMarket(t)
	for name, order := range map[string]model.Order{
		"side":           {UserID: buyer, Side: "HOLD", Type: model.OrderTypeLimit, PriceCents: 100, Quantity: 1},
		"tipe":           {UserID: buyer, Side: buy, Type: "NGAWUR", PriceCents: 100, Quantity: 1},
		"market+harga":   {UserID: buyer, Side: buy, Type: model.OrderTypeMarket, PriceCents: 1, Quantity: 1},
		"jumlah":         {UserID: buyer, Side: buy, Type: model.OrderTypeLimit, PriceCents: 100},
		"tanpa dana":     {UserID: buyer, Side: buy, Type: model.OrderTypeLimit, PriceCents: 100_001, Quantity: 1},
		"tanpa saham":    {UserID: buyer, Side: sell, Type: model.OrderTypeLimit, PriceCents: 100, Quantity: 101},
		"tanpa akun":     {UserID: 99, Side: buy, Type: model.OrderTypeLimit, PriceCents: 100, Quantity: 1},
		"STOP kemahalan": {UserID: buyer, Side: buy, Type: model.OrderTypeStop, StopPriceCents: 100_000, Quantity: 1},
	} {
		order.ID, order.Symbol = crand.Text(), "AAPL"
		if _, err := m.coord.PlaceOrder(&order); err == nil {
			t.Errorf("%s: diterima", name)
		}
	}
	m.want(buyer, 100_000, 0, 100, 0)
	if orders, _ := m.coord.ActiveOrders("AAPL"); len(orders) != 0 {
		t.Errorf("order ditolak tetap aktif: %+v", orders)
	}
}

func TestLedgerGuards(t *testing.T) {
	m := newMarket(t)
	order := &model.Order{ID: "X", UserID: buyer, Symbol: "AAPL", Side: buy, Type: model.OrderTypeLimit, PriceCents: 10, Quantity: 1}
	if err := m.pm.Reserve(order, 0); err != nil {
		t.Fatal(err)
	}
	if err := m.pm.Reserve(order, 0); !errors.Is(err, risk.ErrReservation) {
		t.Errorf("ID dipakai dua kali: %v", err)
	}
	if err := m.pm.Replace("tidak ada", 10, 1); !errors.Is(err, risk.ErrReservation) {
		t.Errorf("tanpa kuncian: %v", err)
	}
	if err := m.pm.Replace("X", 10, 0); !errors.Is(err, risk.ErrInvalidQuantity) {
		t.Errorf("jumlah 0: %v", err)
	}
	m.pm.Release("X")
	m.pm.Release("X")
	m.want(buyer, 100_000, 0, 100, 0)

	m.pm.GrantShares(99, "AAPL", 1, 1)
	if _, err := m.pm.GetAccount(99); !errors.Is(err, risk.ErrUnknownUser) {
		t.Errorf("akun tidak ada: %v", err)
	}
	if _, _, _, err := m.pm.GetPortfolio(99); err == nil {
		t.Error("portofolio akun tidak ada")
	}
	if _, ok := m.pm.GetUser(99); ok || m.pm.IsBot(99) || m.pm.IsBot(buyer) {
		t.Error("akun tidak ada atau bukan bot")
	}
	if user, ok := m.pm.GetUser(buyer); !ok || user.BalanceCents != 100_000 {
		t.Errorf("GetUser: %+v", user)
	}
}
