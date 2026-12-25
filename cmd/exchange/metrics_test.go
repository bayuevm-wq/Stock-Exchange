package main

import (
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/websocket"
)

// metricValue membaca satu deret dari teks /metrics.
func metricValue(body, series string) (float64, bool) {
	for _, line := range strings.Split(body, "\n") {
		if rest, ok := strings.CutPrefix(line, series+" "); ok {
			value, err := strconv.ParseFloat(strings.TrimSpace(rest), 64)
			return value, err == nil
		}
	}
	return 0, false
}

// Gauge koneksi naik saat tersambung dan turun saat putus, juga tanpa pesan tutup.
func TestWebSocketConnectionGauge(t *testing.T) {
	srv := start(t, nil)
	gauge := func() float64 {
		response, err := http.Get(srv.URL + "/metrics")
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		value, ok := metricValue(string(body), "exchange_websocket_connections")
		if !ok {
			t.Fatal("gauge koneksi tidak ada")
		}
		return value
	}
	before := gauge()
	expect := func(what string, want float64) {
		t.Helper()
		eventually(t, what, func() bool { return gauge() == before+want })
	}
	open := func() *net.TCPConn {
		conn := connect(t, srv, "/ws")
		// Balasan berarti hub sudah mendaftarkannya.
		ask(t, conn, websocket.WSMessage{Action: "subscribe", Topic: "market.trades"})
		return conn.UnderlyingConn().(*net.TCPConn)
	}

	polite, abrupt, reset := open(), open(), open()
	expect("tiga koneksi terhitung", 3)

	polite.Write([]byte{0x88, 0x80, 0, 0, 0, 0}) // frame tutup
	polite.Close()
	expect("tutup normal", 2)

	abrupt.Close() // TCP ditutup tanpa frame tutup
	expect("putus tanpa pesan tutup", 1)

	reset.SetLinger(0) // RST
	reset.Close()
	expect("koneksi di-reset", 0)

	time.Sleep(100 * time.Millisecond)
	if got := gauge(); got != before {
		t.Errorf("gauge sesudah semua putus: %v, semula %v", got, before)
	}
}

// Server asli: gauge order aktif sama sesudah menyala ulang, dan antrean tulis
// terlihat panjang serta usianya selagi database putus.
func TestMetricsFromRunningServer(t *testing.T) {
	w := newWorld(t)
	p, database := startProxy(t, w.database)
	s := w.start(options{database: database})
	budi := w.signUp("budi")
	budi.order("BUY", "LIMIT", 10_000, 1, 0)
	second := budi.order("BUY", "LIMIT", 10_001, 1, 0)
	budi.order("BUY", "STOP", 0, 1, 20_000) // belum terpicu, tidak ada di book

	read := func(series string) float64 {
		t.Helper()
		body := budi.must(http.StatusOK, http.MethodGet, "/metrics", "")
		value, ok := metricValue(string(body), series)
		if !ok {
			t.Fatalf("metrik %s tidak ada", series)
		}
		return value
	}
	const bids = `exchange_active_orders{side="BUY",symbol="AAPL"}`
	if got := read(bids); got != 2 {
		t.Errorf("order beli aktif %v, seharusnya 2", got)
	}

	s.shutdown()
	s = w.start(options{database: database})
	if got := read(bids); got != 2 {
		t.Errorf("sesudah menyala ulang %v, seharusnya 2", got)
	}

	const length, age = "exchange_db_write_queue_length", "exchange_db_write_queue_oldest_age_seconds"
	eventually(t, "antrean kosong", func() bool { return read(length) == 0 && read(age) == 0 })

	p.set(true)
	// Pembatalan tetap jalan, jadi perubahannya menunggu di antrean.
	budi.must(http.StatusOK, http.MethodDelete, "/api/orders/AAPL/"+second, "")
	eventually(t, "antrean terisi dan menua", func() bool { return read(length) >= 1 && read(age) > 0.5 })
	if got := read(bids); got != 1 {
		t.Errorf("sesudah dibatalkan %v, seharusnya 1", got)
	}

	p.set(false)
	eventually(t, "antrean habis lagi", func() bool { return read(length) == 0 && read(age) == 0 })
	s.shutdown()
}
