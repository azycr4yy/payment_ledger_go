package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrInvalidAmount     = errors.New("amount must be positive")
	ErrSameAccount       = errors.New("cannot transfer to the same account")
	ErrAccountNotFound   = errors.New("account not found")
	ErrCurrencyMismatch  = errors.New("accounts have different currencies")
	ErrInsufficientFunds = errors.New("insufficient funds")
)

func (s *Store) Transfer(ctx context.Context, from, to, amount int64) (int64, error) {
	
	if amount <= 0 {
		return 0, ErrInvalidAmount
	}
	if from == to {
		return 0, ErrSameAccount
	}
	
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	var fromCur, toCur string
	err = tx.QueryRow(ctx, "SELECT currency FROM accounts WHERE acc_no = $1", from).Scan(&fromCur)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrAccountNotFound
	} else if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, "SELECT currency FROM accounts WHERE acc_no = $1", to).Scan(&toCur)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrAccountNotFound
	} else if err != nil {
		return 0, err
	}
	if fromCur != toCur {
		return 0, ErrCurrencyMismatch
	}

	var journalID int64
	err = tx.QueryRow(ctx,
		"INSERT INTO journal_entries (type_of_transaction) VALUES ('transfer') RETURNING j_id").Scan(&journalID)
	if err != nil {
		return 0, err
	}

	const insertPosting = "INSERT INTO postings (journal_id, acc_no, amount) VALUES ($1, $2, $3)"
	if _, err = tx.Exec(ctx, insertPosting, journalID, from, -amount); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, insertPosting, journalID, to, amount); err != nil {
		return 0, err
	}

	const updateBalance = "UPDATE accounts SET balance = balance + $1 WHERE acc_no = $2"
	if _, err = tx.Exec(ctx, updateBalance, -amount, from); err != nil {
		return 0, mapCheckViolation(err)
	}
	if _, err = tx.Exec(ctx, updateBalance, amount, to); err != nil {
		return 0, mapCheckViolation(err)
	}

	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return journalID, nil
}

func mapCheckViolation(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" {
		return ErrInsufficientFunds
	}
	return err
}
