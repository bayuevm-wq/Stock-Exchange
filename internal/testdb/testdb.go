// Package testdb membuat database sementara untuk tes, di server PostgreSQL yang
// ditunjuk TEST_DATABASE_URL. Database yang dipakai tes selalu baru dan bernama
// exchange_test_..., jadi database aplikasi tidak pernah disentuh.
package testdb

import (
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const prefix = "exchange_test_"

// New mengembalikan alamat database baru yang dihapus sesudah tes. Tanpa
// TEST_DATABASE_URL tes dilewati, kecuali di CI: di sana harus gagal.
func New(t testing.TB) string {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL kosong di CI")
		}
		t.Skip("TEST_DATABASE_URL belum diisi; tes database dilewati")
	}
	database, drop, err := Create(admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := drop(); err != nil {
			t.Error(err)
		}
	})
	return database
}

// Create membuat satu database sementara. Pesan error tidak memuat alamat.
func Create(adminURL string) (databaseURL string, drop func() error, err error) {
	name := prefix + strings.ToLower(rand.Text())[:16]
	databaseURL, err = withDatabase(adminURL, name)
	if err != nil {
		return "", nil, err
	}
	if err := execute(adminURL, "CREATE DATABASE "+name); err != nil {
		return "", nil, err
	}
	return databaseURL, func() error { return Drop(adminURL, databaseURL) }, nil
}

// Drop menghapus database buatan Create, memutus koneksi yang masih ada.
func Drop(adminURL, databaseURL string) error {
	u, err := url.Parse(databaseURL)
	name := ""
	if err == nil {
		name = strings.TrimPrefix(u.Path, "/")
	}
	if !strings.HasPrefix(name, prefix) || strings.ContainsAny(name, `"'; `) {
		return errors.New("testdb hanya menghapus database buatannya sendiri")
	}
	return execute(adminURL, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
}

func withDatabase(adminURL, name string) (string, error) {
	u, err := url.Parse(adminURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errors.New("TEST_DATABASE_URL harus berbentuk postgres://...")
	}
	u.Path, u.RawPath = "/"+name, ""
	return u.String(), nil
}

func execute(adminURL, sql string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return errors.New("PostgreSQL di TEST_DATABASE_URL tidak bisa dihubungi")
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql)
	return err
}
