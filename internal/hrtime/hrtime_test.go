package hrtime

import (
	"testing"
	"time"
)

// Durasi beberapa mikrodetik harus terbaca, dan sesuai dengan jam biasa.
func TestNowResolvesMicroseconds(t *testing.T) {
	smallest := time.Hour
	for range 100 {
		start := Now()
		now := Now()
		for now == start {
			now = Now()
		}
		smallest = min(smallest, now-start)
	}
	if smallest > 10*time.Microsecond {
		t.Errorf("langkah terkecil %v", smallest)
	}
	start, wall := Now(), time.Now()
	time.Sleep(50 * time.Millisecond)
	if got, want := Now()-start, time.Since(wall); got < want-5*time.Millisecond || got > want+5*time.Millisecond {
		t.Errorf("%v, jam biasa %v", got, want)
	}
}
