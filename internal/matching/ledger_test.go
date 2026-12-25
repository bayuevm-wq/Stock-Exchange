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
func (noRisk) Activate(*model.Order)                               {}
func (noRisk) Replace(string, int64, int64, ...*model.Order) error { return nil }
func (noRisk) ProcessTradeUpdates(*model.Trade, ...*model.Order)   {}
func (noRisk) Release(string, ...*model.Order)                     {}
