package risk_test

import (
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
	w.rest(model.SideBuy, 9405, 9404, 100)
	w.trade(9900) // memicu; 5% di bawah 9900 adalah 9405
	w.expect(fenceShares-1, 100_000_000+9405)
}

// Batas dananya (stop + 5%) selalu lebih ketat daripada pagar, karena STOP beli
// baru terpicu saat harga terakhir sudah mencapai stop.
func TestTriggeredStopBuyIsFenced(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	w.place(2, model.SideBuy, model.OrderTypeStop, 0, 10100, 3)
	w.rest(model.SideSell, 10605, 10606) // keduanya di bawah 10100 + 5% = 10605 dan di atasnya
	w.trade(10100)
	w.expect(fenceShares+1, 100_000_000-10605)
}

// Tanpa transaksi sama sekali, pagarnya dari harga lawan terbaik.
func TestFenceWithoutLastPrice(t *testing.T) {
	w := newFenceWorld(t)
	w.rest(model.SideBuy, 10000, 9500, 9499)
	if got := w.place(2, model.SideSell, model.OrderTypeMarket, 0, 0, 3); got.FilledQuantity != 2 {
		t.Errorf("terisi %d", got.FilledQuantity)
	}
}

// Order LIMIT tidak dipagari: harganya sudah pilihan pemiliknya.
func TestLimitOrdersAreNotFenced(t *testing.T) {
	w := newFenceWorld(t)
	w.trade(10000)
	w.rest(model.SideBuy, 100)
	if got := w.place(2, model.SideSell, model.OrderTypeLimit, 100, 0, 1); got.FilledQuantity != 1 {
		t.Errorf("terisi %d", got.FilledQuantity)
	}
}
