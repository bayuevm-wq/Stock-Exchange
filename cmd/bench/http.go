package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/antigravity/exchange/internal/hrtime"
	"github.com/antigravity/exchange/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// Server membatasi tiap alamat IP sampai 50 permintaan per detik (lonjakan 100).
// Batas itu tidak diubah: benchmark menyebar permintaannya ke banyak alamat
// loopback, seperti banyak pengguna yang berbeda.
const sourceAddresses = 1000

// Saldo awal $10.000 habis oleh selisih harga beli dan jual dalam hitungan
// detik, jadi pengguna benchmark diberi $10 miliar di database sementaranya.
const balanceCents = 1_000_000_000_000

var symbols = []string{"AAPL", "MSFT", "GOOG", "AMZN", "TSLA"}

// scenario adalah satu pola order yang diulang tiap klien.
type scenario struct {
	name, title string
	round       func(*client, int)
}

var scenarios = []scenario{
	{"menunggu", "LIMIT yang menunggu di book, lalu dibatalkan", (*client).restAndCancel},
	{"terisi", "MARKET 1 lembar, beli dan jual bergantian; yang terisi disimpan sebagai transaksi", (*client).buyOrSell},
}

func benchHTTP(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("http", flag.ContinueOnError)
	duration := flags.Duration("duration", 30*time.Second, "lama pengukuran tiap baris")
	warmup := flags.Duration("warmup", 5*time.Second, "pemanasan yang tidak diukur")
	if err := flags.Parse(args); err != nil {
		return err
	}
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		return errors.New("isi TEST_DATABASE_URL dengan alamat PostgreSQL yang boleh membuat database")
	}
	version, err := postgresVersion(ctx, admin)
	if err != nil {
		return err
	}
	fmt.Printf("PostgreSQL %s, bot menyala, tanpa -race, %v per baris sesudah pemanasan %v\n", version, *duration, *warmup)

	dir, err := os.MkdirTemp("", "exchange-bench")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	binary := filepath.Join(dir, "exchange")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", binary, "./cmd/exchange").CombinedOutput(); err != nil {
		return fmt.Errorf("go build: %w\n%s", err, out)
	}

	for _, s := range scenarios {
		fmt.Printf("\n%s\n", s.title)
		fmt.Printf("%6s %9s %9s %9s %9s %9s %7s %13s %12s %11s\n",
			"klien", "p50 ms", "p99 ms", "maks ms", "order/s", "order", "gagal", "tidak terisi", "antrean maks", "usia maks s")
		for _, clients := range []int{1, 10, 50} {
			if err := run(ctx, binary, admin, s, clients, *warmup, *duration); err != nil {
				return err
			}
		}
	}
	return nil
}

func postgresVersion(ctx context.Context, admin string) (string, error) {
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return "", errors.New("PostgreSQL di TEST_DATABASE_URL tidak bisa dihubungi")
	}
	defer conn.Close(ctx)
	var version string
	err = conn.QueryRow(ctx, "SHOW server_version").Scan(&version)
	return version, err
}

// serverEnvironment membuang pengaturan milik pemanggil, supaya server
// benchmark tidak pernah memakai database atau akun yang sebenarnya.
func serverEnvironment(database, secret string, port int) []string {
	var env []string
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "DATABASE_URL", "ADMIN_PASSWORD", "ALLOWED_ORIGINS", "JWT_SECRET", "HOST", "PORT", "SIMULATION_ENABLED":
		default:
			env = append(env, entry)
		}
	}
	return append(env, "HOST=127.0.0.1", "PORT="+strconv.Itoa(port), "JWT_SECRET="+secret,
		"DATABASE_URL="+database, "SIMULATION_ENABLED=true")
}

// startServer menunggu sampai server melayani. stop mematikannya dan mencetak
// baris log yang menandakan masalah; aman dipanggil lebih dari sekali.
func startServer(ctx context.Context, binary string, env []string) (stop func(), err error) {
	server := exec.Command(binary)
	server.Env = env
	logs, err := server.StderrPipe()
	if err != nil {
		return func() {}, err
	}
	if err := server.Start(); err != nil {
		return func() {}, err
	}
	ready := make(chan struct{})
	var problems []string
	logged := make(chan struct{})
	go func() {
		defer close(logged)
		lines := bufio.NewScanner(logs)
		for lines.Scan() {
			switch line := lines.Text(); {
			case strings.Contains(line, "Gateway running"):
				close(ready)
			case strings.Contains(line, "[DATABASE]"), strings.Contains(line, "ditolak"), strings.Contains(line, "panic"):
				problems = append(problems, line)
			}
		}
	}()
	stop = sync.OnceFunc(func() {
		server.Process.Kill()
		<-logged
		server.Wait()
		for _, line := range problems[:min(len(problems), 5)] {
			fmt.Println("  log server:", line)
		}
	})
	select {
	case <-ready:
		return stop, nil
	case <-logged:
		err = errors.New("server berhenti saat menyala")
	case <-ctx.Done():
		err = ctx.Err()
	case <-time.After(30 * time.Second):
		err = errors.New("server tidak siap")
	}
	stop()
	return func() {}, err
}

