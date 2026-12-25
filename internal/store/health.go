package store

import (
	"context"
	"errors"
)

// CheckWrite membuktikan database bisa ditulisi, bukan hanya dibaca.
func (s *Store) CheckWrite(ctx context.Context) error {
	tag, err := s.pool.Exec(ctx, `UPDATE health SET checked_at = now()`)
	if err == nil && tag.RowsAffected() != 1 {
		err = errors.New("baris health tidak ada")
	}
	return err
}
