package risk_test

import (
	"crypto/rand"
	"fmt"
	mrand "math/rand/v2"
	"reflect"
	"sync"
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

type recorder struct {
	mu      sync.Mutex
	changes []model.Change
}

func (r *recorder) Append(c model.Change) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.changes = append(r.changes, c)
}
func (r *recorder) SetPrice(string, int64) {}

// Urutan antrean sama dengan urutan perubahan: potongan antrean di titik mana pun
// adalah keadaan yang sah, walaupun dua saham berjalan bersamaan. Di akhirnya,
// ledger yang dipulihkan dari antrean sama dengan ledger aslinya.
func TestEveryPrefixOfTheQueueIsValid(t *testing.T) {
	const cash, shares = 100_000, 100
	symbols := []string{"AAPL", "MSFT"}
	ids := []int64{1001, 1002, 1003, 1004}
	bot := int64(200)

	pm := risk.NewPortfolioManager()
	for _, id := range append(ids, bot) {
		pm.AddUser(&model.User{ID: id, BalanceCents: cash, IsBot: id == bot})
		for _, symbol := range symbols {
			pm.GrantShares(id, symbol, shares, shares*100)
		}
	}
	journal := &recorder{}
	pm.SetJournal(journal, 0)
	coord, events := matching.NewEngineCoordinator(symbols, pm)
	coord.Start()
	drained := make(chan struct{})
	go func() {
		for range events {
		}
		close(drained)
	}()

	var wg sync.WaitGroup
	for _, id := range append(ids, bot) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var placed []model.Order
			for range 600 {
				symbol := symbols[mrand.IntN(2)]
				price := 95 + mrand.Int64N(11)
				switch roll := mrand.IntN(10); {
				case roll < 7:
					order := &model.Order{ID: rand.Text(), UserID: id, Symbol: symbol, Side: model.SideBuy,
						Type: model.OrderTypeLimit, PriceCents: price, Quantity: 1 + mrand.Int64N(5)}
					if mrand.IntN(2) == 0 {
						order.Side = model.SideSell
					}
					switch mrand.IntN(6) {
					case 0:
						order.Type, order.PriceCents = model.OrderTypeMarket, 0
					case 1:
						order.Type, order.PriceCents, order.StopPriceCents = model.OrderTypeStop, 0, price
					}
					if result, err := coord.PlaceOrder(order); err == nil {
						placed = append(placed, result)
					}
				case len(placed) > 0:
					o := placed[mrand.IntN(len(placed))]
					if roll < 8 {
						coord.ModifyOrder(o.Symbol, o.ID, id, price, 1+mrand.Int64N(5))
					} else {
						coord.CancelOrder(o.Symbol, o.ID, id)
					}
				}
			}
		}()
	}
	wg.Wait()
	coord.Stop()
	<-drained

	type key struct {
		user   int64
		symbol string
	}
	type orderKey struct {
		id       string
		revision int
	}
	balance, held := map[int64]int64{}, map[key]int64{}
	wantBalance, wantHeld := map[int64]int64{}, map[key]int64{}
	orders, filled, traded := map[orderKey]model.Order{}, map[string]int64{}, map[string]int64{}
	positions := map[key]model.Position{}
	last, trades := map[string]int64{}, 0
	for _, id := range ids {
		balance[id], wantBalance[id] = cash, cash
		for _, symbol := range symbols {
			held[key{id, symbol}], wantHeld[key{id, symbol}] = shares, shares
		}
	}
	for i, change := range journal.changes {
		for _, b := range change.Balances {
			balance[b.UserID] = b.BalanceCents
		}
		for _, p := range change.Positions {
			held[key{p.UserID, p.Symbol}] = p.Quantity
			positions[key{p.UserID, p.Symbol}] = p
		}
		for _, o := range change.Orders {
			if o.UserID == bot {
				t.Fatal("order bot dicatat")
			}
			k := orderKey{o.ID, o.Revision}
			filled[o.ID] += o.FilledQuantity - orders[k].FilledQuantity
			orders[k] = o.Order
		}
		if tr := change.Trade; tr != nil {
			trades++
			last[tr.Symbol] = tr.PriceCents
			value := tr.PriceCents * tr.Quantity
			if tr.BuyerID != bot {
				wantBalance[tr.BuyerID] -= value
				wantHeld[key{tr.BuyerID, tr.Symbol}] += tr.Quantity
				traded[tr.BuyerOrderID] += tr.Quantity
			}
			if tr.SellerID != bot {
				wantBalance[tr.SellerID] += value
				wantHeld[key{tr.SellerID, tr.Symbol}] -= tr.Quantity
				traded[tr.SellerOrderID] += tr.Quantity
			}
		}
		if !reflect.DeepEqual(balance, wantBalance) || !reflect.DeepEqual(held, wantHeld) {
			t.Fatalf("potongan sampai %d: saldo atau saham tidak cocok dengan transaksi", i)
		}
		// Hanya order yang baru disentuh yang perlu diperiksa.
		for _, o := range change.Orders {
			if filled[o.ID] != traded[o.ID] {
				t.Fatalf("potongan sampai %d: order %s terisi %d, transaksinya %d", i, o.ID, filled[o.ID], traded[o.ID])
			}
		}
	}
	if trades < 100 {
		t.Fatalf("hanya %d transaksi", trades)
	}

	restored := risk.NewPortfolioManager()
	for _, id := range ids {
		restored.AddUser(&model.User{ID: id, BalanceCents: balance[id]})
		for _, symbol := range symbols {
			p, ok := positions[key{id, symbol}]
			if !ok {
				p = model.Position{UserID: id, Symbol: symbol, Quantity: shares, CostBasisCents: shares * 100}
			}
			if err := restored.RestorePosition(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	for symbol, price := range last {
		restored.RestoreLastPrice(symbol, price)
	}
	active := 0
	for _, o := range orders {
		if o.Status.Active() {
			active++
			if err := restored.RestoreReservation(o); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Harga terakhir asli juga digerakkan transaksi antar-bot, jadi yang dibandingkan
	// saldo, kuncian, dan posisi.
	for _, id := range ids {
		want, _ := pm.GetAccount(id)
		got, _ := restored.GetAccount(id)
		if got.BalanceCents != want.BalanceCents || got.ReservedCents != want.ReservedCents {
			t.Errorf("%d: saldo %d terkunci %d, seharusnya %d dan %d", id,
				got.BalanceCents, got.ReservedCents, want.BalanceCents, want.ReservedCents)
		}
		if a, b := describe(got.Positions), describe(want.Positions); a != b {
			t.Errorf("%d: posisi %s, seharusnya %s", id, a, b)
		}
	}
	t.Logf("%d perubahan, %d transaksi, %d order aktif", len(journal.changes), trades, active)
}

func describe(positions []*model.Position) string {
	out := map[string]string{}
	for _, p := range positions {
		out[p.Symbol] = fmt.Sprintf("%d/%d/%d/%d", p.Quantity, p.ReservedQuantity, p.CostBasisCents, p.RealizedPnLCents)
	}
	return fmt.Sprint(out)
}

func TestRestoreRejectsInconsistentData(t *testing.T) {
	pm := risk.NewPortfolioManager()
	pm.AddUser(&model.User{ID: 1001, BalanceCents: 100})
	order := model.Order{ID: "A", UserID: 1001, Symbol: "AAPL", Side: model.SideBuy, LimitCents: 200, Quantity: 1}
	if err := pm.RestoreReservation(order); err == nil {
		t.Error("kuncian melebihi saldo diterima")
	}
	order.LimitCents = 0
	if err := pm.RestoreReservation(order); err == nil {
		t.Error("order beli tanpa batas harga diterima")
	}
	order.UserID = 5
	if pm.RestoreReservation(order) == nil || pm.RestorePosition(model.Position{UserID: 5}) == nil {
		t.Error("pengguna tak dikenal diterima")
	}
}
