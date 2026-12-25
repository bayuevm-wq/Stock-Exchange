package main

// Pembantu untuk tes yang menjalankan server sungguhan sebagai proses terpisah
// dengan PostgreSQL asli.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/testdb"
	"github.com/jackc/pgx/v5"
)

var (
	buildOnce sync.Once
	binary    string
	buildDir  string
	buildErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		os.RemoveAll(buildDir)
	}
	os.Exit(code)
}

func serverBinary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		if buildDir, buildErr = os.MkdirTemp("", "exchange-test"); buildErr != nil {
			return
		}
		binary = filepath.Join(buildDir, "exchange")
		if runtime.GOOS == "windows" {
			binary += ".exe"
		}
		args := append(append([]string{"build"}, buildFlags...), "-o", binary, ".")
		if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("go build: %v\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return binary
}

// output menampung log proses server.
type output struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.String()
}

// world adalah satu database sementara beserta pengaturan server di atasnya.
type world struct {
	t        *testing.T
	database string
	secret   string
	port     int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	database := testdb.New(t)
	return &world{t: t, database: database, secret: rand.Text() + rand.Text(), port: newPort(t)}
}

// newPort mencari port yang sedang bebas.
func newPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

type options struct {
	simulation    bool
	adminPassword string
	database      string // pengganti alamat database, misalnya lewat proxy
}

type server struct {
	w      *world
	cmd    *exec.Cmd
	log    *output
	exited chan struct{}
}

// spawn menjalankan server tanpa menunggu siap.
func (w *world) spawn(o options) *server {
	w.t.Helper()
	cmd := exec.Command(serverBinary(w.t))
	database := w.database
	if o.database != "" {
		database = o.database
	}
	// Hanya loopback: Windows Firewall tidak bertanya untuk tiap binary tes baru.
	cmd.Env = append(os.Environ(), "HOST=127.0.0.1", "PORT="+strconv.Itoa(w.port), "JWT_SECRET="+w.secret, "DATABASE_URL="+database,
		"ADMIN_PASSWORD="+o.adminPassword, "ALLOWED_ORIGINS=", "SIMULATION_ENABLED="+strconv.FormatBool(o.simulation))
	s := &server{w: w, cmd: cmd, log: &output{}, exited: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = s.log, s.log
	newGroup(cmd)
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	go func() {
		cmd.Wait()
		close(s.exited)
	}()
	w.t.Cleanup(s.kill)
	return s
}

// start menjalankan server dan menunggu sampai melayani.
func (w *world) start(o options) *server {
	w.t.Helper()
	s := w.spawn(o)
	deadline := time.Now().Add(30 * time.Second)
	for {
		response, err := http.Get(w.url("/api/market/ticker/AAPL"))
		// Pastikan yang menjawab proses ini, bukan sisa proses sebelumnya.
		if err == nil {
			response.Body.Close()
			if strings.Contains(s.log.String(), "Gateway running") {
				return s
			}
		}
		select {
		case <-s.exited:
			w.t.Fatalf("server berhenti:\n%s", s.log)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			w.t.Fatalf("server tidak siap:\n%s", s.log)
		}
	}
}

func (w *world) url(path string) string { return fmt.Sprintf("http://127.0.0.1:%d%s", w.port, path) }

// kill mematikan paksa, tanpa kesempatan menyimpan apa pun.
func (s *server) kill() {
	s.cmd.Process.Kill()
	<-s.exited
	s.checkRace()
}

func (s *server) checkRace() {
	if strings.Contains(s.log.String(), "DATA RACE") {
		s.w.t.Errorf("data race di server:\n%s", s.log)
	}
}

// shutdown mematikan secara normal dan menuntut keluar dengan bersih.
func (s *server) shutdown() {
	t := s.w.t
	t.Helper()
	if err := interrupt(s.cmd.Process); err != nil {
		t.Fatalf("sinyal berhenti: %v", err)
	}
	s.wait()
	if code := s.cmd.ProcessState.ExitCode(); code != 0 || !strings.Contains(s.log.String(), "Exchange system offline") {
		t.Fatalf("mati normal: kode %d\n%s", code, s.log)
	}
}

func (s *server) wait() {
	select {
	case <-s.exited:
	case <-time.After(30 * time.Second):
		s.w.t.Fatalf("server tidak berhenti:\n%s", s.log)
	}
}

// sql menjalankan satu perintah langsung di database tes.
func (w *world) sql(query string, args ...any) {
	w.t.Helper()
	conn := w.connect()
	defer conn.Close(context.Background())
	if _, err := conn.Exec(context.Background(), query, args...); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
}

// number membaca satu angka dari database tes.
func (w *world) number(query string, args ...any) (n int64) {
	w.t.Helper()
	conn := w.connect()
	defer conn.Close(context.Background())
	if err := conn.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		w.t.Fatalf("%s: %v", query, err)
	}
	return n
}

