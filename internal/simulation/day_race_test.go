//go:build race

package simulation

import "time"

// Detektor race memperlambat belasan kali, jadi cukup satu jam untuk mencari
// race. CI menjalankan 24 jam penuh di langkah terpisah tanpa -race.
const simulatedDay = time.Hour
