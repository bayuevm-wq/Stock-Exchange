//go:build windows && !amd64

// Package hrtime mengukur durasi sependek mikrodetik.
package hrtime

import "time"

// Now adalah waktu sejak titik acuan yang tetap; hanya selisihnya yang berarti.
func Now() time.Duration {
	ticks := read(counter)
	return time.Duration(ticks/frequency)*time.Second + time.Duration(ticks%frequency)*time.Second/time.Duration(frequency)
}
