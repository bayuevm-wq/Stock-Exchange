package simulation

import "testing"

// Market maker memasang 8 level per sisi, semuanya di harga berbeda, dengan
// jarak yang sebanding dengan harga.
func TestMarketMakerQuotesEightDistinctLevels(t *testing.T) {
	for _, reference := range []int64{100, 17000, 1_000_000} {
		sim, coord, _ := newTestSimulator(t, []string{"MSFT"})
		sim.reference["MSFT"] = reference
		sim.marketMakerStep("MSFT")
		snap, err := coord.GetSnapshot("MSFT", 20)
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Bids) != 8 || len(snap.Asks) != 8 {
			t.Fatalf("acuan %d: %d bid dan %d ask, seharusnya 8 dan 8", reference, len(snap.Bids), len(snap.Asks))
		}
		// Jarak terjauh: 8 level kali paling banyak 0,04%, dan paling sedikit
		// 8 sen. Pembulatan ke sen dan tarikan ke harga awal diberi 2% ruang.
		mid := sim.referencePrice("MSFT")
		spread := snap.Asks[7].PriceCents - mid
		low, high := max(mid*8/10_000-8, 8), max(mid*8*4/10_000, 8)
		if spread < low || spread > high {
			t.Errorf("acuan %d: level terjauh berjarak %d sen, seharusnya %d sampai %d", mid, spread, low, high)
		}
	}
}

// Tanpa transaksi sama sekali, harga acuan yang jauh dari harga awal kembali
// mendekatinya, dari bawah maupun dari atas.
func TestReferenceIsPulledTowardStart(t *testing.T) {
	start := startPrice("MSFT")
	for _, from := range []int64{start / 2, start * 2} {
		sim, _, _ := newTestSimulator(t, []string{"MSFT"})
		sim.reference["MSFT"] = from
		for range 1000 {
			sim.marketMakerStep("MSFT")
		}
		got := sim.referencePrice("MSFT")
		if abs(got-start) >= abs(from-start)*95/100 {
			t.Errorf("dari %d sen: sesudah 1000 langkah masih %d sen", from, got)
		}
		if (from < start) != (got < start) {
			t.Errorf("dari %d sen: melompati harga awal menjadi %d sen", from, got)
		}
	}
}

func abs(v int64) int64 { return max(v, -v) }
