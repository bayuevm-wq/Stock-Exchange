package websocket

import (
	"slices"
	"strings"
	"time"
)

// Batas per koneksi. Web mengirim sekitar 10 pesan saat menyambung dan 6 tiap
// pindah saham, jauh di bawah batas ini.
const (
	messagesPerSecond = 20
	messageBurst      = 60
	// maxStrikes adalah jumlah pelanggaran (pesan rusak, topik tidak dikenal,
	// atau melewati batas laju) sebelum koneksi ditutup.
	maxStrikes = 20
)

// guard menghitung laju dan pelanggaran satu koneksi. Hanya dipakai readPump.
type guard struct {
	tokens  float64
	last    time.Time
	strikes int
}

func newGuard() *guard { return &guard{tokens: messageBurst, last: time.Now()} }

// allow mengambil jatah untuk satu pesan.
func (g *guard) allow() bool {
	now := time.Now()
	g.tokens = min(g.tokens+now.Sub(g.last).Seconds()*messagesPerSecond, messageBurst)
	g.last = now
	if g.tokens < 1 {
		return false
	}
	g.tokens--
	return true
}

// strike mencatat satu pelanggaran dan memberi tahu apakah sudah terlalu banyak.
func (g *guard) strike() bool {
	g.strikes++
	return g.strikes >= maxStrikes
}

var (
	// publicFeeds bisa dilanggani untuk semua saham ("market.trades") atau satu
	// ("market.trades:AAPL").
	publicFeeds  = []string{"market.orderbook", "market.trades", "market.candles", "market.ticker"}
	privateFeeds = []string{"user.orders", "user.positions"}
)

// knownTopic membatasi isi Subscriptions: tanpa ini satu koneksi bisa menyimpan
// topik sampah tanpa batas di memori.
func (h *Hub) knownTopic(topic string) bool {
	feed, symbol, perSymbol := strings.Cut(topic, ":")
	if !perSymbol {
		return slices.Contains(publicFeeds, feed) || slices.Contains(privateFeeds, feed)
	}
	return slices.Contains(publicFeeds, feed) && slices.Contains(h.Symbols, symbol)
}

// known memberi tahu apakah pesan ini termasuk protokol.
func (h *Hub) known(msg WSMessage) bool {
	switch msg.Action {
	case "auth":
		return true
	case "subscribe", "unsubscribe":
		return h.knownTopic(msg.Topic)
	}
	return false
}
