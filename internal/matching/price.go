package matching

import (
	"math/bits"
	"time"
)

// priceWindow adalah rentang transaksi yang membentuk harga pasar.
const priceWindow = 5 * time.Minute

// fencePercent adalah jarak terjauh dari harga pasar yang merugikan pemesan:
// pembeli tidak terisi di atasnya, penjual tidak terisi di bawahnya.
const fencePercent = 5

// fenceBounds adalah harga beli tertinggi dan harga jual terendah, dibulatkan ke
// dalam.
func fenceBounds(reference int64) (lowestSell, highestBuy int64) {
	return (reference*(100-fencePercent) + 99) / 100, reference * (100 + fencePercent) / 100
}

// total adalah jumlah harga kali lembar. Dihitung 128 bit, karena banyak
// transaksi besar bisa melampaui int64.
type total struct{ hi, lo uint64 }

func valueOf(priceCents, quantity int64) total {
	hi, lo := bits.Mul64(uint64(priceCents), uint64(quantity))
	return total{hi, lo}
}

func (t total) add(u total) total {
	lo, carry := bits.Add64(t.lo, u.lo, 0)
	hi, _ := bits.Add64(t.hi, u.hi, carry)
	return total{hi, lo}
}

func (t total) sub(u total) total {
	lo, borrow := bits.Sub64(t.lo, u.lo, 0)
	hi, _ := bits.Sub64(t.hi, u.hi, borrow)
	return total{hi, lo}
}

// average membagi dengan jumlah lembar, dibulatkan ke sen terdekat. Hasilnya
// tidak pernah melebihi harga tertinggi yang dijumlahkan.
func (t total) average(quantity int64) int64 {
	t = t.add(total{lo: uint64(quantity) / 2})
	quotient, _ := bits.Div64(t.hi, t.lo, uint64(quantity))
	return int64(quotient)
}

type priceBucket struct {
	second   int64
	value    total
	quantity int64
}

// marketPrice adalah rata-rata harga tertimbang volume dari transaksi
// priceWindow terakhir, dikelompokkan per detik. Hanya disentuh goroutine engine.
type marketPrice struct {
	buckets  []priceBucket
	value    total
	quantity int64
	last     int64 // nilai terakhir, dipakai selagi tidak ada transaksi
}

func (p *marketPrice) expire(now time.Time) {
	oldest := now.Add(-priceWindow).Unix()
	for len(p.buckets) > 0 && p.buckets[0].second <= oldest {
		p.value = p.value.sub(p.buckets[0].value)
		p.quantity -= p.buckets[0].quantity
		p.buckets = p.buckets[1:]
	}
}

func (p *marketPrice) add(at time.Time, priceCents, quantity int64) {
	p.expire(at)
	// Jam yang mundur masuk ke kelompok terakhir.
	if n := len(p.buckets); n == 0 || p.buckets[n-1].second < at.Unix() {
		p.buckets = append(p.buckets, priceBucket{second: at.Unix()})
	}
	bucket := &p.buckets[len(p.buckets)-1]
	value := valueOf(priceCents, quantity)
	bucket.value, bucket.quantity = bucket.value.add(value), bucket.quantity+quantity
	p.value, p.quantity = p.value.add(value), p.quantity+quantity
	p.last = p.value.average(p.quantity)
}

// at mengembalikan harga pasar pada waktu now; 0 bila belum pernah ada harga.
func (p *marketPrice) at(now time.Time) int64 {
	p.expire(now)
	if p.quantity > 0 {
		return p.value.average(p.quantity)
	}
	return p.last
}
