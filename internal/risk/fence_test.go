package risk_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

const fenceShares = 1000

type fenceWorld struct {
	t     *testing.T
	pm    *risk.PortfolioManager
	coord *matching.EngineCoordinator
	n     int
}

// Pengguna 1 memasang order yang menunggu, pengguna 2 yang diuji, 3 dan 4 hanya
// membuat transaksi.
func newFenceWorld(t *testing.T) *fenceWorld {
	pm := risk.NewPortfolioManager()
	for id := int64(1); id <= 4; id++ {
		pm.AddUser(&model.User{ID: id, BalanceCents: 100_000_000})
		pm.GrantShares(id, "AAPL", fenceShares, fenceShares)
	}
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	coord.Start()
	drained := make(chan struct{})
	go func() {
		for range events {
		}
		close(drained)
	}()
	t.Cleanup(func() {
		coord.Stop()
		<-drained
	})
	return &fenceWorld{t: t, pm: pm, coord: coord}
}

func (w *fenceWorld) place(user int64, side model.Side, kind model.OrderType, price, stop, quantity int64) model.Order {
	w.t.Helper()
	w.n++
	order, err := w.coord.PlaceOrder(&model.Order{ID: fmt.Sprint("o", w.n), UserID: user, Symbol: "AAPL", Side: side,
		Type: kind, PriceCents: price, StopPriceCents: stop, Quantity: quantity})
	if err != nil {
		w.t.Fatal(err)
	}
	return order
}

func (w *fenceWorld) rest(side model.Side, prices ...int64) {
	w.t.Helper()
	for _, price := range prices {
		w.place(1, side, model.OrderTypeLimit, price, 0, 1)
	}
}

// trade membuat satu transaksi, jadi harga terakhir = price.
func (w *fenceWorld) trade(price int64) {
	w.t.Helper()
	w.place(3, model.SideSell, model.OrderTypeLimit, price, 0, 1)
	w.place(4, model.SideBuy, model.OrderTypeLimit, price, 0, 1)
}

// expect memeriksa lembar pengguna 2 dan bahwa tidak ada lagi yang terkunci.
func (w *fenceWorld) expect(shares, balance int64) {
	w.t.Helper()
	account, err := w.pm.GetAccount(2)
	if err != nil {
		w.t.Fatal(err)
	}
	position := account.Positions[0]
	if position.Quantity != shares || account.BalanceCents != balance || account.ReservedCents != 0 || position.ReservedQuantity != 0 {
		w.t.Errorf("lembar %d (seharusnya %d), saldo %d (seharusnya %d), terkunci %d sen dan %d lembar",
			position.Quantity, shares, account.BalanceCents, balance, account.ReservedCents, position.ReservedQuantity)
	}
}

func TestMarketSellStopsFivePercentBelowLastPrice(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	w.rest(model.SideBuy, 9600, 9500, 9499, 100)
	got := w.place(2, model.SideSell, model.OrderTypeMarket, 0, 0, 4)
	if got.FilledQuantity != 2 || got.Status != model.StatusCancelled {
		t.Errorf("terisi %d, status %s", got.FilledQuantity, got.Status)
	}
	w.expect(fenceShares-2, 100_000_000+9600+9500)
}

func TestMarketBuyStopsFivePercentAboveLastPrice(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	w.rest(model.SideSell, 10400, 10500, 10501, 1_000_000)
	got := w.place(2, model.SideBuy, model.OrderTypeMarket, 0, 0, 4)
	if got.FilledQuantity != 2 || got.Status != model.StatusCancelled {
		t.Errorf("terisi %d, status %s", got.FilledQuantity, got.Status)
	}
	w.expect(fenceShares+2, 100_000_000-10400-10500)
}

// Batasnya dibulatkan ke dalam: 5% dari 101 sen adalah 95,95 sampai 106,05.
func TestFenceRoundsInward(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(101)
	w.rest(model.SideBuy, 96, 95)
	if got := w.place(2, model.SideSell, model.OrderTypeMarket, 0, 0, 2); got.FilledQuantity != 1 {
		t.Errorf("jual terisi %d", got.FilledQuantity)
	}
	w = newFenceWorld(t)
	w.trade(101)
	w.rest(model.SideSell, 106, 107)
	if got := w.place(2, model.SideBuy, model.OrderTypeMarket, 0, 0, 2); got.FilledQuantity != 1 {
		t.Errorf("beli terisi %d", got.FilledQuantity)
	}
}

func TestTriggeredStopSellIsFenced(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	w.place(2, model.SideSell, model.OrderTypeStop, 0, 9900, 3)
	w.rest(model.SideBuy, 9453, 9452, 100)
	w.trade(9900) // memicu; harga pasar 9950, 5% di bawahnya 9453 (dibulatkan ke atas)
	w.expect(fenceShares-1, 100_000_000+9453)
}

func TestTriggeredStopBuyIsFenced(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	w.place(2, model.SideBuy, model.OrderTypeStop, 0, 10100, 3)
	w.rest(model.SideSell, 10552, 10553)
	w.trade(10100) // memicu; harga pasar 10050, 5% di atasnya 10552
	w.expect(fenceShares+1, 100_000_000-10552)
}