// fund memberi saldo besar ke pengguna benchmark di database sementara.
func fund(ctx context.Context, database string) error {
	conn, err := pgx.Connect(ctx, database)
	if err != nil {
		return errors.New("database benchmark tidak bisa dihubungi")
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, "UPDATE users SET balance_cents = $1 WHERE username LIKE 'bench%'", int64(balanceCents))
	return err
}

// run mengukur satu baris tabel, dengan server dan database yang baru.
func run(ctx context.Context, binary, admin string, s scenario, clients int, warmup, duration time.Duration) (err error) {
	database, drop, err := testdb.Create(admin)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, drop()) }()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	// Daftar dulu, lalu beri saldo dan nyalakan ulang: saldo dibaca saat server
	// menyala.
	secret := rand.Text() + rand.Text()
	env := serverEnvironment(database, secret, port)
	stop, err := startServer(ctx, binary, env)
	if err != nil {
		return err
	}
	defer func() { stop() }()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	workers := make([]*client, clients)
	for i := range workers {
		if workers[i], err = newClient(ctx, base, i, sourceAddresses/clients); err != nil {
			return err
		}
	}
	stop()
	if err := fund(ctx, database); err != nil {
		return err
	}
	if stop, err = startServer(ctx, binary, env); err != nil {
		return err
	}
	for _, worker := range workers {
		for _, source := range worker.addresses {
			source.CloseIdleConnections()
		}
	}

	// Sampel antrean tulis sekali per detik, lewat alamat yang tidak dipakai klien.
	monitor := address(sourceAddresses)
	queue, age := 0.0, 0.0
	measured := make(chan struct{})
	sampled := make(chan struct{})
	go func() {
		defer close(sampled)
		for {
			select {
			case <-measured:
				return
			case <-time.After(time.Second):
				queue = max(queue, metric(monitor, base, "exchange_db_write_queue_length"))
				age = max(age, metric(monitor, base, "exchange_db_write_queue_oldest_age_seconds"))
			}
		}
	}()

	from := hrtime.Now() + warmup
	until := from + duration
	var wg sync.WaitGroup
	for _, worker := range workers {
		worker.from, worker.until = from, until
		wg.Go(func() {
			for i := 0; hrtime.Now() < until && ctx.Err() == nil; i++ {
				s.round(worker, i)
			}
		})
	}
	wg.Wait()
	close(measured)
	<-sampled
	if ctx.Err() != nil {
		return ctx.Err()
	}

	var all []time.Duration
	var failed, unfilled int
	reasons := map[string]int{}
	for _, worker := range workers {
		all = append(all, worker.samples...)
		failed, unfilled = failed+worker.failed, unfilled+worker.unfilled
		for reason, n := range worker.reasons {
			reasons[reason] += n
		}
	}
	if len(all) == 0 {
		return fmt.Errorf("tidak ada order yang berhasil: %v", reasons)
	}
	slices.Sort(all)
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	fmt.Printf("%6d %9.3f %9.3f %9.3f %9.0f %9d %7d %13d %12.0f %11.2f\n", clients,
		ms(all[len(all)/2]), ms(all[len(all)*99/100]), ms(all[len(all)-1]),
		float64(len(all))/duration.Seconds(), len(all), failed, unfilled, queue, age)
	for reason, n := range reasons {
		fmt.Printf("  gagal %d kali: %s\n", n, reason)
	}
	return nil
}

// address adalah klien HTTP dengan alamat loopback sumber ke-n.
func address(n int) *http.Client {
	dialer := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 1, byte(n/250), byte(n%250+1))}}
	return &http.Client{Timeout: 10 * time.Second,
		Transport: &http.Transport{DialContext: dialer.DialContext, MaxIdleConnsPerHost: 1}}
}

