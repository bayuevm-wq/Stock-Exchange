package model

import (
	"fmt"
	"time"
)

// Semua uang dalam sen (int64) dan semua jumlah dalam lembar utuh (int64).

// FormatCents menulis sen sebagai dolar untuk pesan error, tanpa pecahan biner.
func FormatCents(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s$%d.%02d", sign, cents/100, cents%100)
}

type Side string

const (
	SideBuy  Side = "BUY"
	SideSell Side = "SELL"
)

type OrderType string

const (
	OrderTypeMarket OrderType = "MARKET"
	OrderTypeLimit  OrderType = "LIMIT"
	OrderTypeStop   OrderType = "STOP"
)

type OrderStatus string

const (
	StatusPending         OrderStatus = "PENDING"
	StatusPartiallyFilled OrderStatus = "PARTIALLY_FILLED"
	StatusFilled          OrderStatus = "FILLED"
	StatusCancelled       OrderStatus = "CANCELLED"
	StatusRejected        OrderStatus = "REJECTED"
)

type Order struct {
	ID             string      `json:"id"`
	UserID         int64       `json:"user_id"`
	Symbol         string      `json:"symbol"`
	Side           Side        `json:"side"`
	Type           OrderType   `json:"type"`
	PriceCents     int64       `json:"price_cents"`
	Quantity       int64       `json:"quantity"`
	FilledQuantity int64       `json:"filled_quantity"`
	StopPriceCents int64       `json:"stop_price_cents,omitempty"`
	Status         OrderStatus `json:"status"`
	CreatedAt      time.Time   `json:"created_at"`
	// LimitCents adalah harga tertinggi per lembar yang boleh dibayar order beli,
	// sebesar dana yang dikunci. Diisi modul risiko.
	LimitCents int64 `json:"-"`
	// MinFillCents dan MaxFillCents adalah rentang harga lawan yang boleh diambil
	// order ini; 0 berarti tanpa batas. Sisa yang tertahan batas ini dibatalkan.
	MinFillCents int64 `json:"-"`
	MaxFillCents int64 `json:"-"`
	// NoRest membatalkan sisa order LIMIT, bukan menaruhnya di book.
	NoRest bool `json:"-"`
	// Seq adalah nomor urut antrean: menentukan giliran di harga yang sama.
	Seq int64 `json:"-"`
	// Revision naik tiap order diubah; revisi lama tetap ada di riwayat.
	Revision int `json:"-"`
}

// Trade disiarkan ke siapa saja, jadi pengguna dan ordernya tidak ikut ditulis.
type Trade struct {
	ID            string    `json:"id"`
	BuyerID       int64     `json:"-"`
	SellerID      int64     `json:"-"`
	Symbol        string    `json:"symbol"`
	PriceCents    int64     `json:"price_cents"`
	Quantity      int64     `json:"quantity"`
	BuyerOrderID  string    `json:"-"`
	SellerOrderID string    `json:"-"`
	ExecutedAt    time.Time `json:"executed_at"`
	// Candle adalah salinan candle menit ini sesudah transaksi ini, diisi engine
	// supaya keduanya tersimpan bersama.
	Candle *Candlestick `json:"-"`
}

type Position struct {
	UserID   int64  `json:"user_id"`
	Symbol   string `json:"symbol"`
	Quantity int64  `json:"quantity"`
	// ReservedQuantity adalah bagian Quantity yang dikunci order jual aktif.
	ReservedQuantity int64 `json:"reserved_quantity"`
	// CostBasisCents adalah total biaya seluruh lembar, bukan harga rata-rata.
	CostBasisCents     int64 `json:"cost_basis_cents"`
	RealizedPnLCents   int64 `json:"realized_pnl_cents"`
	UnrealizedPnLCents int64 `json:"unrealized_pnl_cents"`
}

type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	PasswordHash string `json:"-"`
	BalanceCents int64  `json:"balance_cents"` // total, termasuk yang terkunci
	// ReservedCents adalah dana yang dikunci order beli aktif.
	ReservedCents int64 `json:"reserved_cents"`
	IsBot         bool  `json:"-"`
	IsAdmin       bool  `json:"-"`
}

type Candlestick struct {
	Symbol     string    `json:"symbol"`
	Timestamp  time.Time `json:"timestamp"`
	OpenCents  int64     `json:"open_cents"`
	HighCents  int64     `json:"high_cents"`
	LowCents   int64     `json:"low_cents"`
	CloseCents int64     `json:"close_cents"`
	Volume     int64     `json:"volume"`
	// VWAPCents adalah rata-rata harga tertimbang volume di menit ini.
	VWAPCents int64 `json:"-"`
}

// OrderBookSnapshot represents the L2 depth of the order book.
type PriceLevel struct {
	PriceCents int64 `json:"price_cents"`
	Quantity   int64 `json:"quantity"`
	Orders     int   `json:"orders_count"`
}

type OrderBookSnapshot struct {
	Symbol    string       `json:"symbol"`
	Bids      []PriceLevel `json:"bids"`
	Asks      []PriceLevel `json:"asks"`
	Timestamp time.Time    `json:"timestamp"`
}

type MarketTicker struct {
	// Kolom bernilai null berarti datanya belum ada, bukan nol.
	Symbol           string     `json:"symbol"`
	LastPriceCents   *int64     `json:"last_price_cents"`
	PriceChangeCents *int64     `json:"price_change_cents"`
	PercentChange    *float64   `json:"percent_change"`
	HighCents        *int64     `json:"high_cents"`
	LowCents         *int64     `json:"low_cents"`
	Volume           *int64     `json:"volume"`
	Timestamp        *time.Time `json:"timestamp"`
}
