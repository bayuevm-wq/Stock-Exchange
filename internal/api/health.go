package api

import (
	"context"
	"io"
	"net/http"
	"time"
)

// healthTimeout harus di bawah batas waktu healthcheck di docker-compose.yml.
const healthTimeout = 2 * time.Second

// HandleHealth membalas 200 kalau server siap melayani, selain itu 503.
// Rinciannya sengaja tidak ditampilkan: endpoint ini tidak memakai login.
func (h *APIHandler) HandleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), healthTimeout)
	defer cancel()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if h.Health == nil || h.Health(ctx) != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, `{"status":"unavailable"}`+"\n")
		return
	}
	io.WriteString(w, `{"status":"ok"}`+"\n")
}
