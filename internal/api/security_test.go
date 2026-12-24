package api

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/antigravity/exchange/internal/config"
	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/risk"
	"golang.org/x/crypto/bcrypt"
)

func handlerWith(t *testing.T, cfg config.Config) *APIHandler {
	t.Helper()
	pm := risk.NewPortfolioManager()
	coord, _ := matching.NewEngineCoordinator(nil, pm)
	return NewAPIHandler(coord, pm, cfg)
}

func post(handler http.HandlerFunc, username, password string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"username": username, "password": password})
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body))))
	return rec
}

func TestUsernameRules(t *testing.T) {
	h := handlerWith(t, testConfig())
	for _, name := range []string{"", "ab", strings.Repeat("a", 31), "budi santoso", "budi@x", "büdi", "a/b", "budi\n",
		"admin", "Admin", "ADMIN", "sim_bot_0", "SIM_Bot_99", "sim_bot_"} {
		if rec := post(h.HandleRegister, name, "rahasia-tes"); rec.Code != http.StatusBadRequest {
			t.Errorf("%q: %d, seharusnya 400", name, rec.Code)
		}
	}
	for _, name := range []string{"abc", strings.Repeat("a", 30), "Budi.S_1-x", "administrator", "sim_bot"} {
		if rec := post(h.HandleRegister, name, "rahasia-tes"); rec.Code != http.StatusCreated {
			t.Errorf("%q: %d %s", name, rec.Code, rec.Body)
		}
	}
	for _, same := range []string{"budi.s_1-x", "BUDI.S_1-X"} {
		if rec := post(h.HandleRegister, same, "rahasia-tes"); rec.Code != http.StatusBadRequest {
			t.Errorf("%q terdaftar dua kali: %d", same, rec.Code)
		}
		if rec := post(h.HandleLogin, same, "rahasia-tes"); rec.Code != http.StatusOK {
			t.Errorf("login %q: %d %s", same, rec.Code, rec.Body)
		}
	}
}

func TestPasswordLength(t *testing.T) {
	h := handlerWith(t, testConfig())
	for i, c := range []struct {
		password string
		want     int
	}{
		{strings.Repeat("a", 7), http.StatusBadRequest},
		{strings.Repeat("é", 7), http.StatusBadRequest}, // 14 byte, 7 karakter
		{strings.Repeat("a", 8), http.StatusCreated},
		{strings.Repeat("a", 72), http.StatusCreated},
		{strings.Repeat("a", 73), http.StatusBadRequest},
		{strings.Repeat("é", 37), http.StatusBadRequest}, // 74 byte
	} {
		if rec := post(h.HandleRegister, fmt.Sprintf("user%d", i), c.password); rec.Code != c.want {
			t.Errorf("%d byte: %d, seharusnya %d", len(c.password), rec.Code, c.want)
		}
	}
	// bcrypt hanya melihat 72 byte pertama: kelebihannya tidak boleh diterima.
	if rec := post(h.HandleLogin, "user3", strings.Repeat("a", 73)); rec.Code != http.StatusUnauthorized {
		t.Errorf("login dengan 73 byte: %d, seharusnya 401", rec.Code)
	}
}

func TestAdminOnlyWithPassword(t *testing.T) {
	without := handlerWith(t, testConfig())
	// Password bawaan lama, ditulis terpisah supaya tidak muncul lagi di repo.
	old := "admin" + "123"
	if rec := post(without.HandleLogin, "admin", old); rec.Code != http.StatusUnauthorized {
		t.Errorf("tanpa ADMIN_PASSWORD: %d, seharusnya 401", rec.Code)
	}
	cfg := testConfig()
	cfg.AdminPassword = rand.Text()
	with := handlerWith(t, cfg)
	if rec := post(with.HandleLogin, "admin", old); rec.Code != http.StatusUnauthorized {
		t.Errorf("password bawaan lama: %d, seharusnya 401", rec.Code)
	}
	if rec := post(with.HandleLogin, "admin", cfg.AdminPassword); rec.Code != http.StatusOK {
		t.Errorf("password dari konfigurasi: %d %s", rec.Code, rec.Body)
	}
}

func TestConcurrentRegistrationOfOneName(t *testing.T) {
	h := handlerWith(t, testConfig())
	codes := make(chan int, 20)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := "kembar"
			if i%2 == 1 {
				name = "KEMBAR"
			}
			codes <- post(h.HandleRegister, name, "rahasia-tes").Code
		}()
	}
	wg.Wait()
	close(codes)
	count := map[int]int{}
	for code := range codes {
		count[code]++
	}
	if count[http.StatusCreated] != 1 || count[http.StatusBadRequest] != 19 {
		t.Errorf("status = %v, seharusnya satu 201 dan sembilan belas 400", count)
	}
}

func TestPasswordIsHashedOutsideLock(t *testing.T) {
	h := handlerWith(t, testConfig())
	hash := h.hashPassword
	called := false
	h.hashPassword = func(password []byte) ([]byte, error) {
		called = true
		if !h.mu.TryLock() {
			t.Error("bcrypt dihitung sambil memegang lock")
		} else {
			h.mu.Unlock()
		}
		return hash(password)
	}
	post(h.HandleRegister, "budi", "rahasia-tes")
	if !called {
		t.Fatal("hash tidak dipanggil")
	}
}

