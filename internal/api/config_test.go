package api

import (
	"crypto/rand"

	"github.com/antigravity/exchange/internal/config"
)

// testConfig memakai kunci acak baru di tiap pemanggilan.
func testConfig() config.Config {
	return config.Config{JWTSecret: []byte(rand.Text() + rand.Text())}
}
