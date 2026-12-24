package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	// BootID acak per proses server. Akun hanya ada di memori, jadi token dari
	// proses sebelumnya tidak boleh berlaku.
	BootID string `json:"boot_id"`
	jwt.RegisteredClaims
}

type contextKey string

const UserContextKey contextKey = "user_info"

type UserInfo struct {
	UserID   int64
	Username string
}

// GenerateToken creates a JWT token for a user
func GenerateToken(key []byte, userID int64, username, bootID string) (string, error) {
	expirationTime := time.Now().Add(24 * time.Hour)
	claims := &Claims{
		UserID:   userID,
		Username: username,
		BootID:   bootID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expirationTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(key)
}

// VerifyToken validates JWT token and returns claims
func VerifyToken(key []byte, tokenStr string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return key, nil
	})

	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, errors.New("invalid token")
	}

	return claims, nil
}

// Authenticate memeriksa token dan memastikan akunnya memang ada: ID dan
// username harus cocok, dan token harus dibuat oleh proses server ini.
func (h *APIHandler) Authenticate(tokenStr string) (UserInfo, error) {
	claims, err := VerifyToken(h.jwtSecret, tokenStr)
	if err != nil {
		return UserInfo{}, err
	}

	h.mu.RLock()
	user, exists := h.dbUsersByID[claims.UserID]
	h.mu.RUnlock()

	// ID dan Username tidak pernah diubah setelah akun dibuat.
	if claims.BootID != h.bootID || !exists || user.Username != claims.Username {
		return UserInfo{}, errors.New("account no longer exists")
	}
	return UserInfo{UserID: claims.UserID, Username: claims.Username}, nil
}

// AuthMiddleware validates the bearer token and injects UserInfo into request context
func (h *APIHandler) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			writeError(w, http.StatusUnauthorized, "missing authorization header")
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
			writeError(w, http.StatusUnauthorized, "invalid authorization format")
			return
		}

		userInfo, err := h.Authenticate(parts[1])
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized: "+err.Error())
			return
		}

		ctx := context.WithValue(r.Context(), UserContextKey, userInfo)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// TokenBucket Rate Limiter per Client IP
type TokenBucket struct {
	tokens       float64
	capacity     float64
	refillRate   float64 // tokens per second
	lastRefilled time.Time
	mu           sync.Mutex
}

func NewTokenBucket(capacity, refillRate float64) *TokenBucket {
	return &TokenBucket{
		tokens:       capacity,
		capacity:     capacity,
		refillRate:   refillRate,
		lastRefilled: time.Now(),
	}
}

func (tb *TokenBucket) Allow() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(tb.lastRefilled).Seconds()
	tb.lastRefilled = now

	// Refill
	tb.tokens += elapsed * tb.refillRate
	if tb.tokens > tb.capacity {
		tb.tokens = tb.capacity
	}

	if tb.tokens >= 1.0 {
		tb.tokens -= 1.0
		return true
	}

	return false
}

// Catatan IP yang diam selama limiterIdle dibuang, paling sering sekali per
// limiterSweep.
const (
	limiterIdle  = 10 * time.Minute
	limiterSweep = time.Minute
)

type clientBucket struct {
	bucket   *TokenBucket
	lastSeen time.Time
}

type RateLimiter struct {
	limiters  map[string]*clientBucket
	capacity  float64
	rate      float64
	idle      time.Duration
	lastSweep time.Time
	now       func() time.Time // diganti di tes
	mu        sync.Mutex
}

func NewRateLimiter(capacity, rate float64) *RateLimiter {
	// Ember hanya boleh dibuang sesudah penuh lagi, supaya sama dengan yang baru.
	refill := time.Duration(capacity / rate * float64(time.Second))
	return &RateLimiter{
		limiters: make(map[string]*clientBucket),
		capacity: capacity,
		rate:     rate,
		idle:     max(limiterIdle, refill),
		now:      time.Now,
	}
}

func (rl *RateLimiter) getBucket(ip string) *TokenBucket {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	if now.Sub(rl.lastSweep) >= limiterSweep {
		rl.lastSweep = now
		for other, client := range rl.limiters {
			if now.Sub(client.lastSeen) >= rl.idle {
				delete(rl.limiters, other)
			}
		}
	}

	client, exists := rl.limiters[ip]
	if !exists {
		client = &clientBucket{bucket: NewTokenBucket(rl.capacity, rl.rate)}
		rl.limiters[ip] = client
	}
	client.lastSeen = now

	return client.bucket
}

func (rl *RateLimiter) LimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			ip = r.RemoteAddr
		}

		if !rl.getBucket(ip).Allow() {
			writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
			return
		}

		next.ServeHTTP(w, r)
	})
}

// BodyLimit menolak isi permintaan yang menyebut dirinya lebih dari 16 KB.
// Isi tanpa panjang (chunked) dibatasi saat dibaca.
func BodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > maxBodyBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "request body exceeds 16 KB")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// OriginAllowed memeriksa header Origin. Yang boleh: klien tanpa Origin (bukan
// browser), asal yang sama dengan server, dan yang ada di daftar.
func OriginAllowed(r *http.Request, allowed []string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return strings.EqualFold(u.Host, r.Host) || slices.Contains(allowed, strings.ToLower(origin))
}

// CORSMiddleware menolak permintaan dari asal yang tidak diizinkan.
func CORSMiddleware(allowed []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		if origin := r.Header.Get("Origin"); origin != "" {
			if !OriginAllowed(r, allowed) {
				writeError(w, http.StatusForbidden, "origin not allowed")
				return
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, DELETE")
			w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization")
		}

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}