func TestUnknownUserLooksLikeWrongPassword(t *testing.T) {
	h := handlerWith(t, testConfig())
	post(h.HandleRegister, "budi", "rahasia-tes")

	compare := h.comparePassword
	var costs []int
	h.comparePassword = func(hash, password []byte) error {
		cost, err := bcrypt.Cost(hash)
		if err != nil {
			t.Fatal(err)
		}
		costs = append(costs, cost)
		return compare(hash, password)
	}

	median := func(username string) (time.Duration, string) {
		var times []time.Duration
		var reply string
		for range 7 {
			start := time.Now()
			rec := post(h.HandleLogin, username, "password-salah")
			times = append(times, time.Since(start))
			reply = fmt.Sprint(rec.Code, " ", rec.Body)
		}
		slices.Sort(times)
		return times[len(times)/2], reply
	}
	wrong, wrongReply := median("budi")
	unknown, unknownReply := median("tidakada")

	if wrongReply != unknownReply {
		t.Errorf("balasan beda: %q dan %q", wrongReply, unknownReply)
	}
	if len(costs) != 14 || slices.Min(costs) != slices.Max(costs) {
		t.Errorf("perbandingan bcrypt = %v, seharusnya 14 dengan cost sama", costs)
	}
	t.Logf("median: password salah %v, username tidak ada %v", wrong, unknown)
	if unknown < wrong/2 || unknown > wrong*2 {
		t.Errorf("lamanya beda jauh: %v dan %v", wrong, unknown)
	}
}

func TestTokenSignedWithOtherKeyIsRejected(t *testing.T) {
	h := handlerWith(t, testConfig())
	post(h.HandleRegister, "budi", "rahasia-tes")
	forged, err := GenerateToken([]byte(rand.Text()+rand.Text()), 1001, "budi", h.bootID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Authenticate(forged); err == nil {
		t.Error("token dengan kunci lain diterima")
	}
}

func TestLargeBodyGets413(t *testing.T) {
	h := handlerWith(t, testConfig())
	wrapped := BodyLimit(http.HandlerFunc(h.HandleRegister))
	padded := func(size int) string {
		body := `{"username":"budi","password":"rahasia-tes"}`
		return body + strings.Repeat(" ", size-len(body))
	}
	for _, c := range []struct {
		name    string
		size    int
		chunked bool
		want    int
	}{
		{"tepat 16 KB", 16 * 1024, false, http.StatusCreated},
		{"lewat 1 byte", 16*1024 + 1, false, http.StatusRequestEntityTooLarge},
		{"lewat, tanpa Content-Length", 64 * 1024, true, http.StatusRequestEntityTooLarge},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/register", io.NopCloser(strings.NewReader(padded(c.size))))
		req.ContentLength = int64(c.size)
		if c.chunked {
			req.ContentLength = -1
		}
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: %d %s, seharusnya %d", c.name, rec.Code, rec.Body, c.want)
		}
	}
}

func TestRateLimiterForgetsIdleClients(t *testing.T) {
	limiter := NewRateLimiter(100, 50)
	now := time.Now()
	limiter.now = func() time.Time { return now }

	for i := range 5000 {
		limiter.getBucket(fmt.Sprintf("10.%d.%d.%d", i/65536, i/256%256, i%256))
	}
	active := limiter.getBucket("192.0.2.1")
	if n := len(limiter.limiters); n != 5001 {
		t.Fatalf("%d catatan, seharusnya 5001", n)
	}
	for range 3 {
		now = now.Add(limiterIdle / 2)
		if limiter.getBucket("192.0.2.1") != active {
			t.Fatal("catatan klien yang aktif ikut dibuang")
		}
	}
	if n := len(limiter.limiters); n != 1 {
		t.Errorf("%d catatan tersisa, seharusnya 1", n)
	}
}

func TestCORS(t *testing.T) {
	served := 0
	handler := CORSMiddleware([]string{"https://web.contoh.com"},
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { served++ }))
	for _, c := range []struct {
		origin  string
		status  int
		allowed string
	}{
		{"", http.StatusOK, ""}, // bukan browser
		{"http://api.contoh.com", http.StatusOK, "http://api.contoh.com"}, // asal sama
		{"https://web.contoh.com", http.StatusOK, "https://web.contoh.com"},
		{"https://jahat.contoh.com", http.StatusForbidden, ""},
		{"http://web.contoh.com", http.StatusForbidden, ""}, // skema beda dari daftar
		{"null", http.StatusForbidden, ""},
	} {
		for _, method := range []string{http.MethodPost, http.MethodOptions} {
			req := httptest.NewRequest(method, "http://api.contoh.com/api/login", nil)
			if c.origin != "" {
				req.Header.Set("Origin", c.origin)
			}
			rec := httptest.NewRecorder()
			before := served
			handler.ServeHTTP(rec, req)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); rec.Code != c.status || got != c.allowed {
				t.Errorf("%s %q: %d %q, seharusnya %d %q", method, c.origin, rec.Code, got, c.status, c.allowed)
			}
			if c.status == http.StatusForbidden && served != before {
				t.Errorf("%s %q: handler tetap dijalankan", method, c.origin)
			}
		}
	}
}

func TestErrorsAreValidJSON(t *testing.T) {
	h, _ := newExchange(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetPathValue("symbol", `a"b\`)
	for name, handler := range map[string]http.HandlerFunc{"orderbook": h.HandleGetOrderBook, "ticker": h.HandleGetTicker} {
		rec := httptest.NewRecorder()
		handler(rec, req)
		var res struct{ Error string }
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Error == "" {
			t.Errorf("%s: bukan JSON sah: %s", name, rec.Body)
		}
	}
}
