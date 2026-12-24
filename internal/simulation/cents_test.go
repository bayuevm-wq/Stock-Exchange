package simulation

import (
	"testing"

	"github.com/antigravity/exchange/internal/model"
)

func TestQuoteKeepsBidBelowAsk(t *testing.T) {
	for _, reference := range []int64{1, 2, 5, 199, 41500} {
		for offset := range int64(20) {
			bid, ask := quote(reference, offset)
			if bid < 1 || bid >= ask || ask <= reference || (reference > 1 && bid >= reference) {
				t.Errorf("acuan %d offset %d: bid %d ask %d", reference, offset, bid, ask)
			}
		}
	}
}

// 0,5% dari harga di bawah $2 kurang dari 1 sen. Harga acuan tetap harus bergerak.
func TestCheapStockStillMoves(t *testing.T) {
	for _, c := range []struct{ reference, trade, want int64 }{
		{50, 500, 51},
		{50, 10, 49},
		{2, 1, 1},
	} {
		sim, coord, _ := newTestSimulator(t, []string{"MSFT"})
		sim.reference["MSFT"] = c.reference
		userOrder(coord, "U1", model.SideSell, c.trade)
		userOrder(coord, "U2", model.SideBuy, c.trade)
		if got := sim.advanceReference("MSFT"); got != c.want {
			t.Errorf("acuan %d, transaksi %d: jadi %d, seharusnya %d", c.reference, c.trade, got, c.want)
		}
	}
}

// Saham seharga beberapa sen: bot tidak memasang harga di bawah 1 sen.
func TestBotsAtOneCent(t *testing.T) {
	sim, coord, events := newTestSimulator(t, []string{"MSFT"})
	sim.reference["MSFT"] = 1
	for range 50 {
		sim.marketMakerStep("MSFT")
		sim.noiseStep("MSFT")
		for _, ev := range drain(events) {
			if order, ok := ev.Data.(*model.Order); ok && order.Type == model.OrderTypeLimit && order.PriceCents < 1 {
				t.Fatalf("bot memasang harga %d sen", order.PriceCents)
			}
		}
		snap, err := coord.GetSnapshot("MSFT", 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Bids) > 0 && len(snap.Asks) > 0 && snap.Bids[0].PriceCents >= snap.Asks[0].PriceCents {
			t.Fatalf("bid %d tidak di bawah ask %d", snap.Bids[0].PriceCents, snap.Asks[0].PriceCents)
		}
	}
}
