package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Balasannya tidak boleh memuat penyebabnya.
func TestHealthHidesDetails(t *testing.T) {
	h, _ := newExchange(t)
	for name, check := range map[string]struct {
		health func(context.Context) error
		code   int
		body   string
	}{
		"belum dipasang": {nil, http.StatusServiceUnavailable, `{"status":"unavailable"}`},
		"gagal": {func(context.Context) error { return errors.New("password salah di 10.0.0.5") },
			http.StatusServiceUnavailable, `{"status":"unavailable"}`},
		"sehat": {func(context.Context) error { return nil }, http.StatusOK, `{"status":"ok"}`},
	} {
		h.Health = check.health
		rec := httptest.NewRecorder()
		h.HandleHealth(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != check.code || rec.Body.String() != check.body+"\n" {
			t.Errorf("%s: %d %q", name, rec.Code, rec.Body)
		}
	}
}
