// Package config membaca pengaturan server dari environment variable. Server
// menolak menyala kalau ada yang tidak aman.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	MinSecretLength        = 32 // karakter JWT_SECRET
	MinAdminPasswordLength = 12 // karakter ADMIN_PASSWORD
	// MaxPasswordBytes adalah batas bcrypt: selebihnya diabaikan atau ditolak.
	MaxPasswordBytes = 72
)

// publishedKeyHash adalah SHA-256 kunci JWT yang dulu tertulis di kode. Kunci
// itu sudah publik. Yang disimpan hash-nya, supaya kuncinya tidak muncul lagi.
var publishedKeyHash = "c59ec300163fce5de5e2f426919797347de6f35d71f600bf5e1963f4dd885c6d"

const howToMakeSecret = `Buat nilai acak, misalnya:
  PowerShell: $b = New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); $env:JWT_SECRET = [Convert]::ToBase64String($b)
  Linux/macOS: export JWT_SECRET="$(openssl rand -base64 32)"
Untuk Docker Compose, tulis JWT_SECRET=<nilai> di berkas .env (contoh: .env.example).`

type Config struct {
	JWTSecret     []byte
	AdminPassword string // kosong berarti admin tidak bisa login
	// DatabaseURL memuat alamat PostgreSQL; jangan pernah ditampilkan.
	DatabaseURL string
	// AllowedOrigins adalah asal lain yang boleh memakai API dan WebSocket,
	// selain asal yang sama dengan server.
	AllowedOrigins []string
}

// Load membaca pengaturan lewat getenv. Pesan error tidak memuat nilai rahasia.
func Load(getenv func(string) string) (Config, error) {
	var cfg Config

	secret := getenv("JWT_SECRET")
	sum := sha256.Sum256([]byte(secret))
	var problem string
	switch {
	case secret == "":
		problem = "belum diisi"
	case hex.EncodeToString(sum[:]) == publishedKeyHash:
		problem = "sama dengan kunci lama yang sudah publik"
	case utf8.RuneCountInString(secret) < MinSecretLength:
		problem = fmt.Sprintf("kurang dari %d karakter", MinSecretLength)
	}
	if problem != "" {
		return cfg, fmt.Errorf("JWT_SECRET %s.\n%s", problem, howToMakeSecret)
	}
	cfg.JWTSecret = []byte(secret)

	if password := getenv("ADMIN_PASSWORD"); password != "" {
		if utf8.RuneCountInString(password) < MinAdminPasswordLength || len(password) > MaxPasswordBytes {
			return cfg, fmt.Errorf("ADMIN_PASSWORD harus minimal %d karakter dan paling banyak %d byte; kosongkan kalau tidak perlu akun admin",
				MinAdminPasswordLength, MaxPasswordBytes)
		}
		cfg.AdminPassword = password
	}

	for _, raw := range strings.Split(getenv("ALLOWED_ORIGINS"), ",") {
		origin := strings.TrimSuffix(strings.TrimSpace(raw), "/")
		if origin == "" {
			continue
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.Path != "" || u.RawQuery != "" || u.User != nil || strings.Contains(u.Host, "*") {
			return cfg, errors.New("ALLOWED_ORIGINS berisi asal yang tidak sah: " + origin +
				" (tulis seperti https://contoh.com, pisahkan dengan koma; * tidak diterima)")
		}
		cfg.AllowedOrigins = append(cfg.AllowedOrigins, strings.ToLower(origin))
	}
	// Diperiksa terakhir, supaya pesan untuk pengaturan lain tidak tertutup.
	cfg.DatabaseURL = getenv("DATABASE_URL")
	if cfg.DatabaseURL == "" {
		return cfg, errors.New("DATABASE_URL belum diisi. Contoh: postgres://postgres@localhost:5432/exchange?sslmode=disable " +
			"(password lewat PGPASSWORD atau di dalam alamat). Lihat README")
	}
	return cfg, nil
}
