package store

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool     *pgxpool.Pool
	strategy Strategy
}

// Strategy chooses how a transfer keeps balances safe when many transfers
// run at the same time. See strategies.go.
type Strategy int

const (
	StrategyAtomic       Strategy = iota // UPDATE balance = balance + x; the CHECK decides (default)
	StrategyPessimistic                  // SELECT ... FOR UPDATE, decide in Go, then write
	StrategyOptimistic                   // version column; retry if someone changed the row
	StrategySerializable                 // SERIALIZABLE transaction; retry if Postgres aborts it
)

func (s Strategy) String() string {
	switch s {
	case StrategyAtomic:
		return "atomic"
	case StrategyPessimistic:
		return "pessimistic"
	case StrategyOptimistic:
		return "optimistic"
	case StrategySerializable:
		return "serializable"
	}
	return "unknown"
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// SetStrategy switches the locking strategy used by transfers and deposits.
func (s *Store) SetStrategy(st Strategy) {
	s.strategy = st
}

func (s *Store) Ping(ctx context.Context) error {
	err := s.pool.Ping(ctx)
	return err
}
