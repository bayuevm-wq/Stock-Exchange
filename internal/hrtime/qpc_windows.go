package hrtime

import (
	"syscall"
	"unsafe"
)

// QueryPerformanceCounter: jam resolusi tinggi milik Windows.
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
