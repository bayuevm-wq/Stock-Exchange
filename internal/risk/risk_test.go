package risk

import (
	"errors"
	"math"
	"testing"

	"github.com/antigravity/exchange/internal/model"
)

// trade menjalankan satu transaksi. Pihak dengan ID 0 ada di luar bursa.
func trade(pm *PortfolioManager, buyer, seller, priceCents, qty int64) {
	pm.ProcessTradeUpdates(&model.Trade{BuyerID: buyer, SellerID: seller, Symbol: "AAPL",
		PriceCents: priceCents, Quantity: qty})
}

// Beli 3 lembar berbiaya 1.000 sen lalu jual satu per satu: biaya yang keluar
// dibulatkan ke bawah, dan penjualan terakhir membawa sisanya.
func TestCostBasisLeavesInFull(t *testing.T) {
	pm := NewPortfolioManager()
	pm.AddUser(&model.User{ID: 1, BalanceCents: 1000})
	trade(pm, 1, 0, 333, 2)
	trade(pm, 1, 0, 334, 1)

	position := func() model.Position {
		_, positions, _, err := pm.GetPortfolio(1)
		if err != nil || len(positions) != 1 {
			t.Fatalf("portofolio: %v %v", positions, err)
		}
		return *positions[0]
	}
	if got := position().CostBasisCents; got != 1000 {
		t.Fatalf("total biaya = %d, seharusnya 1000", got)
	}

	var total int64
	for i, want := range []int64{333, 333, 334} {
		before := position()
		trade(pm, 0, 1, 500, 1)
		after := position()
		released := before.CostBasisCents - after.CostBasisCents
		total += released
		if released != want {
			t.Errorf("penjualan %d: biaya keluar %d, seharusnya %d", i+1, released, want)
		}
		if gain := after.RealizedPnLCents - before.RealizedPnLCents; gain != 500-released {
			t.Errorf("penjualan %d: laba %d, seharusnya %d", i+1, gain, 500-released)
		}
	}
	if total != 1000 || position().CostBasisCents != 0 || position().Quantity != 0 {
		t.Errorf("total keluar %d, sisa %+v", total, position())
	}
}

func TestReleasedCostDoesNotOverflow(t *testing.T) {
	// 9e18 * 3 melampaui int64.
	if got := releasedCost(9_000_000_000_000_000_000, 3, 4); got != 6_750_000_000_000_000_000 {
		t.Errorf("releasedCost = %d", got)
	}
	if int64(MaxOrderQuantity) > math.MaxInt64/int64(MaxPriceCents) {
		t.Error("harga kali jumlah bisa melampaui int64")
	}
}

func TestValidateAmounts(t *testing.T) {
	const limit, market, stop = model.OrderTypeLimit, model.OrderTypeMarket, model.OrderTypeStop
	for _, c := range []struct {
		typ            model.OrderType
		qty, price, at int64
		want           error
	}{
		{limit, 1, 1, 0, nil},
		{limit, 1_000_000, 100_000_000, 0, nil},
		{limit, 0, 100, 0, ErrInvalidQuantity},
		{limit, -1, 100, 0, ErrInvalidQuantity},
		{limit, 1_000_001, 100, 0, ErrOrderExceedsLimit},
		{limit, 1, 0, 0, ErrInvalidOrderPrice},
		{limit, 1, -1, 0, ErrInvalidOrderPrice},
		{limit, 1, 100_000_001, 0, ErrInvalidOrderPrice},
		{market, 1, 0, 0, nil},
		{market, 1, -1, 0, ErrInvalidOrderPrice},
		{market, 1, math.MaxInt64, 0, ErrInvalidOrderPrice},
		{stop, 1, 0, 100, nil},
		{stop, 1, 0, 0, ErrInvalidOrderPrice},
		{stop, 1, 0, 100_000_001, ErrInvalidOrderPrice},
	} {
		if got := ValidateAmounts(c.typ, c.qty, c.price, c.at); !errors.Is(got, c.want) {
			t.Errorf("%s qty=%d price=%d stop=%d: %v, seharusnya %v", c.typ, c.qty, c.price, c.at, got, c.want)
		}
	}
}
