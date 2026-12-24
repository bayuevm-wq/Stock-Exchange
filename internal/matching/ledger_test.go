package matching

import "github.com/antigravity/exchange/internal/model"

// noRisk dipakai tes yang hanya menguji pencocokan.
type noRisk struct{}

func (noRisk) Reserve(o *model.Order, bestAskCents int64) error {
	if o.Type == model.OrderTypeMarket {
		o.LimitCents = bestAskCents * 2
	}
	return nil
}
func (noRisk) Replace(string, int64, int64) error { return nil }
func (noRisk) ProcessTradeUpdates(*model.Trade)   {}
func (noRisk) Release(string)                     {}
