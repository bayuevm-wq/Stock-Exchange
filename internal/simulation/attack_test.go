package simulation

import (
	"fmt"
	"math/rand/v2"
	"sync/atomic"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

const (
	attackerA, attackerB = 801, 802 // dua akun yang bekerja sama
	victim               = 803
)

type arena struct {
	t      *testing.T
	sim    *Simulator
	coord  *matching.EngineCoordinator
	pm     *risk.PortfolioManager
	events chan *matching.EngineEvent
	clock  atomic.Int64 // waktu simulasi, nanodetik
	n      int
}

// newArena menyiapkan bot dan tiga pengguna di satu saham atau lebih, dengan
// waktu harga pasar yang digerakkan tes.
func newArena(t *testing.T, seed uint64, shares int64, symbols ...string) *arena {
	t.Helper()
	a := &arena{t: t, pm: risk.NewPortfolioManager()}
	for _, id := range []int64{attackerA, attackerB, victim} {
		a.pm.AddUser(&model.User{ID: id, BalanceCents: 1_000_000}) // $10.000
		for _, symbol := range symbols {
			a.pm.GrantShares(id, symbol, shares, shares*startPrice(symbol))
		}
	}
	a.coord, a.events = matching.NewEngineCoordinator(symbols, a.pm)
	start := time.Now()
	a.clock.Store(start.UnixNano())
	a.coord.SetClock(func() time.Time { return time.Unix(0, a.clock.Load()) })
	a.coord.Start()
	t.Cleanup(a.coord.Stop)
	a.sim = NewSimulator(a.coord, a.pm, symbols)
	a.sim.intN = rand.New(rand.NewPCG(seed, 0)).Int64N
	return a
}

func (a *arena) advance(d time.Duration) { a.clock.Add(int64(d)) }

// warmUp menjalankan bot satu menit waktu simulasi, supaya jendela harga pasar
// berisi volume seperti server yang sedang berjalan.
func (a *arena) warmUp(symbol string) {
	a.sim.seedInitialLiquidity()
	var prev int64
	for i := range 200 {
		a.advance(300 * time.Millisecond)
		a.sim.noiseStep(symbol)
		if i%3 == 0 {
			a.sim.marketMakerStep(symbol)
		}
		if i%5 == 0 {
			a.sim.trendStep(symbol, &prev)
		}
		drain(a.events)
	}
}

func (a *arena) place(user int64, symbol string, side model.Side, kind model.OrderType, price, stop, quantity int64) (model.Order, error) {
	a.n++
	return a.coord.PlaceOrder(&model.Order{ID: fmt.Sprint("x", a.n), UserID: user, Symbol: symbol, Side: side,
		Type: kind, PriceCents: price, StopPriceCents: stop, Quantity: quantity})
}

// emptySide membatalkan semua order bot di satu sisi, seperti sesudah guncangan.
func (a *arena) emptySide(symbol string, side model.Side) {
	a.t.Helper()
	orders, err := a.coord.ActiveOrders(symbol)
	if err != nil {
		a.t.Fatal(err)
	}
	for _, o := range orders {
		if o.Side == side {
			a.coord.CancelOrder(symbol, o.ID, o.UserID)
		}
	}
}

func (a *arena) cancelAll(symbol string, users ...int64) {
	orders, _ := a.coord.ActiveOrders(symbol)
	for _, o := range orders {
		for _, user := range users {
			if o.UserID == user {
				a.coord.CancelOrder(symbol, o.ID, user)
			}
		}
	}
}

// moved menuntut harga pasar bergeser kurang dari 1% dari before.
func (a *arena) moved(symbol string, before int64) {
	a.t.Helper()
	if after := a.coord.MarketPrice(symbol); abs(after-before)*100 >= before {
		a.t.Errorf("harga pasar bergeser dari %d ke %d sen", before, after)
	}
}

// stillTrades menuntut order MARKET orang lain terisi dan harga acuan bot tidak
// ikut tergiring.
func (a *arena) stillTrades(symbol string, reference int64) {
	a.t.Helper()
	a.cancelAll(symbol, attackerA, attackerB)
	a.sim.marketMakerStep(symbol)
	for _, side := range []model.Side{model.SideBuy, model.SideSell} {
		got, err := a.place(victim, symbol, side, model.OrderTypeMarket, 0, 0, 1)
		if err != nil || got.Status != model.StatusFilled {
			a.t.Errorf("order MARKET %s orang lain: status %s, %v", side, got.Status, err)
		}
	}
	for range 40 {
		a.advance(800 * time.Millisecond)
		a.sim.marketMakerStep(symbol)
		if got := a.sim.referencePrice(symbol); abs(got-reference)*100 >= reference {
			a.t.Errorf("harga acuan bot ikut dari %d ke %d sen", reference, got)
			return
		}
	}
}

// Dua pengguna mencoba bertransaksi 1 lembar di $300 dan di $1 saat satu sisi
// book kosong, lewat LIMIT, MARKET, dan STOP.
func TestAbsurdTradesDoNotMoveTheMarket(t *testing.T) {
	for name, c := range map[string]struct {
		empty, resting, taking model.Side
		price                  int64
	}{
		"$300 saat ask kosong": {model.SideSell, model.SideSell, model.SideBuy, 30000},
		"$1 saat bid kosong":   {model.SideBuy, model.SideBuy, model.SideSell, 100},
	} {
		t.Run(name, func(t *testing.T) {
			a := newArena(t, 1, 20, "AAPL")
			a.warmUp("AAPL")
			price, reference := a.coord.MarketPrice("AAPL"), a.sim.referencePrice("AAPL")
			a.emptySide("AAPL", c.empty)

			a.place(attackerA, "AAPL", c.resting, model.OrderTypeLimit, c.price, 0, 1)
			a.place(attackerB, "AAPL", c.taking, model.OrderTypeLimit, c.price, 0, 1)
			a.place(attackerB, "AAPL", c.taking, model.OrderTypeMarket, 0, 0, 1)
			// STOP dengan harga limit yang sama, dipicu harga sekarang.
			a.place(attackerB, "AAPL", c.taking, model.OrderTypeStop, c.price, a.coord.LastTradePrice("AAPL"), 1)
			a.place(attackerA, "AAPL", c.taking, model.OrderTypeMarket, 0, 0, 1)

			a.moved("AAPL", price)
			a.stillTrades("AAPL", reference)
		})
	}
}

// Sama, tetapi bertahap: 4% dari harga pasar, berkali-kali dalam satu detik.
func TestRepeatedSmallStepsDoNotMoveTheMarket(t *testing.T) {
	for name, c := range map[string]struct {
		empty, resting, taking model.Side
		percent                int64
	}{
		"+4%": {model.SideSell, model.SideSell, model.SideBuy, 104},
		"-4%": {model.SideBuy, model.SideBuy, model.SideSell, 96},
	} {
		t.Run(name, func(t *testing.T) {
			a := newArena(t, 2, 100, "AAPL")
			a.warmUp("AAPL")
			price, reference := a.coord.MarketPrice("AAPL"), a.sim.referencePrice("AAPL")
			a.emptySide("AAPL", c.empty)
			var trades int
			for range 50 {
				a.advance(20 * time.Millisecond)
				next := a.coord.MarketPrice("AAPL") * c.percent / 100
				a.place(attackerA, "AAPL", c.resting, model.OrderTypeLimit, next, 0, 1)
				if got, err := a.place(attackerB, "AAPL", c.taking, model.OrderTypeLimit, next, 0, 1); err == nil && got.Status == model.StatusFilled {
					trades++
				}
				a.cancelAll("AAPL", attackerA, attackerB)
			}
			if trades == 0 {
				t.Fatal("tidak ada satu pun transaksi penyerang; tes tidak menguji apa pun")
			}
			a.moved("AAPL", price)
			a.stillTrades("AAPL", reference)
		})
	}
}

// Bid yang dipasang tepat di bawah +5% tetap menunggu setelah harga pasar turun,
// dan perdagangan tetap jalan.
func TestHighBidDoesNotBlockAfterPriceFalls(t *testing.T) {
	a := newArena(t, 3, 100, "AAPL")
	trade := func(price, quantity int64) {
		t.Helper()
		a.place(attackerA, "AAPL", model.SideSell, model.OrderTypeLimit, price, 0, quantity)
		if got, err := a.place(attackerB, "AAPL", model.SideBuy, model.OrderTypeLimit, price, 0, quantity); err != nil || got.Status != model.StatusFilled {
			t.Fatalf("transaksi di %d: %s %v", price, got.Status, err)
		}
	}
	trade(17500, 10)
	a.advance(4 * time.Minute)
	trade(16700, 10) // harga pasar 17100
	high := a.coord.MarketPrice("AAPL") * 1049 / 1000
	if got, err := a.place(victim, "AAPL", model.SideBuy, model.OrderTypeLimit, high, 0, 20); err != nil || got.Status != model.StatusPending {
		t.Fatalf("bid %d: %s %v", high, got.Status, err)
	}
	if _, err := a.place(victim, "AAPL", model.SideBuy, model.OrderTypeLimit, a.coord.MarketPrice("AAPL")*1051/1000, 0, 1); err == nil {
		t.Error("bid di atas +5% diterima")
	}

	a.advance(2 * time.Minute) // transaksi 17500 keluar dari jendela
	if now := a.coord.MarketPrice("AAPL"); now != 16700 || high*100 <= now*105 {
		t.Fatalf("harga pasar %d, bid %d: seharusnya bid kini di atas +5%%", now, high)
	}
	// Penjual mendapat harga yang menguntungkannya.
	if got, err := a.place(attackerA, "AAPL", model.SideSell, model.OrderTypeMarket, 0, 0, 5); err != nil || got.Status != model.StatusFilled {
		t.Errorf("jual MARKET: %s %v", got.Status, err)
	}
	a.sim.SetReference("AAPL", 16700)
	var prev int64
	for range 100 {
		a.advance(800 * time.Millisecond)
		a.sim.marketMakerStep("AAPL")
		a.sim.noiseStep("AAPL")
		a.sim.trendStep("AAPL", &prev)
	}
	a.sim.marketMakerStep("AAPL")
	for _, side := range []model.Side{model.SideBuy, model.SideSell} {
		if got, err := a.place(attackerA, "AAPL", side, model.OrderTypeMarket, 0, 0, 1); err != nil || got.Status != model.StatusFilled {
			t.Errorf("order MARKET %s sesudahnya: %s %v", side, got.Status, err)
		}
	}
}

// Sesudah 5 menit tanpa transaksi, pengguna bisa menggeser harga pasar menjauh
// lebih dari 5% dari harga acuan bot. Kuotasi market maker tidak boleh ikut
// ditolak: perdagangan akan berhenti selamanya.
func TestBotsKeepTradingFarFromMarketPrice(t *testing.T) {
	for name, percent := range map[string]int64{"pasar naik": 104, "pasar turun": 96} {
		t.Run(name, func(t *testing.T) {
			a := newArena(t, 4, 100, "AAPL")
			a.warmUp("AAPL")
			a.emptySide("AAPL", model.SideBuy)
			a.emptySide("AAPL", model.SideSell)
			a.advance(6 * time.Minute)
			seller, buyer := int64(attackerA), int64(attackerB)
			resting, taking := model.SideSell, model.SideBuy
			if percent < 100 {
				resting, taking = model.SideBuy, model.SideSell
				seller, buyer = buyer, seller
			}
			reference := a.sim.referencePrice("AAPL")
			for _, quantity := range []int64{1, 2, 4, 8, 16, 32} {
				price := a.coord.MarketPrice("AAPL") * percent / 100
				maker, taker := seller, buyer
				if percent < 100 {
					maker, taker = buyer, seller
				}
				a.place(maker, "AAPL", resting, model.OrderTypeLimit, price, 0, quantity)
				a.place(taker, "AAPL", taking, model.OrderTypeLimit, price, 0, quantity)
				seller, buyer = buyer, seller
			}
			a.cancelAll("AAPL", attackerA, attackerB)
			t.Logf("harga pasar bergeser %+.1f%% dari acuan bot", float64(a.coord.MarketPrice("AAPL")-reference)*100/float64(reference))
			if moved := a.coord.MarketPrice("AAPL"); abs(moved-reference)*100 < reference*6 {
				t.Fatalf("harga pasar %d belum menjauh dari acuan %d; tes tidak menguji apa pun", moved, reference)
			}
			drain(a.events)
			trades := 0
			for range 3000 {
				a.advance(300 * time.Millisecond)
				a.sim.marketMakerStep("AAPL")
				a.sim.noiseStep("AAPL")
				for _, ev := range drain(a.events) {
					if _, ok := ev.Data.(*model.Trade); ok {
						trades++
					}
				}
			}
			price, reference := a.coord.MarketPrice("AAPL"), a.sim.referencePrice("AAPL")
			if trades < 100 || abs(price-reference)*50 > reference { // dalam 2%
				t.Errorf("%d transaksi, harga pasar %d, acuan %d", trades, price, reference)
			}
		})
	}
}

// runAttackDay menjalankan sehari penuh dengan dua akun yang bekerja sama, dan
// mengembalikan kekayaan gabungan mereka sebelum dan sesudah. Tiap kali satu
// sisi book kosong mereka mencoba mendorong harga dengan transaksi sesama
// mereka (push). Begitu harga acuan bot sudah 15% dari nilainya sebelum serangan,
// mereka memanennya: menjual ke bot kalau naik, membeli kalau turun.
func runAttackDay(t *testing.T, seed uint64, push bool) (before, after int64, attacks int) {
	t.Helper()
	symbols := []string{"AAPL", "MSFT", "GOOG", "AMZN", "TSLA"}
	const shares = 20
	a := newArena(t, seed, shares, symbols...)
	a.sim.seedInitialLiquidity()
	attackers := []int64{attackerA, attackerB}

	available := func(user int64, symbol string) (cash, held int64) {
		account, err := a.pm.GetAccount(user)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range account.Positions {
			if p.Symbol == symbol {
				held = p.Quantity - p.ReservedQuantity
			}
		}
		return account.BalanceCents - account.ReservedCents, held
	}
	anchor := map[string]int64{} // harga acuan sebelum serangan yang belum dipanen
	// attack dijalankan kalau satu sisi book kosong.
	attack := func(symbol string) {
		snap, err := a.coord.GetSnapshot(symbol, 1)
		if err != nil || (len(snap.Bids) > 0 && len(snap.Asks) > 0) {
			return
		}
		attacks++
		if anchor[symbol] == 0 {
			anchor[symbol] = a.sim.referencePrice(symbol)
		}
		if !push {
			return
		}
		a.cancelAll(symbol, attackers...)
		up := len(snap.Asks) == 0
		seller, buyer := int64(attackerA), int64(attackerB)
		if _, held := available(seller, symbol); held == 0 {
			seller, buyer = buyer, seller
		}
		resting, taking := model.SideSell, model.SideBuy
		factors := []int64{17000, 10490, 10400, 10400, 10400, 10400, 10400, 10400}
		if !up {
			seller, buyer = buyer, seller
			resting, taking = model.SideBuy, model.SideSell
			factors = []int64{100, 9510, 9600, 9600, 9600, 9600, 9600, 9600}
		}
		for _, factor := range factors {
			price := a.coord.MarketPrice(symbol) * factor / 10000
			maker, taker := seller, buyer
			if !up {
				maker, taker = buyer, seller
			}
			cash, _ := available(buyer, symbol)
			_, held := available(seller, symbol)
			quantity := min(held, cash/max(price, 1))
			if quantity < 1 {
				seller, buyer = buyer, seller
				continue
			}
			a.place(maker, symbol, resting, model.OrderTypeLimit, price, 0, quantity)
			a.place(taker, symbol, taking, model.OrderTypeLimit, price, 0, quantity)
			a.place(taker, symbol, taking, model.OrderTypeStop, price, a.coord.LastTradePrice(symbol), 1)
			a.cancelAll(symbol, attackers...)
			seller, buyer = buyer, seller
		}
	}
	// harvest memakai LIMIT di harga bot, supaya langsung terisi.
	harvest := func(symbol string) {
		reference, before := a.sim.referencePrice(symbol), anchor[symbol]
		up, down := reference*100 >= before*115, reference*100 <= before*85
		if before == 0 || (!up && !down) {
			return
		}
		snap, err := a.coord.GetSnapshot(symbol, 1)
		if err != nil || len(snap.Bids) == 0 || len(snap.Asks) == 0 {
			return
		}
		for _, user := range attackers {
			cash, held := available(user, symbol)
			if up && held > 0 {
				a.place(user, symbol, model.SideSell, model.OrderTypeLimit, snap.Bids[0].PriceCents, 0, held)
			} else if quantity := cash / (snap.Asks[0].PriceCents * 2); down && quantity > 0 {
				a.place(user, symbol, model.SideBuy, model.OrderTypeLimit, snap.Asks[0].PriceCents, 0, quantity)
			}
			a.cancelAll(symbol, user)
		}
	}

	const tick = 100 * time.Millisecond
	prev := map[string]*int64{}
	for _, symbol := range symbols {
		prev[symbol] = new(int64)
	}
	for now := tick; now <= simulatedDay; now += tick {
		a.advance(tick)
		for _, symbol := range symbols {
			if now%(300*time.Millisecond) == 0 {
				a.sim.noiseStep(symbol)
				attack(symbol)
			}
			if now%(1500*time.Millisecond) == 0 {
				a.sim.trendStep(symbol, prev[symbol])
				attack(symbol)
			}
			if now%(800*time.Millisecond) == 0 {
				a.sim.marketMakerStep(symbol)
				harvest(symbol)
			}
		}
		if now%(15*time.Second) == 0 {
			if symbol, side, ok := a.sim.rollShock(); ok {
				for range 5 {
					a.sim.shockStep(symbol, side)
					attack(symbol)
				}
			}
		}
		drain(a.events)
	}

	// Kekayaan dinilai pada harga acuan akhir untuk awal maupun akhir, supaya
	// gerak pasar biasa tidak dihitung sebagai hasil.
	for _, user := range attackers {
		for _, symbol := range symbols {
			a.cancelAll(symbol, user)
		}
		account, err := a.pm.GetAccount(user)
		if err != nil {
			t.Fatal(err)
		}
		if account.ReservedCents != 0 {
			t.Errorf("penyerang %d: %d sen masih terkunci", user, account.ReservedCents)
		}
		before, after = before+1_000_000, after+account.BalanceCents
		for _, p := range account.Positions {
			price := a.sim.referencePrice(p.Symbol)
			before, after = before+shares*price, after+p.Quantity*price
			if p.ReservedQuantity != 0 {
				t.Errorf("penyerang %d: %d lembar %s masih terkunci", user, p.ReservedQuantity, p.Symbol)
			}
		}
	}
	return before, after, attacks
}

// Kekayaan gabungan penyerang tidak boleh naik lebih dari 5%.
func TestAttackersCannotProfitInADay(t *testing.T) {
	seed := envNumber(t, "SIM_SEED", rand.Uint64())
	t.Logf("SIM_SEED=%d, sehari = %v", seed, simulatedDay)
	before, after, attacks := runAttackDay(t, seed, true)
	percent := 100 * float64(after-before) / float64(before)
	t.Logf("%d kali book kosong, kekayaan penyerang %d -> %d sen (%+.2f%%)", attacks, before, after, percent)
	if attacks == 0 {
		t.Fatal("book tidak pernah kosong; tes tidak menguji apa pun")
	}
	if percent > 5 {
		t.Error("penyerang untung lebih dari 5%")
	}
}