// metric membaca satu nilai tanpa label dari /metrics; 0 bila gagal.
func metric(http *http.Client, base, name string) float64 {
	response, err := http.Get(base + "/metrics")
	if err != nil {
		return 0
	}
	defer response.Body.Close()
	lines := bufio.NewScanner(response.Body)
	for lines.Scan() {
		if rest, ok := strings.CutPrefix(lines.Text(), name+" "); ok {
			value, _ := strconv.ParseFloat(rest, 64)
			return value
		}
	}
	return 0
}

// client adalah satu pengguna yang mengirim order berturut-turut.
type client struct {
	base      string
	token     string
	addresses []*http.Client
	sent      int
	held      map[string]int64 // saham yang dibeli dan belum dijual

	from, until      time.Duration // jendela pengukuran
	samples          []time.Duration
	failed, unfilled int
	reasons          map[string]int
}

func newClient(ctx context.Context, base string, n, addresses int) (*client, error) {
	c := &client{base: base, reasons: map[string]int{}, held: map[string]int64{}}
	for i := range addresses {
		c.addresses = append(c.addresses, address(n*addresses+i))
	}
	body := fmt.Sprintf(`{"username":"bench%d","password":"rahasia-bench"}`, n)
	if code, data, err := c.send(http.MethodPost, "/api/register", body); err != nil || code != http.StatusCreated {
		return nil, fmt.Errorf("daftar: %d %s %v", code, data, err)
	}
	code, data, err := c.send(http.MethodPost, "/api/login", body)
	var res struct{ Token string }
	if err != nil || code != http.StatusOK || json.Unmarshal(data, &res) != nil {
		return nil, fmt.Errorf("login: %d %v", code, err)
	}
	c.token = res.Token
	return c, ctx.Err()
}

// send mengirim satu permintaan dari alamat sumber berikutnya.
func (c *client) send(method, path, body string) (int, []byte, error) {
	req, err := http.NewRequest(method, c.base+path, bytes.NewReader([]byte(body)))
	if err != nil {
		return 0, nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	source := c.addresses[c.sent%len(c.addresses)]
	c.sent++
	response, err := source.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	return response.StatusCode, data, err
}

// call mengirim permintaan dan mencatat kegagalannya bila dikirim di dalam
// jendela pengukuran.
func (c *client) call(want int, method, path, body string) (data []byte, elapsed time.Duration, measured, ok bool) {
	start := hrtime.Now()
	code, data, err := c.send(method, path, body)
	elapsed = hrtime.Now() - start
	measured = start >= c.from && start < c.until
	if err == nil && code == want {
		return data, elapsed, measured, true
	}
	if measured {
		c.failed++
		// Tanpa rincian dalam kurung, yang berbeda tiap kali.
		message, _, _ := strings.Cut(string(bytes.TrimSpace(data)), " (")
		reason := fmt.Sprintf("%s %d %s", method, code, message)
		if err != nil {
			reason = method + " " + err.Error()
		}
		c.reasons[reason]++
	}
	return data, elapsed, measured, false
}

type placed struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	FilledQuantity int64  `json:"filled_quantity"`
}

// order mengirim satu order; hanya latensi order yang berhasil yang dicatat.
func (c *client) order(symbol, side, orderType string, price int64) (placed, bool) {
	body := fmt.Sprintf(`{"symbol":%q,"side":%q,"type":%q,"price_cents":%d,"quantity":1}`, symbol, side, orderType, price)
	data, elapsed, measured, ok := c.call(http.StatusAccepted, http.MethodPost, "/api/orders", body)
	var res placed
	if !ok || json.Unmarshal(data, &res) != nil {
		return res, false
	}
	if measured {
		c.samples = append(c.samples, elapsed)
		if orderType == "MARKET" && res.Status != "FILLED" {
			c.unfilled++
		}
	}
	return res, true
}

// restAndCancel menjaga book tidak tumbuh. Pembatalannya tidak masuk latensi.
func (c *client) restAndCancel(i int) {
	symbol := symbols[i%len(symbols)]
	if res, ok := c.order(symbol, "BUY", "LIMIT", 100); ok {
		c.call(http.StatusOK, http.MethodDelete, "/api/orders/"+symbol+"/"+res.ID, "")
	}
}

// buyOrSell menjual dulu yang sudah dibeli, supaya saldo tidak habis menjadi
// saham saat penjualan tidak terisi.
func (c *client) buyOrSell(i int) {
	symbol := symbols[i%len(symbols)]
	side, sign := "BUY", int64(1)
	if c.held[symbol] > 0 {
		side, sign = "SELL", -1
	}
	if res, ok := c.order(symbol, side, "MARKET", 0); ok {
		c.held[symbol] += sign * res.FilledQuantity
	}
}
