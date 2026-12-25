package risk

// Bagian ledger yang menyimpan dan memulihkan keadaan. Order, saldo, posisi, dan
// transaksi bot tidak pernah dicatat.

import (
	"fmt"

	"github.com/antigravity/exchange/internal/model"
)

// SetJournal memasang tujuan pencatatan. seq adalah nomor urut terbesar yang
// sudah tersimpan. Dipanggil sebelum engine memproses perintah.
func (pm *PortfolioManager) SetJournal(journal model.Journal, seq int64) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.journal, pm.seq = journal, seq
}

// nextSeq memberi nomor urut antrean berikutnya. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) nextSeq() int64 {
	pm.seq++
	return pm.seq
}

// persisted memberi tahu apakah data pengguna ini disimpan. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) persisted(userID int64) bool {
	user, exists := pm.users[userID]
	return exists && !user.IsBot
}

// addOrder menambahkan salinan order ke perubahan. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) addOrder(change *model.Change, order *model.Order) {
	if !pm.persisted(order.UserID) {
		return
	}
	state := model.OrderState{Order: *order}
	if !order.Status.Active() {
		state.ClosedSeq = pm.nextSeq()
	}
	change.Orders = append(change.Orders, state)
}

// record mengirim perubahan ke journal. Pemanggil memegang pm.mu.
func (pm *PortfolioManager) record(change model.Change) {
	if pm.journal == nil || (len(change.Orders) == 0 && len(change.Balances) == 0 && change.Trade == nil && len(change.Candles) == 0) {
		return
	}
	pm.journal.Append(change)
}

// Activate memberi order STOP yang terpicu tempat baru di antrean: urutannya di
// order book ditentukan saat terpicu, bukan saat dipasang.
func (pm *PortfolioManager) Activate(order *model.Order) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	order.Seq = pm.nextSeq()
	var change model.Change
	state := *order
	state.Status = model.StatusPending
	pm.addOrder(&change, &state)
	pm.record(change)
}

// Restore* mengisi ledger dari data tersimpan saat menyala, sebelum engine
// berjalan. Tidak ada yang dicatat ulang.

func (pm *PortfolioManager) RestorePosition(position model.Position) error {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if _, exists := pm.users[position.UserID]; !exists {
		return fmt.Errorf("%w: %d", ErrUnknownUser, position.UserID)
	}
	position.ReservedQuantity, position.UnrealizedPnLCents = 0, 0
	pm.positions[position.UserID][position.Symbol] = &position
	return nil
}

func (pm *PortfolioManager) RestoreLastPrice(symbol string, priceCents int64) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	pm.lastPrices[symbol] = priceCents
}

// RestoreReservation menghitung ulang kuncian sebuah order aktif: sisa lembarnya,
// pada batas harga yang tersimpan.
func (pm *PortfolioManager) RestoreReservation(order model.Order) error {
	r := reservation{userID: order.UserID, symbol: order.Symbol, side: order.Side,
		quantity: order.Quantity - order.FilledQuantity}
	if order.Side == model.SideBuy {
		r.unitCents = order.LimitCents
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if _, exists := pm.users[order.UserID]; !exists {
		return fmt.Errorf("%w: %d", ErrUnknownUser, order.UserID)
	}
	if _, exists := pm.reservations[order.ID]; exists || r.quantity <= 0 || (r.side == model.SideBuy && r.unitCents <= 0) {
		return fmt.Errorf("%w: order %s tidak bisa dikunci ulang", ErrReservation, order.ID)
	}
	if err := pm.available(r, reservation{}); err != nil {
		return fmt.Errorf("order %s: %w", order.ID, err)
	}
	pm.lock(&r, r.quantity)
	pm.reservations[order.ID] = &r
	return nil
}
