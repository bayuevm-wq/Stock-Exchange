package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/risk"
)

// boot meniru satu kali server menyala.
func boot() *APIHandler {
	pm := risk.NewPortfolioManager()
	coord, _ := matching.NewEngineCoordinator(nil, pm)
	return NewAPIHandler(coord, pm, testConfig())
}

// signUp mendaftar dan login, lalu mengembalikan token.
func signUp(t *testing.T, h *APIHandler, username string) string {
	t.Helper()
	body := `{"username":"` + username + `","password":"rahasia-tes"}`
	h.HandleRegister(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/register", strings.NewReader(body)))
	rec := httptest.NewRecorder()
	h.HandleLogin(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(body)))
	var res struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Token == "" {
		t.Fatalf("login gagal: %s", rec.Body)
	}
	return res.Token
}

func status(h *APIHandler, token string) int {
	req := httptest.NewRequest(http.MethodGet, "/api/portfolio", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.AuthMiddleware(http.HandlerFunc(h.HandleGetPortfolio)).ServeHTTP(rec, req)
	return rec.Code
}

func TestTokenMustMatchExistingAccount(t *testing.T) {
	before := boot()
	budi := signUp(t, before, "budi")
	if code := status(before, budi); code != http.StatusOK {
		t.Fatalf("token yang sah ditolak: %d", code)
	}

	// Setelah restart ID mulai dari 1001 lagi.
	after := boot()
	if code := status(after, budi); code != http.StatusUnauthorized {
		t.Errorf("akun belum ada: %d, seharusnya 401", code)
	}
	signUp(t, after, "siti")
	if code := status(after, budi); code != http.StatusUnauthorized {
		t.Errorf("ID dipakai orang lain: %d, seharusnya 401", code)
	}

	// ID dan username sama persis, tetapi akunnya akun baru.
	again := boot()
	signUp(t, again, "budi")
	if code := status(again, budi); code != http.StatusUnauthorized {
		t.Errorf("token dari proses sebelumnya: %d, seharusnya 401", code)
	}
}
