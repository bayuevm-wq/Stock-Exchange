package matching

import (
	"crypto/rand"
	mrand "math/rand/v2"
	"testing"

	"github.com/antigravity/exchange/internal/model"
)

// matchesBook membandingkan gauge dengan isi book. STOP yang belum terpicu tidak
// ada di book, jadi tidak dihitung.
func matchesBook(t *testing.T, ec *EngineCoordinator, symbol, when string) {
	t.Helper()
	orders, err := ec.ActiveOrders(symbol)
	if err != nil {
		t.Fatal(err)
	}
	want := map[model.Side]float64{}
	for _, order := range orders {
		if order.Type != model.OrderTypeStop {
			want[order.Side]++
		}
	}
	for _, side := range []model.Side{model.SideBuy, model.SideSell} {
		metric := series(t, "exchange_active_orders", map[string]string{"symbol": symbol, "side": string(side)})
		if metric == nil {
			t.Fatalf("%s: gauge %s belum ada", when, side)
		}
		if got := metric.GetGauge().GetValue(); got != want[side] {
			t.Fatalf("%s: gauge %s = %v, di book %v", when, side, got, want[side])
		}
	}
}

func TestActiveOrdersGaugeFollowsBook(t *testing.T) {
	const symbol = "GAUGE"
	ec := market(t, symbol)

	send(t, ec, symbol, "s1", 1, model.SideSell, model.OrderTypeLimit, 10_000, 10)
	send(t, ec, symbol, "s2", 1, model.SideSell, model.OrderTypeLimit, 10_010, 10)
	send(t, ec, symbol, "b1", 2, model.SideBuy, model.OrderTypeLimit, 9_900, 10)
	matchesBook(t, ec, symbol, "order menunggu")

	stop := &model.Order{ID: "stop", UserID: 3, Symbol: symbol, Side: model.SideBuy, Type: model.OrderTypeStop,
		StopPriceCents: 10_000, PriceCents: 9_950, Quantity: 5}
	if _, err := ec.PlaceOrder(stop); err != nil {
		t.Fatal(err)
	}
	matchesBook(t, ec, symbol, "STOP menunggu")

	// Terisi sebagian memicu STOP, yang lalu menunggu di book.
	send(t, ec, symbol, "b2", 2, model.SideBuy, model.OrderTypeLimit, 10_000, 4)
	matchesBook(t, ec, symbol, "STOP terpicu")
	if orders, _ := ec.ActiveOrders(symbol); len(orders) != 4 {
		t.Fatalf("order aktif: %d, seharusnya 4", len(orders))
	}

	send(t, ec, symbol, "b3", 2, model.SideBuy, model.OrderTypeLimit, 10_000, 6)
	matchesBook(t, ec, symbol, "maker terisi penuh")
	if err := ec.ModifyOrder(symbol, "b1", 2, 10_010, 3); err != nil {
		t.Fatal(err)
	}
	matchesBook(t, ec, symbol, "diubah sampai terisi")
	if ok, err := ec.CancelOrder(symbol, "s2", 1); !ok || err != nil {
		t.Fatal(ok, err)
	}
	matchesBook(t, ec, symbol, "dibatalkan")

	// Menyala ulang: gauge diisi dari order yang dipulihkan.
	orders, _ := ec.ActiveOrders(symbol)
	orders = append(orders,
		model.Order{ID: "r1", UserID: 1, Symbol: symbol, Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 10_100, Quantity: 1},
		model.Order{ID: "r2", UserID: 1, Symbol: symbol, Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 10_101, Quantity: 1})
	restarted, events := NewEngineCoordinator([]string{symbol}, noRisk{})
	go func() {
		for range events {
		}
	}()
	restarted.Start()
	defer restarted.Stop()
	if err := restarted.Restore(orders, map[string]int64{symbol: 10_000}, nil); err != nil {
		t.Fatal(err)
	}
	matchesBook(t, restarted, symbol, "sesudah dipulihkan")
}

// Urutan acak pasang, batal, ubah, dan ganti kuotasi: gauge tetap sama dengan book.
func TestActiveOrdersGaugeUnderRandomOrders(t *testing.T) {
	const symbol = "ACAK"
	ec := market(t, symbol)
	seed := mrand.Uint64()
	random := mrand.New(mrand.NewPCG(seed, 1))
	t.Logf("seed %d", seed)

	sides := []model.Side{model.SideBuy, model.SideSell}
	var ids []string
	for i := range 3000 {
		user := 1 + random.Int64N(3)
		order := &model.Order{ID: rand.Text(), UserID: user, Symbol: symbol, Side: sides[random.IntN(2)],
			Type: model.OrderTypeLimit, PriceCents: 9_950 + random.Int64N(100), Quantity: 1 + random.Int64N(20)}
		switch random.IntN(6) {
		case 0:
			order.Type, order.PriceCents = model.OrderTypeMarket, 0
		case 1:
			order.Type, order.StopPriceCents = model.OrderTypeStop, 9_950+random.Int64N(100)
		}
		// Penolakan (pagar, tidak ada ask) juga tidak boleh menggeser gauge.
		if _, err := ec.PlaceOrder(order); err == nil {
			ids = append(ids, order.ID)
		}
		if len(ids) > 0 && random.IntN(3) == 0 {
			id := ids[random.IntN(len(ids))]
			if random.IntN(2) == 0 {
				_, _ = ec.CancelOrder(symbol, id, user)
			} else {
				_ = ec.ModifyOrder(symbol, id, user, 9_950+random.Int64N(100), 1+random.Int64N(20))
			}
		}
		if i%100 == 0 {
			matchesBook(t, ec, symbol, "acak")
		}
	}
	matchesBook(t, ec, symbol, "akhir")
}
