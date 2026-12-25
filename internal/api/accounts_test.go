package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/antigravity/exchange/internal/model"
)

// lostAnswer meniru database yang menyimpan akun, tetapi jawaban pertamanya
// tidak sampai.
type lostAnswer struct{ users map[string]model.User }

func (d *lostAnswer) CreateUser(_ context.Context, username, hash string, balance int64) (int64, error) {
	key := strings.ToLower(username)
	if _, exists := d.users[key]; exists {
		return 0, model.ErrUsernameTaken
	}
	d.users[key] = model.User{ID: 1001, Username: username, PasswordHash: hash, BalanceCents: balance}
	return 0, errors.New("koneksi putus")
}

func (d *lostAnswer) FindUser(_ context.Context, username string) (model.User, error) {
	return d.users[strings.ToLower(username)], nil
}

func TestRegistrationWithLostAnswer(t *testing.T) {
	h := handlerWith(t, testConfig())
	h.Accounts = &lostAnswer{users: map[string]model.User{}}

	if rec := post(h.HandleRegister, "budi", "rahasia-tes"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("percobaan pertama: %d", rec.Code)
	}
	if rec := post(h.HandleRegister, "budi", "password-lain"); rec.Code != http.StatusBadRequest {
		t.Fatalf("percobaan kedua: %d %s", rec.Code, rec.Body)
	}
	// Akunnya dimuat, dengan password yang pertama.
	if rec := post(h.HandleLogin, "budi", "password-lain"); rec.Code != http.StatusUnauthorized {
		t.Errorf("password percobaan kedua: %d", rec.Code)
	}
	if rec := post(h.HandleLogin, "budi", "rahasia-tes"); rec.Code != http.StatusOK {
		t.Errorf("login: %d %s", rec.Code, rec.Body)
	}
}
