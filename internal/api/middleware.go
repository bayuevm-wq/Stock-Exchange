package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var JwtKey = []byte("exchange_super_secret_key_12345")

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
func GenerateToken(userID int64, username, bootID string) (string, error) {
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
	return token.SignedString(JwtKey)
}

// VerifyToken validates JWT token and returns claims
func VerifyToken(tokenStr string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return JwtKey, nil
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
	claims, err := VerifyToken(tokenStr)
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
			http.Error(w, `{"error":"missing authorization header"}`, http.StatusUnauthorized)
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
			http.Error(w, `{"error":"invalid authorization format"}`, http.StatusUnauthorized)
			return
		}

		userInfo, err := h.Authenticate(parts[1])
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"unauthorized: %v"}`, err), http.StatusUnauthorized)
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

type RateLimiter struct {
	limiters map[string]*TokenBucket
	capacity float64
	rate     float64
	mu       sync.Mutex
}

func NewRateLimiter(capacity, rate float64) *RateLimiter {
	return &RateLimiter{
		limiters: make(map[string]*TokenBucket),
		capacity: capacity,
		rate:     rate,
	}
}

func (rl *RateLimiter) getBucket(ip string) *TokenBucket {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	bucket, exists := rl.limiters[ip]
	if !exists {
		bucket = NewTokenBucket(rl.capacity, rl.rate)
		rl.limiters[ip] = bucket
	}

	return bucket
}

func (rl *RateLimiter) LimitMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := r.RemoteAddr
		// Strip port if present
		if idx := strings.LastIndex(ip, ":"); idx != -1 {
			ip = ip[:idx]
		}

		bucket := rl.getBucket(ip)
		if !bucket.Allow() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":"rate limit exceeded"}`))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// CORS Middleware
func CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS, PUT, DELETE")
		w.Header().Set("Access-Control-Allow-Headers", "Accept, Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		next.ServeHTTP(w, r)
	})
}
