package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

type candleView struct {
	Timestamp time.Time `json:"timestamp"`
	Open      int64     `json:"open_cents"`
	High      int64     `json:"high_cents"`
	Low       int64     `json:"low_cents"`
	Close     int64     `json:"close_cents"`
	Volume    int64     `json:"volume"`
}

type tickerView struct {
	Last   *int64 `json:"last_price_cents"`
	Change *int64 `json:"price_change_cents"`
	High   *int64 `json:"high_cents"`
	Low    *int64 `json:"low_cents"`
	Volume *int64 `json:"volume"`
}

func (u *user) candles(symbol string) (candles []candleView) {
	u.w.t.Helper()
	data := u.must(http.StatusOK, http.MethodGet, "/api/market/candles/"+symbol, "")
	if err := json.Unmarshal(data, &candles); err != nil {
		u.w.t.Fatalf("candle: %s", data)
	}
	return candles
}

func (u *user) ticker(symbol string) (ticker tickerView) {
	u.w.t.Helper()
	data := u.must(http.StatusOK, http.MethodGet, "/api/market/ticker/"+symbol, "")
	if err := json.Unmarshal(data, &ticker); err != nil {
		u.w.t.Fatalf("ticker: %s", data)
	}
	return ticker
}

// tickerText dan candleText dipakai untuk membandingkan sebelum dan sesudah.
func (u *user) marketText(symbol string) string {
	u.w.t.Helper()
	data, _ := json.Marshal(map[string]any{"ticker": u.ticker(symbol), "candles": u.candles(symbol)})
	return string(data)
}

// mismatchedCandles menghitung menit yang candle-nya tidak sama dengan
// transaksinya. Hanya sah kalau tidak ada transaksi antar-bot.
const mismatchedCandles = `
	SELECT count(*) FROM (
		SELECT symbol, date_trunc('minute', executed_at) AS minute, sum(quantity)::bigint AS volume,
			max(price_cents) AS high, min(price_cents) AS low,
			(array_agg(price_cents ORDER BY seq))[1] AS open, (array_agg(price_cents ORDER BY seq DESC))[1] AS close
		FROM trades GROUP BY 1, 2) t
	FULL JOIN candles c USING (symbol, minute)
	WHERE (c.volume, c.open_cents, c.high_cents, c.low_cents, c.close_cents)
		IS DISTINCT FROM (t.volume, t.open, t.high, t.low, t.close)`

// Server yang dibunuh di tengah menit melanjutkan candle yang sama sesudah
// menyala, dan ticker 24 jam tidak mulai dari nol.
func TestCandlesAndTickerSurviveKill(t *testing.T) {
	w := newWorld(t)
	s := w.start(options{})
	seller, buyer := w.signUp("penjual"), w.signUp("pembeli")
	s.shutdown()
	w.seedShares(seller, 100, 1000)
	s = w.start(options{})
	trade := func(price, quantity int64) {
		seller.order("SELL", "LIMIT", price, quantity, 0)
		buyer.order("BUY", "LIMIT", price, quantity, 0)
	}
	// Semua langkah harus muat dalam satu menit.
	if left := time.Until(time.Now().Truncate(time.Minute).Add(time.Minute)); left < 20*time.Second {
		time.Sleep(left)
	}

	trade(1000, 3)
	trade(1040, 2)
	trade(970, 1)
	time.Sleep(200 * time.Millisecond)
	before := buyer.marketText("AAPL")
	s.kill()
	if n := w.number(mismatchedCandles); n != 0 {
		t.Fatalf("sesudah mati paksa: %d candle tidak cocok dengan transaksi", n)
	}
	w.start(options{})

	if after := buyer.marketText("AAPL"); after != before {
		t.Fatalf("berubah sesudah menyala.\nsebelum: %s\nsesudah: %s", before, after)
	}
	trade(1020, 4)
	time.Sleep(200 * time.Millisecond)
	candles := buyer.candles("AAPL")
	if len(candles) != 1 {
		t.Fatalf("candle menit ini terbelah: %+v", candles)
	}
	got := candles[0]
	got.Timestamp = time.Time{}
	if want := (candleView{Open: 1000, High: 1040, Low: 970, Close: 1020, Volume: 10}); got != want {
		t.Errorf("candle = %+v, seharusnya %+v", got, want)
	}
	ticker := buyer.ticker("AAPL")
	gotTicker := []int64{*ticker.Last, *ticker.Change, *ticker.High, *ticker.Low, *ticker.Volume}
	if want := []int64{1020, 20, 1040, 970, 10}; !slices.Equal(gotTicker, want) {
		t.Errorf("ticker last/change/high/low/volume = %v, seharusnya %v", gotTicker, want)
	}
	if n := w.number(`SELECT count(*) FROM candles`); n != 1 || w.number(mismatchedCandles) != 0 {
		t.Errorf("%d baris candle, atau tidak cocok dengan transaksi", n)
	}
}

