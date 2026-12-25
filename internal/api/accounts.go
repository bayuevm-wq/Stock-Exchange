package api

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/antigravity/exchange/internal/model"
)

const (
	startingBalanceCents = 1_000_000      // $10.000
	adminBalanceCents    = 10_000_000_000 // $100 juta
	adminID              = 1
	// accountTimeout membatasi lamanya pendaftaran menunggu database.
	accountTimeout = 3 * time.Second
)

// Accounts adalah bagian database yang dipakai handler. Dipenuhi *store.Store.
type Accounts interface {
	// CreateUser mengembalikan model.ErrUsernameTaken bila namanya sudah ada.
	CreateUser(ctx context.Context, username, passwordHash string, balanceCents int64) (int64, error)
	FindUser(ctx context.Context, username string) (model.User, error)
}

// Saved adalah keadaan tersimpan yang dipulihkan saat menyala.
type Saved struct {
	Users      []model.User
	OpenOrders []model.Order
	History    []model.Order // urut menjadi final
	Trades     []model.Trade // urut terjadi
}

// AdminUser adalah akun admin yang harus tersimpan. PasswordHash kosong berarti
// ADMIN_PASSWORD tidak diisi.
func (h *APIHandler) AdminUser() model.User {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return model.User{ID: adminID, Username: "admin", PasswordHash: string(h.userPasswords["admin"]),
		BalanceCents: adminBalanceCents, IsAdmin: true}
}

// Restore mengisi akun, order, dan riwayat dari database. Dipanggil sebelum
// server menerima permintaan.
func (h *APIHandler) Restore(saved Saved) {
	h.mu.Lock()
	defer h.mu.Unlock()

	for _, u := range saved.Users {
		user := u
		user.PasswordHash = ""
		if user.IsAdmin {
			// Tanpa ADMIN_PASSWORD admin tidak masuk daftar login, jadi tokennya
			// juga ditolak. Datanya tetap dimuat.
			if h.dbUsersByID[user.ID] != nil {
				h.dbUsersByID[user.ID] = &user
				h.dbUsers["admin"] = &user
			}
			h.portfolioManager.AddUser(&user)
			continue
		}
		h.addAccount(&user, []byte(u.PasswordHash))
	}
	// Riwayat dulu: revisi lama yang dibatalkan memakai ID yang sama dengan order
	// aktif penggantinya, dan tidak boleh menghapusnya.
	for _, o := range saved.History {
		order := o
		h.storeOrder(&order)
	}
	for _, o := range saved.OpenOrders {
		order := o
		h.storeOrder(&order)
	}
	for _, t := range saved.Trades {
		trade := t
		h.tradesHistory[trade.Symbol] = append(h.tradesHistory[trade.Symbol], &trade)
	}
}

// addAccount mendaftarkan akun di memori, sekali per ID. Sesudah ini saldo hanya
// boleh dibaca lewat manager. Pemanggil memegang h.mu.
func (h *APIHandler) addAccount(user *model.User, hash []byte) {
	if _, exists := h.dbUsersByID[user.ID]; exists {
		return
	}
	key := strings.ToLower(user.Username)
	h.dbUsers[key] = user
	h.dbUsersByID[user.ID] = user
	h.userPasswords[key] = hash
	h.portfolioManager.AddUser(user)
}

// createAccount membuat akun baru. Penulisan ke database dilakukan di luar h.mu,
// supaya pemrosesan event tidak ikut menunggu.
func (h *APIHandler) createAccount(ctx context.Context, username string, hash []byte) (int64, error) {
	key := strings.ToLower(username)
	user := &model.User{Username: username, BalanceCents: startingBalanceCents}

	if h.Accounts == nil {
		h.mu.Lock()
		defer h.mu.Unlock()
		// Diperiksa di bawah lock yang sama dengan penyimpanan.
		if _, exists := h.dbUsers[key]; exists {
			return 0, model.ErrUsernameTaken
		}
		user.ID = atomic.AddInt64(&h.userIDs, 1)
		h.addAccount(user, hash)
		return user.ID, nil
	}

	ctx, cancel := context.WithTimeout(ctx, accountTimeout)
	defer cancel()
	id, err := h.Accounts.CreateUser(ctx, username, string(hash), startingBalanceCents)
	if err == model.ErrUsernameTaken {
		h.adopt(ctx, username)
	}
	if err != nil {
		return 0, err
	}
	user.ID = id
	h.mu.Lock()
	defer h.mu.Unlock()
	h.addAccount(user, hash)
	return id, nil
}

// adopt memuat akun yang ada di database tetapi belum di memori: pendaftaran yang
// tersimpan, tetapi koneksinya putus sebelum server menerima jawaban.
func (h *APIHandler) adopt(ctx context.Context, username string) {
	h.mu.RLock()
	_, known := h.dbUsers[strings.ToLower(username)]
	h.mu.RUnlock()
	if known {
		return
	}
	user, err := h.Accounts.FindUser(ctx, username)
	if err != nil {
		return
	}
	hash := []byte(user.PasswordHash)
	user.PasswordHash = ""
	h.mu.Lock()
	defer h.mu.Unlock()
	h.addAccount(&user, hash)
}

// ready menulis 503 bila perubahan belum bisa disimpan.
func (h *APIHandler) ready(w http.ResponseWriter) bool {
	if h.Ready == nil || h.Ready() {
		return true
	}
	writeError(w, http.StatusServiceUnavailable, "database unavailable, try again shortly")
	return false
}
