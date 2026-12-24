package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

// env mengisi DATABASE_URL tiruan bila tes tidak mengisinya sendiri.
func env(values map[string]string) func(string) string {
	if _, set := values["DATABASE_URL"]; !set {
		values["DATABASE_URL"] = "postgres://localhost/tiruan"
	}
	return func(name string) string { return values[name] }
}

func TestDatabaseURLRequired(t *testing.T) {
	_, err := Load(env(map[string]string{"JWT_SECRET": randomSecret(), "DATABASE_URL": ""}))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL belum diisi") {
		t.Fatalf("tanpa DATABASE_URL: %v", err)
	}
}

func randomSecret() string { return rand.Text() + rand.Text() }

func TestRejectsBadSecret(t *testing.T) {
	for name, secret := range map[string]string{
		"kosong":         "",
		"31 karakter":    randomSecret()[:31],
		"31 rune 2 byte": strings.Repeat("é", 31),
	} {
		_, err := Load(env(map[string]string{"JWT_SECRET": secret}))
		if err == nil {
			t.Errorf("%s: diterima", name)
			continue
		}
		if !strings.Contains(err.Error(), "RandomNumberGenerator") {
			t.Errorf("%s: pesan tidak menjelaskan cara membuatnya: %v", name, err)
		}
		if secret != "" && strings.Contains(err.Error(), secret) {
			t.Errorf("%s: pesan memuat nilai rahasia", name)
		}
	}
	if _, err := Load(env(map[string]string{"JWT_SECRET": randomSecret()[:32]})); err != nil {
		t.Errorf("32 karakter ditolak: %v", err)
	}
}

// Kunci lama ditolak lewat hash-nya, walaupun cukup panjang. Diuji dengan kunci
// pengganti, supaya kunci lama tidak perlu ditulis ulang di repo.
func TestRejectsPublishedKey(t *testing.T) {
	old := randomSecret()
	sum := sha256.Sum256([]byte(old))
	real := publishedKeyHash
	publishedKeyHash = hex.EncodeToString(sum[:])
	defer func() { publishedKeyHash = real }()

	_, err := Load(env(map[string]string{"JWT_SECRET": old}))
	if err == nil || !strings.Contains(err.Error(), "kunci lama") {
		t.Fatalf("kunci yang sudah publik: %v", err)
	}
}

func TestAdminPassword(t *testing.T) {
	for password, ok := range map[string]bool{
		"":                      true,
		strings.Repeat("a", 11): false,
		strings.Repeat("a", 12): true,
		strings.Repeat("a", 72): true,
		strings.Repeat("a", 73): false,
	} {
		cfg, err := Load(env(map[string]string{"JWT_SECRET": randomSecret(), "ADMIN_PASSWORD": password}))
		if (err == nil) != ok {
			t.Errorf("password %d byte: err = %v", len(password), err)
		}
		if ok && cfg.AdminPassword != password {
			t.Errorf("password %d byte tidak dipakai", len(password))
		}
		if err != nil && strings.Contains(err.Error(), password) {
			t.Error("pesan memuat password")
		}
	}
}

func TestAllowedOrigins(t *testing.T) {
	cfg, err := Load(env(map[string]string{"JWT_SECRET": randomSecret(),
		"ALLOWED_ORIGINS": " https://A.contoh.com/ ,http://localhost:3000,"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"https://a.contoh.com", "http://localhost:3000"}; !slices.Equal(cfg.AllowedOrigins, want) {
		t.Errorf("asal = %v, seharusnya %v", cfg.AllowedOrigins, want)
	}
	for _, bad := range []string{"*", "contoh.com", "https://*.contoh.com", "https://contoh.com/app", "null"} {
		if _, err := Load(env(map[string]string{"JWT_SECRET": randomSecret(), "ALLOWED_ORIGINS": bad})); err == nil {
			t.Errorf("%q diterima", bad)
		}
	}
}