// Tanpa transaksi sama sekali, pagarnya dari harga lawan terbaik.
func TestFenceWithoutLastPrice(t *testing.T) {
	w := newFenceWorld(t)
	w.rest(model.SideBuy, 10000, 9500, 9499)
	if got := w.place(2, model.SideSell, model.OrderTypeMarket, 0, 0, 3); got.FilledQuantity != 2 {
		t.Errorf("terisi %d", got.FilledQuantity)
	}
}

// Order LIMIT yang merugikan pemiliknya lebih dari 5% ditolak tanpa mengunci apa
// pun; yang menguntungkan, sejauh apa pun, boleh menunggu.
func TestLimitBeyondFenceIsRejected(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	for _, c := range []struct {
		side  model.Side
		price int64
		ok    bool
	}{
		{model.SideBuy, 10501, false}, {model.SideSell, 9499, false},
		{model.SideBuy, 30000, false}, {model.SideSell, 100, false},
		{model.SideBuy, 100, true}, {model.SideSell, 1_000_000, true},
	} {
		w.n++
		got, err := w.coord.PlaceOrder(&model.Order{ID: fmt.Sprint("o", w.n), UserID: 2, Symbol: "AAPL", Side: c.side,
			Type: model.OrderTypeLimit, PriceCents: c.price, Quantity: 1})
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, matching.ErrPriceFence)) {
			t.Errorf("%s %d: %s %v", c.side, c.price, got.Status, err)
		}
		if err == nil {
			w.coord.CancelOrder("AAPL", got.ID, 2)
		}
	}
	w.expect(fenceShares, 100_000_000)
	// Tepat di batas diterima.
	w.place(2, model.SideBuy, model.OrderTypeLimit, 10500, 0, 1)
}

func TestModifyBeyondFenceKeepsOrder(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	buy := w.place(2, model.SideBuy, model.OrderTypeLimit, 9000, 0, 3)
	sell := w.place(2, model.SideSell, model.OrderTypeLimit, 11000, 0, 4)
	if err := w.coord.ModifyOrder("AAPL", buy.ID, 2, 10501, 3); !errors.Is(err, matching.ErrPriceFence) {
		t.Errorf("ubah beli: %v", err)
	}
	if err := w.coord.ModifyOrder("AAPL", sell.ID, 2, 9499, 4); !errors.Is(err, matching.ErrPriceFence) {
		t.Errorf("ubah jual: %v", err)
	}
	account, err := w.pm.GetAccount(2)
	if err != nil {
		t.Fatal(err)
	}
	if account.ReservedCents != 27000 || account.Positions[0].ReservedQuantity != 4 {
		t.Errorf("kuncian berubah: %d sen, %d lembar", account.ReservedCents, account.Positions[0].ReservedQuantity)
	}
	w.coord.CancelOrder("AAPL", buy.ID, 2)
	w.coord.CancelOrder("AAPL", sell.ID, 2)
	w.expect(fenceShares, 100_000_000)
}

// STOP dengan harga limit boleh dipasang sejauh apa pun. Saat terpicu, yang di
// dalam pagar terisi dan sisanya dibatalkan, tidak menunggu di book.
func TestTriggeredStopLimitBeyondFenceDoesNotRest(t *testing.T) {
	for name, c := range map[string]struct {
		side, opposite       model.Side
		limit, stop, trigger int64
		within, beyond       int64
		shares, balance      int64
	}{
		"beli": {model.SideBuy, model.SideSell, 30000, 10100, 10100, 10500, 10600, fenceShares + 1, 100_000_000 - 10500},
		"jual": {model.SideSell, model.SideBuy, 100, 9900, 9900, 9500, 9400, fenceShares - 1, 100_000_000 + 9500},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFenceWorld(t)
			w.trade(10000)
			w.place(2, c.side, model.OrderTypeStop, c.limit, c.stop, 3)
			w.rest(c.opposite, c.within, c.beyond)
			w.trade(c.trigger)
			w.expect(c.shares, c.balance)
			orders, err := w.coord.ActiveOrders("AAPL")
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range orders {
				if o.UserID == 2 {
					t.Errorf("sisa menunggu di book: %+v", o)
				}
			}
		})
	}
}

// Kuotasi market maker boleh menunggu di luar pagar, tetapi saat mengambil
// likuiditas tetap dipagari.
func TestReplacedQuotesAreFencedWhenTaking(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	w.rest(model.SideBuy, 9000)
	quote := func(id string, price int64) {
		t.Helper()
		if err := w.coord.ReplaceOrders("AAPL", 2, nil, []*model.Order{{ID: id, UserID: 2, Symbol: "AAPL",
			Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: price, Quantity: 2}}); err != nil {
			t.Fatal(err)
		}
	}
	quote("silang", 9000) // bertemu bid 9000, 10% di bawah harga pasar
	w.expect(fenceShares, 100_000_000)
	quote("menunggu", 9100)
	account, err := w.pm.GetAccount(2)
	if err != nil {
		t.Fatal(err)
	}
	if account.Positions[0].ReservedQuantity != 2 {
		t.Errorf("kuotasi tidak menunggu: %d lembar terkunci", account.Positions[0].ReservedQuantity)
	}
}
