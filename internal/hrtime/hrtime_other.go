//go:build !windows

// Package hrtime mengukur durasi sependek mikrodetik.
package hrtime

import "time"

var start = time.Now()

// Now adalah waktu sejak titik acuan yang tetap; hanya selisihnya yang berarti.
func Now() time.Duration { return time.Since(start) }
