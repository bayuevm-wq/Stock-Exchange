package simulation

import (
	"testing"

	"github.com/antigravity/exchange/internal/matching"
	"github.com/antigravity/exchange/internal/model"
)

// Pembeli dan penjual dipisah: order yang bertemu order sendiri dibatalkan.
const userID, sellerID = 999, 998

func userOrder(coord *matching.EngineCoordinator, id string, side model.Side, priceCents int64) {
	user := int64(userID)
	if side == model.SideSell {
		user = sellerID
	}
	coord.PlaceOrder(&model.Order{ID: id, UserID: user, Symbol: "MSFT", Side: side,
		Type: model.OrderTypeLimit, PriceCents: priceCents, Quantity: 1})
}

// botTrade membuat satu transaksi antara order jual pengguna dan beli dari bot.
func botTrade(sim *Simulator, coord *matching.EngineCoordinator, priceCents int64) {
	userOrder(coord, "jual", model.SideSell, priceCents)
	coord.PlaceOrder(&model.Order{ID: "beli-bot", UserID: sim.botUsers[botNoise].ID, Symbol: "MSFT", Side: model.SideBuy,
		Type: model.OrderTypeLimit, PriceCents: priceCents, Quantity: 1})
}

// botsStayNear menjalankan bot di book tanpa order awal dan menuntut semua
// harga transaksi serta ask terbaik tetap di sekitar harga awal MSFT.
func botsStayNear(t *testing.T, sim *Simulator, coord *matching.EngineCoordinator, events chan *matching.EngineEvent) {
	t.Helper()
	const low, high = 41500 * 97 / 100, 41500 * 103 / 100
	var prev int64
	for step := range 100 {
		sim.marketMakerStep("MSFT")
		snap, err := coord.GetSnapshot("MSFT", 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Asks) > 0 && snap.Asks[0].PriceCents < low {
			t.Fatalf("langkah %d: bot menjual di %d sen", step, snap.Asks[0].PriceCents)
		}
		if len(snap.Bids) > 0 && snap.Bids[0].PriceCents > high {
			t.Fatalf("langkah %d: bot membeli di %d sen", step, snap.Bids[0].PriceCents)
		}
		sim.noiseStep("MSFT")
		sim.trendStep("MSFT", &prev)
		for _, ev := range drain(events) {
			if trade, ok := ev.Data.(*model.Trade); ok && (trade.PriceCents < low || trade.PriceCents > high) {
				t.Fatalf("langkah %d: transaksi di %d sen", step, trade.PriceCents)
			}
		}
	}
}

func TestUserBidDoesNotMoveBotPrices(t *testing.T) {
	sim, coord, events := newTestSimulator(t, []string{"MSFT"})
	userOrder(coord, "U1", model.SideBuy, 100) // $1
	botsStayNear(t, sim, coord, events)
}

func TestUserAskDoesNotMoveBotPrices(t *testing.T) {
	sim, coord, events := newTestSimulator(t, []string{"MSFT"})
	userOrder(coord, "U1", model.SideSell, 1_000_000) // $10.000
	botsStayNear(t, sim, coord, events)
}

// Transaksi antar-pengguna tidak menggerakkan harga acuan.
func TestReferenceIgnoresTradesBetweenUsers(t *testing.T) {
	sim, coord, _ := newTestSimulator(t, []string{"MSFT"})
	userOrder(coord, "U1", model.SideSell, 50000)
	userOrder(coord, "U2", model.SideBuy, 50000)
	if got := coord.LastTradePrice("MSFT"); got != 50000 {
		t.Fatalf("tidak ada transaksi: %d", got)
	}
	if got := sim.advanceReference("MSFT"); got != 41500 {
		t.Errorf("harga acuan = %d sen, seharusnya tetap 41500", got)
	}
}

// Harga acuan mengikuti transaksi bot, tetapi paling banyak 0,5% per langkah.
func TestReferenceFollowsTradesSlowly(t *testing.T) {
	sim, coord, _ := newTestSimulator(t, []string{"MSFT"})
	botTrade(sim, coord, 50000)

	sim.marketMakerStep("MSFT")
	// 0,5% dari 41500 sen adalah 207,5; dibulatkan ke bawah.
	if got, want := sim.referencePrice("MSFT"), int64(41707); got != want {
		t.Errorf("harga acuan = %d sen, seharusnya %d", got, want)
	}
}

// Order pengguna bukan sinyal bagi bot trend.
func TestTrendBotIgnoresUserOrders(t *testing.T) {
	sim, coord, events := newTestSimulator(t, []string{"MSFT"})
	userOrder(coord, "U1", model.SideBuy, 100)
	userOrder(coord, "U2", model.SideSell, 50000)

	var prev int64
	sim.trendStep("MSFT", &prev)
	userOrder(coord, "U3", model.SideBuy, 40000)
	sim.trendStep("MSFT", &prev)

	// Order bot trend tidak menunggu di book, jadi diperiksa lewat event-nya.
	for _, ev := range drain(events) {
		if order, ok := ev.Data.(*model.Order); ok && order.UserID == sim.botUsers[botTrend].ID {
			t.Fatalf("bot trend memasang order hanya karena order pengguna: %+v", order)
		}
	}
}
