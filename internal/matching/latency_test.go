package matching

// Benchmark latensi engine. Jalankan lewat `go run ./cmd/bench engine` (latensi)
// dan `go run ./cmd/bench overhead` (biaya pencatatan metrik).

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/hrtime"
	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

const (
	benchSymbol    = "BENCH"
	benchMid       = 100_000 // sen
	benchPerLevel  = 10      // order per level harga
	benchMaker     = 1001
	benchTaker     = 1002
	benchInspector = 1003
)

var benchSizes = []int{1_000, 100_000}

// discard menerima perubahan ledger dan membuangnya, supaya biaya menyusunnya
// ikut terukur seperti di server.
type discard struct{}

func (discard) Append(model.Change)    {}
func (discard) SetPrice(string, int64) {}

// latencyBook adalah engine dengan order menunggu yang jumlahnya tetap.
type latencyBook struct {
	b       *testing.B
	ec      *EngineCoordinator
	e       *Engine
	resting []model.Order
	random  *rand.Rand
	next    int
}

func newLatencyBook(b *testing.B, size int) *latencyBook {
	pm := risk.NewPortfolioManager()
	for _, id := range []int64{benchMaker, benchTaker, benchInspector} {
		pm.AddUser(&model.User{ID: id, BalanceCents: 1 << 60})
		pm.GrantShares(id, benchSymbol, 1<<40, 0)
	}
	pm.SetJournal(discard{}, 0)
	ec, events := NewEngineCoordinator([]string{benchSymbol}, pm)
	go func() {
		for range events {
		}
	}()
	l := &latencyBook{b: b, ec: ec, e: ec.engines[benchSymbol], random: rand.New(rand.NewPCG(1, 2))}
	// Diisi langsung ke book sebelum engine berjalan: lewat perintah, tiap order
	// menyiarkan seluruh book dan pengisiannya terlalu lama.
	for i := range size {
		side, step := model.SideBuy, int64(-1)
		if i%2 == 1 {
			side, step = model.SideSell, 1
		}
		order := l.order(benchMaker, side, benchMid+step*int64(1+i/2/benchPerLevel))
		stored := order
		if err := pm.Reserve(&stored, 0); err != nil {
			b.Fatal(err)
		}
		if _, err := l.e.OrderBook.AddOrder(&stored); err != nil {
			b.Fatal(err)
		}
		l.resting = append(l.resting, order)
	}
	l.e.publishSnapshot()
	return l
}

func (l *latencyBook) order(user int64, side model.Side, price int64) model.Order {
	l.next++
	return model.Order{ID: "o" + strconv.Itoa(l.next), UserID: user, Symbol: benchSymbol, Side: side,
		Type: model.OrderTypeLimit, PriceCents: price, Quantity: 1}
}

// operation adalah satu pengukuran: perintah yang diukur, lalu pemulihan yang
// tidak diukur supaya jumlah order di book kembali seperti semula.
type operation struct {
	place   *model.Order // nil berarti pembatalan
	cancel  model.Order
	restore func()
}

// Perintah dikirim lewat coordinator bila engine berjalan, atau diproses
// langsung bila tidak.
func (l *latencyBook) place(order model.Order) {
	var err error
	if l.e.active {
		_, err = l.ec.PlaceOrder(&order)
	} else {
		cmd := &PlaceOrderCmd{Order: &order, Res: make(chan error, 1)}
		l.e.handle(cmd)
		err = <-cmd.Res
	}
	if err != nil {
		l.b.Fatal(err)
	}
}

func (l *latencyBook) cancel(order model.Order) {
	var ok bool
	if l.e.active {
		ok, _ = l.ec.CancelOrder(benchSymbol, order.ID, order.UserID)
	} else {
		cmd := &CancelOrderCmd{OrderID: order.ID, UserID: order.UserID, Res: make(chan bool, 1)}
		l.e.handle(cmd)
		ok = <-cmd.Res
	}
	if !ok {
		l.b.Fatal("order tidak bisa dibatalkan: ", order.ID)
	}
}

// Order masuk tanpa cocok: menunggu di level yang sudah ada.
func (l *latencyBook) rest() operation {
	like := l.resting[l.random.IntN(len(l.resting))]
	order := l.order(benchTaker, like.Side, like.PriceCents)
	return operation{place: &order, restore: func() { l.cancel(order) }}
}

// Satu pasangan cocok: order baru menghabiskan tepat satu order terdepan di
// harga terbaik, lalu maker pengganti antre di harga yang sama.
func (l *latencyBook) match() operation {
	side, against, price := model.SideBuy, model.SideSell, int64(benchMid+1)
	if l.next%2 == 1 {
		side, against, price = model.SideSell, model.SideBuy, benchMid-1
	}
	order := l.order(benchTaker, side, price)
	return operation{place: &order, restore: func() { l.place(l.order(benchMaker, against, price)) }}
}

