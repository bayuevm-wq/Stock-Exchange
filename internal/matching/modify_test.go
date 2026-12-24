package matching

import (
	"testing"

	"github.com/antigravity/exchange/internal/model"
	"github.com/antigravity/exchange/internal/risk"
)

// Ubah order yang gagal tidak boleh menghilangkan order lama dari bursa.
func TestFailedModifyKeepsOrder(t *testing.T) {
	pm := risk.NewPortfolioManager()
	pm.AddUser(&model.User{ID: 1, BalanceCents: 1000})
	ec, _ := NewEngineCoordinator([]string{"AAPL"}, pm)
	ec.Start()
	defer ec.Stop()

	place(t, ec, "B1", 1, model.SideBuy, model.OrderTypeLimit, 100, 2)
	if err := ec.ModifyOrder("AAPL", "B1", 1, 100, -1); err == nil {
		t.Error("jumlah -1 diterima")
	}
	counts, err := ec.OrdersByUser("AAPL")
	if err != nil || counts[1] != 1 {
		t.Errorf("order asli hilang dari book: %v %v", counts, err)
	}
}
