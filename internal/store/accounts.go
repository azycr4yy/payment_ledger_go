package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrEmailTaken      = errors.New("email already registered")
	ErrUserNotFound    = errors.New("user not found")
	ErrUnknownCurrency = errors.New("unknown currency")
)

// Account is one row of the accounts table.
type Account struct {
	AccNo    int64  `json:"acc_no"`
	UserID   *int64 `json:"user_id"` // nil for system accounts
	Type     string `json:"acc_type"`
	Currency string `json:"currency"`
	Balance  int64  `json:"balance"` // minor units, e.g. paise
}

// CreateUser signs up a user. The email is lowercased first, matching the
// users table's CHECK (email = lower(email)).
func (s *Store) CreateUser(ctx context.Context, email, name string) (int64, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	var userID int64
	err := s.pool.QueryRow(ctx,
		"INSERT INTO users (email, holder_name) VALUES ($1, $2) RETURNING user_id",
		email, name).Scan(&userID)

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		return 0, ErrEmailTaken
	}
	return userID, err
}

// CreateAccount opens a user account with a zero balance in one currency.
func (s *Store) CreateAccount(ctx context.Context, userID int64, currency string) (int64, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))

	var accNo int64
	err := s.pool.QueryRow(ctx,
		"INSERT INTO accounts (user_id, acc_type, currency, balance) VALUES ($1, 'user', $2, 0) RETURNING acc_no",
		userID, currency).Scan(&accNo)

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign_key_violation
		switch pgErr.ConstraintName {
		case "accounts_user_id_fkey":
			return 0, ErrUserNotFound
		case "accounts_currency_fkey":
			return 0, ErrUnknownCurrency
		}
	}
	return accNo, err
}

// GetAccount returns one account's details and current balance.
func (s *Store) GetAccount(ctx context.Context, accNo int64) (Account, error) {
	var a Account
	err := s.pool.QueryRow(ctx,
		"SELECT acc_no, user_id, acc_type, currency, balance FROM accounts WHERE acc_no = $1",
		accNo).Scan(&a.AccNo, &a.UserID, &a.Type, &a.Currency, &a.Balance)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAccountNotFound
	}
	return a, err
}