// Pembatalan order acak di book, lalu diganti order baru di harga yang sama.
func (l *latencyBook) cancelRandom() operation {
	i := l.random.IntN(len(l.resting))
	victim := l.resting[i]
	return operation{cancel: victim, restore: func() {
		l.resting[i] = l.order(benchMaker, victim.Side, victim.PriceCents)
		l.place(l.resting[i])
	}}
}

// measure menjalankan satu operasi dan mengembalikan lama bagian yang diukur.
func (l *latencyBook) measure(op operation) time.Duration {
	start := hrtime.Now()
	if op.place != nil {
		l.place(*op.place)
	} else {
		l.cancel(op.cancel)
	}
	elapsed := hrtime.Now() - start
	op.restore()
	return elapsed
}

var benchKinds = []struct {
	name string
	next func(*latencyBook) operation
}{
	{"masuk", (*latencyBook).rest},
	{"cocok", (*latencyBook).match},
	{"batal", (*latencyBook).cancelRandom},
}

func (l *latencyBook) checkSize(want int) {
	bids, asks := l.e.OrderBook.Counts()
	if bids+asks != want || len(l.e.OrderBook.Orders()) != want {
		l.b.Fatalf("ukuran book %d, seharusnya %d", bids+asks, want)
	}
}

func microseconds(d time.Duration) float64 { return float64(d) / float64(time.Microsecond) }

// report menulis persentil dalam mikrodetik. ns/op disembunyikan karena memuat
// pemulihan yang tidak diukur.
func report(b *testing.B, prefix string, samples []time.Duration) {
	slices.Sort(samples)
	n := len(samples)
	b.ReportMetric(0, "ns/op")
	b.ReportMetric(microseconds(samples[n/2]), prefix+"p50-µs")
	b.ReportMetric(microseconds(samples[n*99/100]), prefix+"p99-µs")
	b.ReportMetric(microseconds(samples[n-1]), prefix+"max-µs")
}

func BenchmarkLatency(b *testing.B) {
	for _, point := range []string{"dalam-engine", "sampai-balasan"} {
		for _, size := range benchSizes {
			for _, kind := range benchKinds {
				b.Run(fmt.Sprintf("%s/book=%d/%s", point, size, kind.name), func(b *testing.B) {
					l := newLatencyBook(b, size)
					if point == "sampai-balasan" {
						l.e.Start()
						defer l.e.Stop()
					}
					samples := make([]time.Duration, b.N)
					runtime.GC()
					b.ResetTimer()
					for i := range samples {
						samples[i] = l.measure(kind.next(l))
					}
					b.StopTimer()
					if l.e.active {
						l.e.Stop()
					}
					l.checkSize(size)
					report(b, "", samples)
				})
			}
		}
	}
}

// middle adalah rata-rata sepersepuluh sampel di sekitar median. Jam di Windows
// bergerak per 0,1 µs, jadi median mentah hanya bisa berpindah sebesar itu.
func middle(sorted []time.Duration) float64 {
	n := len(sorted)
	var sum time.Duration
	part := sorted[n*45/100 : n*55/100+1]
	for _, d := range part {
		sum += d
	}
	return microseconds(sum) / float64(len(part))
}

// BenchmarkMetricOverhead membandingkan latensi di dalam engine dengan dan tanpa
// pencatatan metrik, berselang-seling di book yang sama supaya perubahan
// kecepatan mesin mengenai keduanya.
func BenchmarkMetricOverhead(b *testing.B) {
	for _, size := range benchSizes {
		for _, kind := range benchKinds {
			b.Run(fmt.Sprintf("book=%d/%s", size, kind.name), func(b *testing.B) {
				l := newLatencyBook(b, size)
				recorder := l.e.metrics
				var with, without []time.Duration
				run := func(metrics *engineMetrics, into *[]time.Duration) {
					l.e.metrics = metrics
					*into = append(*into, l.measure(kind.next(l)))
				}
				runtime.GC()
				b.ResetTimer()
				for range b.N {
					// Urutan diacak, supaya tidak ada yang selalu jalan pertama.
					if l.random.IntN(2) == 0 {
						run(recorder, &with)
						run(nil, &without)
					} else {
						run(nil, &without)
						run(recorder, &with)
					}
				}
				b.StopTimer()
				l.checkSize(size)
				slices.Sort(with)
				slices.Sort(without)
				b.ReportMetric(0, "ns/op")
				b.ReportMetric(microseconds(without[len(without)/2]), "p50-tanpa-µs")
				b.ReportMetric(microseconds(with[len(with)/2]), "p50-dengan-µs")
				if len(with) > 100 {
					b.ReportMetric((middle(with)/middle(without)-1)*100, "tambahan-%")
				}
			})
		}
	}
}
