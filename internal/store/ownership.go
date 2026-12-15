package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

func (s *Store) checkOwner(ctx context.Context, callerID, accNo int64) error {
	var one int
	err := s.pool.QueryRow(ctx,
		"SELECT 1 from accounts WHERE acc_no = $1 AND user_id = $2 ", accNo, callerID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAccountNotFound
	}
	return err
}
