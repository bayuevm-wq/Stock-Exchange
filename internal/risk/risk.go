package risk

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/antigravity/exchange/internal/model"
)

var (
	ErrInsufficientBalance  = errors.New("insufficient cash balance for buy order")
	ErrInsufficientPosition = errors.New("insufficient position quantity for sell order")
	ErrOrderExceedsLimit    = errors.New("order quantity exceeds maximum allowed limit")
	ErrInvalidOrderPrice    = errors.New("order price must be strictly positive")
	ErrInvalidQuantity      = errors.New("order quantity must be strictly positive")
)

const MaxOrderQuantity = 1000000.0 // Max 1,000,000 shares per order

type LeaderboardEntry struct {
	UserID         int64   `json:"user_id"`
	Username       string  `json:"username"`
	Balance        float64 `json:"balance"`
	PortfolioValue float64 `json:"portfolio_value"`
	TotalEquity    float64 `json:"total_equity"`
	RealizedPnL    float64 `json:"realized_pnl"`
	UnrealizedPnL  float64 `json:"unrealized_pnl"`
}

type PortfolioManager struct {
	users      map[int64]*model.User
	positions  map[int64]map[string]*model.Position
	lastPrices map[string]float64
	mu         sync.RWMutex
}

func NewPortfolioManager() *PortfolioManager {
	return &PortfolioManager{
		users:      make(map[int64]*model.User),
		positions:  make(map[int64]map[string]*model.Position),
		lastPrices: make(map[string]float64),
	}
}

func (pm *PortfolioManager) AddUser(user *model.User) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.users[user.ID] = user
	if _, exists := pm.positions[user.ID]; !exists {
		pm.positions[user.ID] = make(map[string]*model.Position)
	}
}

func (pm *PortfolioManager) GetUser(userID int64) (*model.User, bool) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	u, exists := pm.users[userID]
	if !exists {
		return nil, false
	}
	// Return a copy to avoid external concurrent writes
	copyUser := *u
	return &copyUser, true
}

func (pm *PortfolioManager) UpdateLastPrice(symbol string, price float64) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.lastPrices[symbol] = price
}

func (pm *PortfolioManager) GetPortfolio(userID int64) (float64, []*model.Position, float64, error) {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	user, exists := pm.users[userID]
	if !exists {
		return 0, nil, 0, fmt.Errorf("user not found: %d", userID)
	}

	positionsMap, hasPos := pm.positions[userID]
	var positions []*model.Position
	unrealizedPnL := 0.0
	portfolioVal := 0.0

	if hasPos {
		for _, pos := range positionsMap {
			lastPrice, hasPrice := pm.lastPrices[pos.Symbol]
			if !hasPrice {
				lastPrice = pos.AverageEntryPrice // Fallback if no last trade
			}

			// Calculate unrealized PnL: positionQty * (lastPrice - avgEntryPrice)
			pos.UnrealizedPnL = pos.Quantity * (lastPrice - pos.AverageEntryPrice)
			unrealizedPnL += pos.UnrealizedPnL
			portfolioVal += pos.Quantity * lastPrice

			copyPos := *pos
			positions = append(positions, &copyPos)
		}
	}

	totalEquity := user.Balance + portfolioVal
	return user.Balance, positions, totalEquity, nil
}

// PreTradeCheck validates that the user can place this order.
// For BUY limit orders, we check if they have enough balance: Price * Quantity.
// For SELL limit/market orders, we check if they have enough shares in their position.
func (pm *PortfolioManager) PreTradeCheck(order *model.Order, bestAsk float64) error {
	if order.Quantity <= 0 {
		return ErrInvalidQuantity
	}
	if order.Quantity > MaxOrderQuantity {
		return ErrOrderExceedsLimit
	}
	if order.Type == model.OrderTypeLimit && order.Price <= 0 {
		return ErrInvalidOrderPrice
	}

	pm.mu.RLock()
	defer pm.mu.RUnlock()

	user, exists := pm.users[order.UserID]
	if !exists {
		return fmt.Errorf("user not found: %d", order.UserID)
	}

	if order.Side == model.SideBuy {
		var requiredCash float64
		if order.Type == model.OrderTypeLimit {
			requiredCash = order.Price * order.Quantity
		} else {
			// Market Buy requires estimated cash based on the best ask price
			price := order.Price
			if price <= 0 {
				price = bestAsk
			}
			if price <= 0 {
				return errors.New("cannot place market buy order; no ask liquidity available")
			}
			requiredCash = price * order.Quantity
		}

		if user.Balance < requiredCash {
			return fmt.Errorf("%w (has: $%.2f, needs: $%.2f)", ErrInsufficientBalance, user.Balance, requiredCash)
		}
	} else {
		// Sell Order checks positions
		userPositions, hasPos := pm.positions[order.UserID]
		if !hasPos {
			return ErrInsufficientPosition
		}

		pos, exists := userPositions[order.Symbol]
		if !exists || pos.Quantity < order.Quantity {
			hasQty := 0.0
			if exists {
				hasQty = pos.Quantity
			}
			return fmt.Errorf("%w (has: %.2f, needs: %.2f)", ErrInsufficientPosition, hasQty, order.Quantity)
		}
	}

	return nil
}

