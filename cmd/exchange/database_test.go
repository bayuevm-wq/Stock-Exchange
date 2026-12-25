package main

import (
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// proxy berada di antara server dan PostgreSQL, supaya koneksinya bisa diputus.
type proxy struct {
	listener net.Listener
	target   string
	mu       sync.Mutex
	down     bool
	conns    []net.Conn
}

// startProxy mengembalikan alamat database yang lewat proxy.
func startProxy(t *testing.T, database string) (*proxy, string) {
	t.Helper()
	u, err := url.Parse(database)
	if err != nil {
		t.Fatal("alamat database tes tidak bisa dibaca")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{listener: listener, target: u.Host}
	if u.Port() == "" {
		p.target = net.JoinHostPort(u.Hostname(), "5432")
	}
	t.Cleanup(func() {
		listener.Close()
		p.set(true)
	})
	go p.serve()
	u.Host = listener.Addr().String()
	return p, u.String()
}

func (p *proxy) serve() {
	for {
		client, err := p.listener.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		var backend net.Conn
		if !p.down {
			backend, err = net.Dial("tcp", p.target)
		}
		if p.down || err != nil {
			client.Close()
		} else {
			p.conns = append(p.conns, client, backend)
			go func() { io.Copy(backend, client); backend.Close() }()
			go func() { io.Copy(client, backend); client.Close() }()
		}
		p.mu.Unlock()
	}
}

// set memutus semua koneksi dan menolak yang baru selama down.
func (p *proxy) set(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
	if down {
		for _, conn := range p.conns {
			conn.Close()
		}
		p.conns = nil
	}
}

func eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !condition(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("tidak pernah terjadi: %s", what)
		}
	}
}

func TestDatabaseOutageWhileRunning(t *testing.T) {
	w := newWorld(t)
	p, database := startProxy(t, w.database)
	s := w.start(options{simulation: true, database: database})
	budi := w.signUp("budi")
	time.Sleep(500 * time.Millisecond)
	// STOP beli dengan pemicu $1.000: menunggu di luar order book, jadi bot tidak
	// bisa mengisinya. Tiap lembar mengunci $1.050.
	resting := budi.order("BUY", "STOP", 0, 2, 100_000)
	other := budi.order("BUY", "STOP", 0, 1, 100_000)

	p.set(true)
	place := func() int {
		code, _ := budi.call(http.MethodPost, "/api/orders", orderBody("AAPL", "BUY", "LIMIT", 1000, 1, 0))
		return code
	}
	// Tanpa order baru pun putusnya terdeteksi, lewat pemeriksaan berkala.
	time.Sleep(1500 * time.Millisecond)
	for range 30 {
		if code := place(); code != http.StatusServiceUnavailable {
			t.Fatalf("order selagi database putus: %d, seharusnya 503\n%s", code, s.log)
		}
		time.Sleep(20 * time.Millisecond)
	}
	budi.must(http.StatusServiceUnavailable, http.MethodPut, "/api/orders/AAPL/"+resting, `{"price_cents":1000,"quantity":2}`)
	budi.must(http.StatusServiceUnavailable, http.MethodPost, "/api/register", w.client("siti").credentials(password))
	// Pembatalan tetap jalan, dan data tetap bisa dibaca.
	budi.must(http.StatusOK, http.MethodDelete, "/api/orders/AAPL/"+resting, "")
	if got := budi.portfolio(); got.Reserved != 105_000 {
		t.Errorf("sesudah batal: %+v", got)
	}

	p.set(false)
	eventually(t, "order diterima lagi", func() bool { return place() == http.StatusAccepted })
	eventually(t, "pembatalan tersimpan", func() bool {
		return w.number(`SELECT count(*) FROM orders WHERE id = $1 AND status = 'CANCELLED'`, resting) == 1
	})
	if n := w.number(`SELECT count(*) FROM orders WHERE id = $1 AND status = 'PENDING'`, other); n != 1 {
		t.Error("order lain hilang")
	}
	s.shutdown()
}

func TestSecondServerIsRefused(t *testing.T) {
	w := newWorld(t)
	w.start(options{})
	second := *w
	second.port = newPort(t)
	s := second.spawn(options{})
	s.wait()
	if s.cmd.ProcessState.ExitCode() == 0 || !strings.Contains(s.log.String(), "dipakai server lain") {
		t.Fatalf("server kedua: kode %d\n%s", s.cmd.ProcessState.ExitCode(), s.log)
	}
	w.client("tamu").must(http.StatusOK, http.MethodGet, "/api/leaderboard", "")
}

// Berhenti dengan pesan jelas, tanpa menulis alamat atau password database.
func TestStartupWithoutDatabase(t *testing.T) {
	w := newWorld(t)
	const canary = "rahasia-canary-91823"
	for name, database := range map[string]string{
		"port tertutup": "postgres://pengguna:" + canary + "@127.0.0.1:1/exchange?sslmode=disable",
		"tidak sah":     "postgres://pengguna:" + canary + "@[::1/exchange",
	} {
		s := w.spawn(options{database: database})
		s.wait()
		log := s.log.String()
		if s.cmd.ProcessState.ExitCode() == 0 || !strings.Contains(log, "Server tidak dinyalakan") {
			t.Errorf("%s: kode %d\n%s", name, s.cmd.ProcessState.ExitCode(), log)
		}
		if strings.Contains(log, canary) || strings.Contains(log, "pengguna") {
			t.Errorf("%s: log memuat isi DATABASE_URL:\n%s", name, log)
		}
	}
}