// Harga pasar dipulihkan dari candle 5 menit terakhir, atau dari harga terakhir
// kalau tidak ada candle. Order LIMIT di luar pagar dibalas 400.
func TestMarketPriceSurvivesRestart(t *testing.T) {
	w := newWorld(t)
	s := w.start(options{})
	budi := w.signUp("budi")
	s.shutdown()
	insert := `INSERT INTO candles VALUES ('AAPL', date_trunc('minute', now()) - $1::interval, $2, $2, $2, $2, $3, $4)`
	w.sql(insert, "2 minutes", 900, 3, 1000)
	w.sql(insert, "1 minute", 1500, 1, 1200) // rata-rata tertimbang 1050
	w.sql(`INSERT INTO last_prices VALUES ('AAPL', 1500), ('MSFT', 2000)`)
	w.start(options{})

	// Harga tertinggi yang diterima 5% di atas harga pasar.
	for symbol, highest := range map[string]int64{"AAPL": 1102, "MSFT": 2100} {
		budi.must(http.StatusAccepted, http.MethodPost, "/api/orders", orderBody(symbol, "BUY", "LIMIT", highest, 1, 0))
		data := budi.must(http.StatusBadRequest, http.MethodPost, "/api/orders", orderBody(symbol, "BUY", "LIMIT", highest+1, 1, 0))
		if !strings.Contains(string(data), "5% above the market price") {
			t.Errorf("%s: pesan %s", symbol, data)
		}
	}
	if got := budi.portfolio(); got.Reserved != 1102+2100 {
		t.Errorf("terkunci %d sen", got.Reserved)
	}
}

// Ticker hanya memuat 24 jam terakhir dari candle tersimpan; grafik memuat yang
// lebih lama juga.
func TestTickerRestoredFromLastDayOnly(t *testing.T) {
	w := newWorld(t)
	w.start(options{}).shutdown()
	insert := `INSERT INTO candles VALUES ('AAPL', date_trunc('minute', now()) - $1::interval, $2, $3, $4, $5, $6, 0)`
	w.sql(insert, "25 hours", 9000, 9900, 8000, 9500, 1000) // di luar 24 jam
	w.sql(insert, "23 hours", 1000, 1500, 800, 1200, 7)
	w.sql(insert, "1 minute", 1200, 1300, 1100, 1250, 5)
	w.sql(insert, "31 days", 1, 1, 1, 1, 1)
	w.sql(`INSERT INTO last_prices VALUES ('AAPL', 1250)`)
	w.start(options{})

	viewer := w.client("penonton")
	ticker := viewer.ticker("AAPL")
	got := []int64{*ticker.Last, *ticker.Change, *ticker.High, *ticker.Low, *ticker.Volume}
	if want := []int64{1250, 250, 1500, 800, 12}; !slices.Equal(got, want) {
		t.Errorf("ticker last/change/high/low/volume = %v, seharusnya %v", got, want)
	}
	if candles := viewer.candles("AAPL"); len(candles) != 3 {
		t.Errorf("%d candle di grafik, seharusnya 3 (yang 31 hari terhapus)", len(candles))
	}
	if n := w.number(`SELECT count(*) FROM candles`); n != 3 {
		t.Errorf("%d candle di database", n)
	}
}
