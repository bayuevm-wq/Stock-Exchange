// Package hrtime mengukur durasi sependek mikrodetik. Di Windows, jam yang
// dipakai time.Since hanya teliti sampai sekitar setengah milidetik, jadi durasi
// pendek terbaca nol.
//
// Di sini penghitung siklus prosesor (RDTSC) dibaca langsung: memanggil
// QueryPerformanceCounter lewat syscall makan sekitar 75 ns, terlalu mahal untuk
// dipakai dua kali per order.
package hrtime

import "time"

func rdtsc() int64

var origin, nanosPerTick = calibrate()

// calibrate mengukur lama satu siklus penghitung terhadap jam Windows.
func calibrate() (int64, float64) {
	const window = 20 // milidetik
	startCounter, start := read(counter), rdtsc()
	for read(counter)-startCounter < frequency*window/1000 {
	}
	elapsedCounter, ticks := read(counter)-startCounter, rdtsc()-start
	return start, float64(elapsedCounter) / float64(frequency) * 1e9 / float64(ticks)
}

// Now adalah waktu sejak titik acuan yang tetap; hanya selisihnya yang berarti.
func Now() time.Duration { return time.Duration(float64(rdtsc()-origin) * nanosPerTick) }