// ProcessTradeUpdates updates balances, position quantities, average costs, and realized PnL.
func (pm *PortfolioManager) ProcessTradeUpdates(trade *model.Trade) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	// Update last price
	pm.lastPrices[trade.Symbol] = trade.Price

	// 1. Process Buyer
	buyer, hasBuyer := pm.users[trade.BuyerID]
	if hasBuyer {
		tradeValue := trade.Price * trade.Quantity
		buyer.Balance -= tradeValue

		buyerPosMap := pm.positions[trade.BuyerID]
		pos, exists := buyerPosMap[trade.Symbol]
		if !exists {
			pos = &model.Position{
				UserID:            trade.BuyerID,
				Symbol:            trade.Symbol,
				Quantity:          0,
				AverageEntryPrice: 0,
				RealizedPnL:       0,
				UnrealizedPnL:     0,
			}
			buyerPosMap[trade.Symbol] = pos
		}

		// Calculate new average entry price
		oldQty := pos.Quantity
		oldAvg := pos.AverageEntryPrice
		pos.Quantity += trade.Quantity
		pos.AverageEntryPrice = ((oldQty * oldAvg) + (trade.Quantity * trade.Price)) / pos.Quantity
	}

	// 2. Process Seller
	seller, hasSeller := pm.users[trade.SellerID]
	if hasSeller {
		tradeValue := trade.Price * trade.Quantity
		seller.Balance += tradeValue

		sellerPosMap := pm.positions[trade.SellerID]
		pos, exists := sellerPosMap[trade.Symbol]
		if exists {
			// Realized PnL is based on the average cost of the seller
			realizedPnL := trade.Quantity * (trade.Price - pos.AverageEntryPrice)
			pos.RealizedPnL += realizedPnL
			pos.Quantity -= trade.Quantity

			// If position is closed, reset average price
			if pos.Quantity <= 0 {
				pos.Quantity = 0
				pos.AverageEntryPrice = 0
			}
		}
	}
}

// GetLeaderboard calculates real-time equity (Balance + PortfolioValue) and returns rankings.
func (pm *PortfolioManager) GetLeaderboard() []LeaderboardEntry {
	pm.mu.RLock()
	defer pm.mu.RUnlock()

	var entries []LeaderboardEntry

	for id, u := range pm.users {
		portfolioVal := 0.0
		unrealizedPnL := 0.0
		realizedPnL := 0.0

		if userPositions, exists := pm.positions[id]; exists {
			for _, pos := range userPositions {
				lastPrice, hasPrice := pm.lastPrices[pos.Symbol]
				if !hasPrice {
					lastPrice = pos.AverageEntryPrice
				}
				portfolioVal += pos.Quantity * lastPrice
				pos.UnrealizedPnL = pos.Quantity * (lastPrice - pos.AverageEntryPrice)
				unrealizedPnL += pos.UnrealizedPnL
				realizedPnL += pos.RealizedPnL
			}
		}

		totalEquity := u.Balance + portfolioVal

		entries = append(entries, LeaderboardEntry{
			UserID:         u.ID,
			Username:       u.Username,
			Balance:        u.Balance,
			PortfolioValue: portfolioVal,
			TotalEquity:    totalEquity,
			RealizedPnL:    realizedPnL,
			UnrealizedPnL:  unrealizedPnL,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].TotalEquity > entries[j].TotalEquity
	})

	return entries
}
