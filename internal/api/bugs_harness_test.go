package api

import (
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/risk"
)

// newExchange merangkai engine, risiko, dan handler seperti di main.go.
// Dipisah dari tesnya: hanya berkas ini yang berbeda saat tes tabel bug
// dijalankan pada kode sebelum perbaikan.
func newExchange(t *testing.T) (*APIHandler, *risk.PortfolioManager) {
	t.Helper()
	pm := risk.NewPortfolioManager()
	coord, events := matching.NewEngineCoordinator([]string{"AAPL"}, pm)
	h := NewAPIHandler(coord, pm, testConfig())
	h.StartEventConsumer(events)
	coord.Start()
	t.Cleanup(coord.Stop)
	return h, pm
}
