package main

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// metric membaca satu angka dari /metrics; 0 bila tidak ada.
func (u *user) metric(name string) float64 {
	u.w.t.Helper()
	response, err := u.http.Get(u.w.url("/metrics"))
	if err != nil {
		u.w.t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	for _, line := range strings.Split(string(data), "\n") {
		if value, found := strings.CutPrefix(line, name+" "); found {
			n, _ := strconv.ParseFloat(value, 64)
			return n
		}
	}
	return 0
}

// Server dengan 100.000 order lama, 100.000 transaksi, dan candle 30 hari:
// riwayat tidak dimuat ke memori, dan satu halaman tetap cepat. Angkanya dicatat
// di log tes (go test -v).
func TestStartupWithLongHistory(t *testing.T) {
	const old = 100_000
	w := newWorld(t)
	s := w.start(options{})
	budi, siti := w.signUp("budi"), w.signUp("siti")
	s.shutdown()

	report := func(label string) (started time.Duration, heap float64) {
		begin := time.Now()
		s = w.start(options{})
		started = time.Since(begin)
		heap = budi.metric("go_memstats_heap_alloc_bytes")
		t.Logf("%s: menyala %v, heap %.1f MB, memori proses (RSS) %.1f MB", label, started.Round(time.Millisecond),
			heap/1e6, budi.metric("process_resident_memory_bytes")/1e6)
		return started, heap
	}
	_, emptyHeap := report("tanpa riwayat")
	s.shutdown()

	w.seedHistory(budi, siti, old)
	for _, symbol := range []string{"AAPL", "MSFT", "GOOG", "AMZN", "TSLA"} {
		w.sql(`INSERT INTO last_prices VALUES ($1, 1000)`, symbol)
		w.sql(`INSERT INTO candles SELECT $1, date_trunc('minute', now()) - make_interval(mins => i),
			1000, 1100, 900, 1000, 10 FROM generate_series(1, 30 * 24 * 60 - 60) i`, symbol)
	}
	w.sql(`ANALYZE`)
	_, heap := report("100.000 order lama")
	// Riwayat yang ikut dimuat akan memakai puluhan MB; yang tersisa hanya candle.
	if heap-emptyHeap > 20e6 {
		t.Errorf("heap naik %.1f MB sesudah menyala dengan riwayat panjang", (heap-emptyHeap)/1e6)
	}

	page := func(label, path string, want int) {
		var times []time.Duration
		for range 20 {
			begin := time.Now()
			items, _ := budi.page(path)
			times = append(times, time.Since(begin))
			if len(items) != want {
				t.Fatalf("%s: %d baris, seharusnya %d", label, len(items), want)
			}
			time.Sleep(25 * time.Millisecond)
		}
		slices.Sort(times)
		t.Logf("%s: median %v, terlama %v", label, times[len(times)/2].Round(10*time.Microsecond), times[len(times)-1].Round(10*time.Microsecond))
		if times[len(times)/2] > 500*time.Millisecond {
			t.Errorf("%s terlalu lambat: %v", label, times[len(times)/2])
		}
	}
	// closed_seq order ke-i adalah 2i; seq transaksi ke-i adalah 2i-1.
	for label, path := range map[string]string{"order": "/api/orders/history", "transaksi": "/api/trades/history"} {
		page(label+", halaman pertama (50)", path, 50)
		page(label+", halaman pertama (100)", path+"?limit=100", 100)
		page(label+", di tengah", path+"?cursor=100000", 50)
		page(label+", terdalam", path+"?cursor=101", 50)
	}
	budi.must(http.StatusOK, http.MethodGet, "/healthz", "")
}
