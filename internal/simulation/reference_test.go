package simulation

import (
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
)

const userID = 999

func userOrder(coord *matching.EngineCoordinator, id string, side model.Side, price float64) {
	coord.PlaceOrder(&model.Order{ID: id, UserID: userID, Symbol: "MSFT", Side: side,
		Type: model.OrderTypeLimit, Price: price, Quantity: 1})
}

// botsStayNear menjalankan bot di book tanpa order awal dan menuntut semua
// harga transaksi serta ask terbaik tetap di sekitar harga awal MSFT.
func botsStayNear(t *testing.T, sim *Simulator, coord *matching.EngineCoordinator, events chan *matching.EngineEvent) {
	t.Helper()
	const low, high = 415 * 0.97, 415 * 1.03
	var prev float64
	for step := range 100 {
		sim.marketMakerStep("MSFT")
		snap, err := coord.GetSnapshot("MSFT", 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Asks) > 0 && snap.Asks[0].Price < low {
			t.Fatalf("langkah %d: bot menjual di %.2f", step, snap.Asks[0].Price)
		}
		if len(snap.Bids) > 0 && snap.Bids[0].Price > high {
			t.Fatalf("langkah %d: bot membeli di %.2f", step, snap.Bids[0].Price)
		}
		sim.noiseStep("MSFT")
		sim.trendStep("MSFT", &prev)
		for _, ev := range drain(events) {
			if trade, ok := ev.Data.(*model.Trade); ok && (trade.Price < low || trade.Price > high) {
				t.Fatalf("langkah %d: transaksi di %.2f", step, trade.Price)
			}
		}
	}
}

func TestUserBidDoesNotMoveBotPrices(t *testing.T) {
	sim, coord, events := newTestSimulator(t, []string{"MSFT"})
	userOrder(coord, "U1", model.SideBuy, 1)
	botsStayNear(t, sim, coord, events)
}

func TestUserAskDoesNotMoveBotPrices(t *testing.T) {
	sim, coord, events := newTestSimulator(t, []string{"MSFT"})
	userOrder(coord, "U1", model.SideSell, 10000)
	botsStayNear(t, sim, coord, events)
}

// Harga acuan mengikuti transaksi, tetapi paling banyak 0,5% per langkah.
func TestReferenceFollowsTradesSlowly(t *testing.T) {
	sim, coord, _ := newTestSimulator(t, []string{"MSFT"})
	userOrder(coord, "U1", model.SideSell, 500)
	userOrder(coord, "U2", model.SideBuy, 500)

	sim.marketMakerStep("MSFT")
	if got, want := sim.referencePrice("MSFT"), 415*1.005; got < want-0.001 || got > want+0.001 {
		t.Errorf("harga acuan = %.3f, seharusnya %.3f", got, want)
	}
}

// Order pengguna bukan sinyal bagi bot trend.
func TestTrendBotIgnoresUserOrders(t *testing.T) {
	sim, coord, _ := newTestSimulator(t, []string{"MSFT"})
	userOrder(coord, "U1", model.SideBuy, 1)
	userOrder(coord, "U2", model.SideSell, 500)

	var prev float64
	sim.trendStep("MSFT", &prev)
	userOrder(coord, "U3", model.SideBuy, 400)
	sim.trendStep("MSFT", &prev)

	counts, err := coord.OrdersByUser("MSFT")
	if err != nil {
		t.Fatal(err)
	}
	if n := counts[sim.botUsers[3].ID]; n != 0 {
		t.Errorf("bot trend memasang %d order hanya karena order pengguna", n)
	}
}
