package model

import "errors"

// ErrUsernameTaken: username (tanpa membedakan huruf besar) sudah ada di database.
var ErrUsernameTaken = errors.New("username already exists")

// Change adalah satu perubahan ledger yang harus disimpan. Semua angkanya nilai
// akhir, bukan selisih, jadi menyimpannya dua kali hasilnya sama.
type Change struct {
	Orders    []OrderState
	Balances  []Balance
	Positions []Position
	Trade     *Trade // nil bila perubahan ini bukan transaksi
	TradeSeq  int64
	Candles   []Candlestick
}

// OrderState adalah salinan satu order pada saat perubahan.
type OrderState struct {
	Order
	// ClosedSeq urutan order menjadi final; 0 selama masih aktif.
	ClosedSeq int64
}

type Balance struct {
	UserID       int64
	BalanceCents int64
}

// Journal menerima perubahan ledger sesuai urutannya. Dipanggil selagi lock
// ledger dipegang, jadi tidak boleh menunggu I/O.
type Journal interface {
	Append(Change)
	// SetPrice mencatat harga transaksi terakhir, juga dari transaksi antar-bot.
	SetPrice(symbol string, priceCents int64)
}

// Active memberi tahu apakah order masih menunggu di bursa.
func (s OrderStatus) Active() bool {
	return s == StatusPending || s == StatusPartiallyFilled
}
