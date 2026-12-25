package model

import "time"

// HistoryOrder adalah order yang sudah final, dengan nomor urutnya di riwayat.
type HistoryOrder struct {
	Order
	ClosedSeq int64 `json:"seq"`
}

// UserTrade adalah satu transaksi dilihat dari satu pihak, tanpa lawannya.
type UserTrade struct {
	Seq        int64     `json:"seq"`
	ExecutedAt time.Time `json:"executed_at"`
	Symbol     string    `json:"symbol"`
	Side       Side      `json:"side"`
	PriceCents int64     `json:"price_cents"`
	Quantity   int64     `json:"quantity"`
	ValueCents int64     `json:"value_cents"`
}
