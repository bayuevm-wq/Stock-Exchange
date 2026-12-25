package api

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/antigravity/exchange/internal/model"
)

const (
	defaultPageSize = 50
	maxPageSize     = 100
	// historyWait adalah lama terbanyak menunggu antrean tulis, supaya order yang
	// baru selesai pasti sudah ada di riwayat.
	historyWait  = time.Second
	queryTimeout = 3 * time.Second
)

// History membaca riwayat tersimpan: baris dengan nomor urut di bawah before,
// terbaru dulu. Dipenuhi *store.Store.
type History interface {
	OrderHistory(ctx context.Context, userID, before int64, limit int) ([]model.HistoryOrder, error)
	TradeHistory(ctx context.Context, userID, before int64, limit int) ([]model.UserTrade, error)
}

type page[T any] struct {
	Items []T `json:"items"`
	// NextCursor nil berarti tidak ada lagi yang lebih lama.
	NextCursor *string `json:"next_cursor"`
}

func (h *APIHandler) HandleGetOrderHistory(w http.ResponseWriter, r *http.Request) {
	var query pageQuery[model.HistoryOrder]
	if h.History != nil {
		query = h.History.OrderHistory
	}
	servePage(h, w, r, query, func(o model.HistoryOrder) int64 { return o.ClosedSeq })
}

func (h *APIHandler) HandleGetTradeHistory(w http.ResponseWriter, r *http.Request) {
	var query pageQuery[model.UserTrade]
	if h.History != nil {
		query = h.History.TradeHistory
	}
	servePage(h, w, r, query, func(t model.UserTrade) int64 { return t.Seq })
}

type pageQuery[T any] func(ctx context.Context, userID, before int64, limit int) ([]T, error)

// servePage melayani satu halaman riwayat milik pemanggil. ?limit bawaannya 50
// dan paling banyak 100; ?cursor adalah next_cursor halaman sebelumnya.
func servePage[T any](h *APIHandler, w http.ResponseWriter, r *http.Request, query pageQuery[T], seq func(T) int64) {
	userInfo := r.Context().Value(UserContextKey).(UserInfo)

	limit, before := defaultPageSize, int64(math.MaxInt64)
	values := r.URL.Query()
	if raw := values.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = min(n, maxPageSize)
	}
	if raw := values.Get("cursor"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "invalid cursor")
			return
		}
		before = n
	}

	unavailable := func() {
		writeError(w, http.StatusServiceUnavailable, "history unavailable, try again shortly")
	}
	if query == nil {
		unavailable()
		return
	}
	if h.Saved != nil {
		ctx, cancel := context.WithTimeout(r.Context(), historyWait)
		defer cancel()
		if err := h.Saved(ctx); err != nil {
			unavailable()
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	// Satu baris lebih, untuk tahu apakah masih ada halaman berikutnya.
	items, err := query(ctx, userInfo.UserID, before, limit+1)
	if err != nil {
		unavailable()
		return
	}

	result := page[T]{Items: items}
	if len(items) > limit {
		result.Items = items[:limit]
		next := strconv.FormatInt(seq(items[limit-1]), 10)
		result.NextCursor = &next
	}
	if result.Items == nil {
		result.Items = []T{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