func (w *world) connect() *pgx.Conn {
	w.t.Helper()
	conn, err := pgx.Connect(context.Background(), w.database)
	if err != nil {
		w.t.Fatal("database tes tidak bisa dihubungi")
	}
	return conn
}

// user adalah satu klien HTTP. Tiap pengguna memakai alamat loopback sendiri,
// supaya jatah rate limit-nya sendiri.
type user struct {
	w     *world
	http  *http.Client
	name  string
	token string
	id    int64
}

const password = "rahasia-tes"

var userCount byte = 1

func (w *world) client(name string) *user {
	userCount++
	dialer := &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, userCount)}}
	return &user{w: w, name: name, http: &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: false},
	}}
}

// call mengembalikan status 0 bila server tidak terjangkau.
func (u *user) call(method, path, body string) (int, []byte) {
	req, err := http.NewRequest(method, u.w.url(path), strings.NewReader(body))
	if err != nil {
		u.w.t.Error(err)
		return 0, nil
	}
	if u.token != "" {
		req.Header.Set("Authorization", "Bearer "+u.token)
	}
	response, err := u.http.Do(req)
	if err != nil {
		return 0, nil
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response.StatusCode, data
}

// must memanggil API dan menuntut status tertentu.
func (u *user) must(want int, method, path, body string) []byte {
	u.w.t.Helper()
	code, data := u.call(method, path, body)
	if code != want {
		u.w.t.Fatalf("%s %s %s: %d %s, seharusnya %d", u.name, method, path, code, data, want)
	}
	return data
}

func (u *user) credentials(secret string) string {
	body, _ := json.Marshal(map[string]string{"username": u.name, "password": secret})
	return string(body)
}

func (u *user) login(secret string) int {
	code, data := u.call(http.MethodPost, "/api/login", u.credentials(secret))
	var res struct {
		Token string
		User  struct{ ID int64 }
	}
	if json.Unmarshal(data, &res) == nil && code == http.StatusOK {
		u.token, u.id = res.Token, res.User.ID
	}
	return code
}

func (w *world) signUp(name string) *user {
	w.t.Helper()
	u := w.client(name)
	u.must(http.StatusCreated, http.MethodPost, "/api/register", u.credentials(password))
	if code := u.login(password); code != http.StatusOK {
		w.t.Fatalf("login %s: %d", name, code)
	}
	return u
}

// order memasang order dan mengembalikan ID-nya.
func (u *user) order(side, orderType string, price, quantity, stop int64) string {
	u.w.t.Helper()
	data := u.must(http.StatusAccepted, http.MethodPost, "/api/orders", orderBody("AAPL", side, orderType, price, quantity, stop))
	var placed struct{ ID string }
	json.Unmarshal(data, &placed)
	return placed.ID
}

func orderBody(symbol, side, orderType string, price, quantity, stop int64) string {
	return fmt.Sprintf(`{"symbol":%q,"side":%q,"type":%q,"price_cents":%d,"quantity":%d,"stop_price_cents":%d}`,
		symbol, side, orderType, price, quantity, stop)
}
