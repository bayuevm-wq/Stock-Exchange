//go:build !race

package simulation

import "time"

// simulatedDay adalah lama pasar yang dijalankan TestBotsSurviveADay.
const simulatedDay = 24 * time.Hour
