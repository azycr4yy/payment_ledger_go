package store

import (
	"context"
	"math/rand"
	"time"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrInvalidAmount     = errors.New("amount must be positive")
	ErrSameAccount       = errors.New("cannot transfer to the same account")
	ErrAccountNotFound   = errors.New("account not found")
	ErrCurrencyMismatch  = errors.New("accounts have different currencies")
	ErrInsufficientFunds = errors.New("insufficient funds")
	ErrSystemAccount     = errors.New("system accounts cannot be used here")
	ErrKeyReused         = errors.New("idempotency key was already used for a different request")
	ErrVersionConflict   = errors.New("version conflict")
)

// Transfer moves money from one of the caller's accounts to any user account.
func (s *Store) Transfer(ctx context.Context, callerID int64, idemKey string, from, to, amount int64) (int64, bool, error) {
	if err := s.checkOwner(ctx, callerID, from); err != nil {
		return 0, false, err
	}

	var systemCount int
	err := s.pool.QueryRow(ctx,
		"SELECT count(*) FROM accounts WHERE acc_no IN ($1, $2) AND acc_type = 'system'",
		from, to).Scan(&systemCount)
	if err != nil {
		return 0, false, err
	}
	if systemCount > 0 {
		return 0, false, ErrSystemAccount
	}
	return s.postEntry(ctx, callerID, idemKey, "transfer", from, to, amount)
}

// Deposit brings money in from outside into one of the caller's accounts.
func (s *Store) Deposit(ctx context.Context, callerID int64, idemKey string, accNo, amount int64) (int64, bool, error) {
	if err := s.checkOwner(ctx, callerID, accNo); err != nil {
		return 0, false, err
	}
	var accType, currency string
	err := s.pool.QueryRow(ctx,
		"SELECT acc_type, currency FROM accounts WHERE acc_no = $1", accNo).Scan(&accType, &currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, ErrAccountNotFound
	} else if err != nil {
		return 0, false, err
	}
	if accType != "user" {
		return 0, false, ErrSystemAccount
	}

	var systemAcc int64
	err = s.pool.QueryRow(ctx,
		"SELECT acc_no FROM accounts WHERE acc_type = 'system' AND currency = $1", currency).Scan(&systemAcc)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, fmt.Errorf("no system account for currency %s", currency)
	} else if err != nil {
		return 0, false, err
	}
	return s.postEntry(ctx, callerID, idemKey, "deposit", systemAcc, accNo, amount)
}

// postEntry records one journal entry moving amount from one account to
// another, in a single DB transaction. It returns the journal id and
// whether this was a replay of an earlier request with the same key.
func (s *Store) postEntry(ctx context.Context, callerID int64, idemKey, entryType string, from, to, amount int64) (int64, bool, error) {
	const maxAttempts = 10
	for attempt := 1; ; attempt++ {
		jid, replay, err := s.postEntryOnce(ctx, callerID, idemKey, entryType, from, to, amount)
		retry := errors.Is(err, ErrVersionConflict) ||
			(s.strategy == StrategySerializable && isSerializationFailure(err))
		if !retry || attempt == maxAttempts {
			return jid, replay, err
		}
		delay := min(10*(1<<(attempt-1)), 500)
		wait := rand.Intn(delay)
		time.Sleep(time.Duration(wait) * time.Millisecond)
	}
}

// PostgreSQL can report a serialization failure during a statement or at commit.
func isSerializationFailure(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "40001"
}

func (s *Store) postEntryOnce(ctx context.Context, callerID int64, idemKey, entryType string, from, to, amount int64) (int64, bool, error) {
	if amount <= 0 {
		return 0, false, ErrInvalidAmount
	}
	if from == to {
		return 0, false, ErrSameAccount
	}

	var opts pgx.TxOptions
	if s.strategy == StrategySerializable {
		opts.IsoLevel = pgx.Serializable
	}
	tx, err := s.pool.BeginTx(ctx, opts)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback(ctx)

	var journalID int64

	_, err = tx.Exec(ctx,
		"INSERT INTO idempotency_keys(user_id,key,entry_type,from_acc,to_acc,amount) VALUES($1,$2,$3,$4,$5,$6)",
		callerID, idemKey, entryType, from, to, amount)
	if isUniqueViolation(err) {
		journalID, err := s.replay(ctx, callerID, idemKey, entryType, from, to, amount)
		return journalID, true, err
	} else if err != nil {
		return 0, false, err
	}

	var fromCur, toCur string
	err = tx.QueryRow(ctx, "SELECT currency FROM accounts WHERE acc_no = $1", from).Scan(&fromCur)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, ErrAccountNotFound
	} else if err != nil {
		return 0, false, err
	}
	err = tx.QueryRow(ctx, "SELECT currency FROM accounts WHERE acc_no = $1", to).Scan(&toCur)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, ErrAccountNotFound
	} else if err != nil {
		return 0, false, err
	}
	if fromCur != toCur {
		return 0, false, ErrCurrencyMismatch
	}

	if err = s.applyBalances(ctx, tx, from, to, amount); err != nil {
		return 0, false, err
	}

	err = tx.QueryRow(ctx,
		"INSERT INTO journal_entries (type_of_transaction) VALUES ($1) RETURNING j_id", entryType).Scan(&journalID)
	if err != nil {
		return 0, false, err
	}

	const insertPosting = "INSERT INTO postings (journal_id, acc_no, amount) VALUES ($1, $2, $3)"
	if _, err = tx.Exec(ctx, insertPosting, journalID, from, -amount); err != nil {
		return 0, false, err
	}
	if _, err = tx.Exec(ctx, insertPosting, journalID, to, amount); err != nil {
		return 0, false, err
	}

	if _, err = tx.Exec(ctx, "UPDATE idempotency_keys SET journal_id = $1 WHERE user_id = $2 AND key = $3",
		journalID, callerID, idemKey); err != nil {
		return 0, false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, false, err
	}
	return journalID, false, nil
}

func mapCheckViolation(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23514" {
		return ErrInsufficientFunds
	}
	return err
}

func (s *Store) replay(ctx context.Context, callerID int64, idemKey, entryType string, from, to, amount int64) (int64, error) {
	var savedType string
	var savedFrom, savedTo, savedAmount, journalID int64
	err := s.pool.QueryRow(ctx,
		"SELECT entry_type, from_acc, to_acc, amount, journal_id FROM idempotency_keys WHERE user_id = $1 AND key = $2",
		callerID, idemKey).
		Scan(&savedType, &savedFrom, &savedTo, &savedAmount, &journalID)
	if err != nil {
		return 0, err
	}
	if savedType != entryType || savedFrom != from || savedTo != to || savedAmount != amount {
		return 0, ErrKeyReused
	}
	return journalID, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
