package matching

import (
	"testing"

	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

// series mencari satu deret metrik di registry bawaan; nil bila belum ada.
func series(t *testing.T, name string, labels map[string]string) *dto.Metric {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
	next:
		for _, metric := range family.GetMetric() {
			for _, pair := range metric.GetLabel() {
				if want, ok := labels[pair.GetName()]; ok && want != pair.GetValue() {
					continue next
				}
			}
			return metric
		}
	}
	return nil
}

// market adalah satu engine berjalan dengan ledger asli dan dua pengguna bermodal.
func market(t *testing.T, symbol string) *EngineCoordinator {
	t.Helper()
	pm := risk.NewPortfolioManager()
	for _, id := range []int64{1, 2, 3} {
		pm.AddUser(&model.User{ID: id, BalanceCents: 1_000_000_000})
		pm.GrantShares(id, symbol, 1_000_000, 0)
	}
	ec, events := NewEngineCoordinator([]string{symbol}, pm)
	go func() {
		for range events {
		}
	}()
	ec.Start()
	t.Cleanup(ec.Stop)
	return ec
}

// Latensi dicatat sekali untuk tiap order dan perintah, dengan bucket mulai dari
// mikrodetik.
func TestEngineLatencyIsRecordedPerOrder(t *testing.T) {
	const symbol = "LAT"
	ec := market(t, symbol)
	count := func(operation string) uint64 {
		return series(t, "exchange_matching_latency_seconds",
			map[string]string{"symbol": symbol, "operation": operation}).GetHistogram().GetSampleCount()
	}

	for i, id := range []string{"a", "b", "c"} {
		send(t, ec, symbol, id, 1, model.SideSell, model.OrderTypeLimit, 10_000+int64(i), 5)
	}
	send(t, ec, symbol, "beli", 2, model.SideBuy, model.OrderTypeMarket, 0, 1)
	if got := count("place"); got != 4 {
		t.Errorf("order tercatat %d, seharusnya 4", got)
	}
	if err := ec.ModifyOrder(symbol, "b", 1, 10_005, 5); err != nil {
		t.Fatal(err)
	}
	if ok, err := ec.CancelOrder(symbol, "c", 1); !ok || err != nil {
		t.Fatal(ok, err)
	}
	// Tiap kuotasi market maker adalah satu order.
	quotes := []*model.Order{
		{ID: "q1", UserID: 3, Symbol: symbol, Side: model.SideBuy, Type: model.OrderTypeLimit, PriceCents: 9_990, Quantity: 1},
		{ID: "q2", UserID: 3, Symbol: symbol, Side: model.SideSell, Type: model.OrderTypeLimit, PriceCents: 10_010, Quantity: 1},
	}
	if err := ec.ReplaceOrders(symbol, 3, nil, quotes); err != nil {
		t.Fatal(err)
	}
	for operation, want := range map[string]uint64{"modify": 1, "cancel": 1, "quote": 2} {
		if got := count(operation); got != want {
			t.Errorf("%s tercatat %d, seharusnya %d", operation, got, want)
		}
	}

	histogram := series(t, "exchange_matching_latency_seconds",
		map[string]string{"symbol": symbol, "operation": "place"}).GetHistogram()
	if buckets := histogram.GetBucket(); len(buckets) == 0 || buckets[0].GetUpperBound() > 1e-6 {
		t.Errorf("bucket terkecil terlalu kasar: %v", buckets)
	}
	// Jam yang kasar (Windows) akan mencatat nol untuk perintah semikrodetik.
	if sum := histogram.GetSampleSum(); sum <= 0 || sum > 1 {
		t.Errorf("jumlah latensi %v detik", sum)
	}
}

// send memasang satu order LIMIT atau MARKET dan menuntutnya diterima.
func send(t *testing.T, ec *EngineCoordinator, symbol, id string, user int64, side model.Side, typ model.OrderType, priceCents, qty int64) {
	t.Helper()
	if _, err := ec.PlaceOrder(&model.Order{ID: id, UserID: user, Symbol: symbol, Side: side, Type: typ,
		PriceCents: priceCents, Quantity: qty}); err != nil {
		t.Fatalf("%s: %v", id, err)
	}
}
