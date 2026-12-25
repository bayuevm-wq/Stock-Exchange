// Package hrtime mengukur durasi sependek mikrodetik. Di Windows, jam yang
// dipakai time.Since hanya teliti sampai sekitar setengah milidetik, jadi durasi
// pendek terbaca nol.
package hrtime

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32  = syscall.NewLazyDLL("kernel32.dll")
	counter   = kernel32.NewProc("QueryPerformanceCounter")
	frequency = read(kernel32.NewProc("QueryPerformanceFrequency"))
)

func read(proc *syscall.LazyProc) int64 {
	var value int64
	proc.Call(uintptr(unsafe.Pointer(&value)))
	return value
}

// Now adalah waktu sejak titik acuan yang tetap; hanya selisihnya yang berarti.
func Now() time.Duration {
	ticks := read(counter)
	return time.Duration(ticks/frequency)*time.Second + time.Duration(ticks%frequency)*time.Second/time.Duration(frequency)
}
