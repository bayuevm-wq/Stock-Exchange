package risk_test

import (
	crand "crypto/rand"
	"errors"
	"math/rand/v2"
	"sync"
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

// Ribuan order, ubah, dan batal dari banyak pengguna bermodal kecil secara
// bersamaan, dengan API baca ikut berjalan. Setelah setiap putaran: uang dan
// lembar tidak bertambah atau berkurang, tidak ada yang minus, dan kuncian tiap
// pengguna sama dengan kebutuhan order aktifnya.
func TestRandomTradingKeepsInvariants(t *testing.T) {
	randomOrders(t, 9_900, 10_100, false)
}

// Sama, dengan harga yang sering di luar pagar: order ditolak, dan STOP yang
// terpicu dipotong. Kuncian tetap harus tepat.
func TestRandomOrdersAgainstTheFence(t *testing.T) {
	randomOrders(t, 9_000, 11_000, true)
}

// randomOrders menjalankan perintah acak dengan harga low..high.
func randomOrders(t *testing.T, low, high int64, fenced bool) {
	t.Helper()
	const users, rounds, steps = 8, 40, 200
	const startShares, startCash = 200, 2_000_000 // $20.000
	symbols := []string{"AAPL", "MSFT"}

	seed := rand.Uint64()
	t.Logf("seed %d", seed) // tercetak bila tes gagal

	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator(symbols, pm)
	coord.Start()
	drained := make(chan int)
	var cut int // STOP berharga limit yang sisanya dibatalkan pagar
	go func() {
		trades := 0
		for ev := range events {
			if ev.Type == matching.EventTrade {
				trades++
			}
			if o, ok := ev.Data.(*model.Order); ok && ev.Type == matching.EventOrderCancelled && o.NoRest {
				cut++
			}
		}
		drained <- trades
	}()

	for id := int64(1); id <= users; id++ {
		pm.AddUser(&model.User{ID: id, BalanceCents: startCash})
		for _, symbol := range symbols {
			// Biaya yang tidak habis dibagi, supaya pembulatan ikut teruji.
			pm.GrantShares(id, symbol, startShares, startShares*97+id)
		}
	}

	type totals struct {
		cash   int64
		shares map[string]int64
		basis  [users + 1]int64 // saldo + total biaya - laba, per pengguna
	}
	// check memeriksa semua invarian selagi tidak ada perintah yang berjalan.
	check := func(round int) totals {
		t.Helper()
		var cash [users + 1]int64
		locked := [users + 1]map[string]int64{}
		for id := range locked {
			locked[id] = map[string]int64{}
		}
		for _, symbol := range symbols {
			orders, err := coord.ActiveOrders(symbol)
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range orders {
				remaining := o.Quantity - o.FilledQuantity
				if o.Side == model.SideSell {
					locked[o.UserID][symbol] += remaining
					continue
				}
				// Dihitung dari aturannya, bukan dari angka milik engine.
				unit := o.PriceCents
				if unit == 0 {
					unit = (o.StopPriceCents*105 + 99) / 100
				}
				cash[o.UserID] += unit * remaining
			}
		}

		sum := totals{shares: map[string]int64{}}
		for id := int64(1); id <= users; id++ {
			account, err := pm.GetAccount(id)
			if err != nil {
				t.Fatal(err)
			}
			if account.ReservedCents != cash[id] {
				t.Fatalf("seed %d putaran %d: pengguna %d mengunci %d sen, order aktifnya butuh %d",
					seed, round, id, account.ReservedCents, cash[id])
			}
			if account.BalanceCents < 0 || account.ReservedCents < 0 || account.ReservedCents > account.BalanceCents {
				t.Fatalf("seed %d putaran %d: pengguna %d saldo %d terkunci %d",
					seed, round, id, account.BalanceCents, account.ReservedCents)
			}
			sum.cash += account.BalanceCents
			sum.basis[id] = account.BalanceCents
			for _, p := range account.Positions {
				if p.ReservedQuantity != locked[id][p.Symbol] {
					t.Fatalf("seed %d putaran %d: pengguna %d mengunci %d %s, order aktifnya butuh %d",
						seed, round, id, p.ReservedQuantity, p.Symbol, locked[id][p.Symbol])
				}
				delete(locked[id], p.Symbol)
				if p.Quantity < 0 || p.ReservedQuantity < 0 || p.ReservedQuantity > p.Quantity || p.CostBasisCents < 0 {
					t.Fatalf("seed %d putaran %d: pengguna %d posisi %+v", seed, round, id, *p)
				}
				sum.shares[p.Symbol] += p.Quantity
				sum.basis[id] += p.CostBasisCents - p.RealizedPnLCents
			}
			if len(locked[id]) != 0 {
				t.Fatalf("seed %d putaran %d: pengguna %d punya order jual tanpa posisi: %v", seed, round, id, locked[id])
			}
		}
		return sum
	}
	start := check(-1)
	conserved := func(round int) {
		t.Helper()
		got := check(round)
		if got.cash != start.cash {
			t.Fatalf("seed %d putaran %d: total uang %d, awalnya %d", seed, round, got.cash, start.cash)
		}
		for _, symbol := range symbols {
			if got.shares[symbol] != start.shares[symbol] {
				t.Fatalf("seed %d putaran %d: lembar %s %d, awalnya %d",
					seed, round, symbol, got.shares[symbol], start.shares[symbol])
			}
		}
		if got.basis != start.basis {
			t.Fatalf("seed %d putaran %d: ada sen yang hilang: %v, awalnya %v", seed, round, got.basis, start.basis)
		}
	}

	type placed struct{ symbol, id string }
	var open [users + 1][]placed
	var rejected [users + 1]int
	var beyond [users + 1]int // ditolak pagar
	var random [users + 1]*rand.Rand
	for id := range random {
		random[id] = rand.New(rand.NewPCG(seed, uint64(id)))
	}

	// short: ditolak karena dana atau saham kurang.
	short := func(err error) bool {
		return errors.Is(err, risk.ErrInsufficientBalance) || errors.Is(err, risk.ErrInsufficientPosition)
	}

	for round := range rounds {
		var wg sync.WaitGroup
		for user := int64(1); user <= users; user++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r := random[user]
				between := func(low, high int64) int64 { return low + r.Int64N(high-low+1) }
				for range steps {
					symbol := symbols[r.IntN(len(symbols))]
					switch action := r.IntN(10); {
					case (action == 0 || action == 4) && len(open[user]) > 0:
						recent := open[user][max(len(open[user])-20, 0):]
						o := recent[r.IntN(len(recent))]
						coord.CancelOrder(o.symbol, o.id, user)
					case action == 1 && len(open[user]) > 0:
						recent := open[user][max(len(open[user])-20, 0):]
						o := recent[r.IntN(len(recent))]
						err := coord.ModifyOrder(o.symbol, o.id, user, between(low, high), between(1, 25))
						if short(err) {
							rejected[user]++
						}
						if errors.Is(err, matching.ErrPriceFence) {
							beyond[user]++
						}
					default:
						order := &model.Order{ID: crand.Text(), UserID: user, Symbol: symbol,
							Side: model.SideBuy, Type: model.OrderTypeLimit,
							PriceCents: between(low, high), Quantity: between(1, 25)}
						if r.IntN(2) == 0 {
							order.Side = model.SideSell
						}
						switch action {
						case 2:
							order.Type, order.PriceCents = model.OrderTypeMarket, 0
						case 3:
							order.Type, order.StopPriceCents = model.OrderTypeStop, between(low, high)
							if r.IntN(2) == 0 {
								order.PriceCents = 0
							}
						}
						_, err := coord.PlaceOrder(order)
						if short(err) {
							rejected[user]++
						}
						if errors.Is(err, matching.ErrPriceFence) {
							beyond[user]++
						}
						open[user] = append(open[user], placed{symbol, order.ID})
					}
				}
			}()
		}
		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()
		for running := true; running; {
			select {
			case <-done:
				running = false
			default:
				pm.GetAccount(1)
				pm.GetLeaderboard()
				coord.GetSnapshot("AAPL", 5)
			}
		}
		conserved(round)
	}

	// Setelah semua order dibatalkan tidak ada yang masih terkunci.
	for user := int64(1); user <= users; user++ {
		for _, o := range open[user] {
			coord.CancelOrder(o.symbol, o.id, user)
		}
	}
	for _, symbol := range symbols {
		if orders, _ := coord.ActiveOrders(symbol); len(orders) != 0 {
			t.Fatalf("seed %d: %d order %s tidak bisa dibatalkan", seed, len(orders), symbol)
		}
	}
	conserved(rounds)

	coord.Stop()
	trades, refused := <-drained, 0
	for _, n := range rejected {
		refused += n
	}
	outside := 0
	for _, n := range beyond {
		outside += n
	}
	if fenced {
		t.Logf("%d ditolak pagar, %d STOP dipotong", outside, cut)
		if trades < 200 || outside < 4000 || cut < 1 {
			t.Fatalf("seed %d: pagar kurang teruji: %d transaksi, %d ditolak, %d dipotong", seed, trades, outside, cut)
		}
	} else if outside != 0 || trades < 3000 || refused < 500 {
		t.Fatalf("seed %d: hanya %d transaksi dan %d penolakan dana/saham", seed, trades, refused)
	}
	t.Logf("%d transaksi, %d penolakan dana/saham", trades, refused)
}
