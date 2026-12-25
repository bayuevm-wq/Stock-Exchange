package main

import (
	"context"
	"net/http"
	"testing"
)

// /healthz 200 hanya selagi database bisa ditulisi.
func TestHealthz(t *testing.T) {
	w := newWorld(t)
	p, database := startProxy(t, w.database)
	w.start(options{database: database})
	viewer := w.client("pemantau")
	status := func() int {
		code, _ := viewer.call(http.MethodGet, "/healthz", "")
		return code
	}
	expect := func(what string, code int) {
		t.Helper()
		eventually(t, what, func() bool { return status() == code })
	}
	if body := viewer.must(http.StatusOK, http.MethodGet, "/healthz", ""); string(body) != `{"status":"ok"}`+"\n" {
		t.Errorf("balasan: %s", body)
	}

	p.set(true)
	expect("503 selagi database putus", http.StatusServiceUnavailable)
	p.set(false)
	expect("200 sesudah tersambung lagi", http.StatusOK)

	// Bisa dibaca tetapi tidak bisa ditulisi.
	ctx := context.Background()
	conn := w.connect()
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE health IN EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	if code := status(); code != http.StatusServiceUnavailable {
		t.Errorf("tidak bisa ditulisi: %d", code)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	expect("200 sesudah bisa ditulisi lagi", http.StatusOK)
}
