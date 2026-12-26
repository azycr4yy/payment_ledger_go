package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// applyBalances takes `amount` from one account and gives it to the other,
// inside the transaction tx, using the Store's locking strategy.
func (s *Store) applyBalances(ctx context.Context, tx pgx.Tx, from, to, amount int64) error {
	switch s.strategy {
	case StrategyPessimistic:
		return applyPessimistic(ctx, tx, from, to, amount)
	case StrategyAtomic, StrategySerializable:
		return applyAtomic(ctx, tx, from, to, amount)
	case StrategyOptimistic:
		return applyOptimistic(ctx, tx, from, to, amount)
	}
	return errors.New(s.strategy.String() + " strategy is not written yet")
}

// lockOrder puts the lower account number first, with the balance change
// for each account. Every strategy locks rows in this order, so two
// transfers between the same accounts can never deadlock.
func lockOrder(from, to, amount int64) (firstAcc, firstDelta, secondAcc, secondDelta int64) {
	firstAcc, firstDelta = from, -amount
	secondAcc, secondDelta = to, amount
	if secondAcc < firstAcc {
		firstAcc, firstDelta, secondAcc, secondDelta = to, amount, from, -amount
	}
	return firstAcc, firstDelta, secondAcc, secondDelta
}

// applyAtomic: Postgres does the arithmetic and the CHECK constraint
// refuses an overdraft. No balance is ever read into Go.
func applyAtomic(ctx context.Context, tx pgx.Tx, from, to, amount int64) error {
	firstAcc, firstDelta, secondAcc, secondDelta := lockOrder(from, to, amount)
	const updateBalance = "UPDATE accounts SET balance = balance + $1 WHERE acc_no = $2"
	if _, err := tx.Exec(ctx, updateBalance, firstDelta, firstAcc); err != nil {
		return mapCheckViolation(err)
	}
	if _, err := tx.Exec(ctx, updateBalance, secondDelta, secondAcc); err != nil {
		return mapCheckViolation(err)
	}
	return nil
}

func applyPessimistic(ctx context.Context, tx pgx.Tx, from, to, amount int64) error {
	firstAcc, _, secondAcc, _ := lockOrder(from, to, amount)

	type row struct {
		balance int64
		accType string
	}

	rows := map[int64]row{}

	for _, acc := range []int64{firstAcc, secondAcc} {
		var r row

		err := tx.QueryRow(ctx, `
			SELECT balance, acc_type
			FROM accounts
			WHERE acc_no = $1
			FOR UPDATE
		`, acc).Scan(&r.balance, &r.accType)

		if err != nil {
			return err
		}

		rows[acc] = r
	}

	// 2. Decide in Go.
	if rows[from].accType == "user" && rows[from].balance < amount {
		return ErrInsufficientFunds
	}

	// 3. Write the new balances.
	const setBalance = "UPDATE accounts SET balance = $1 WHERE acc_no = $2"
	if _, err := tx.Exec(ctx, setBalance, rows[from].balance-amount, from); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, setBalance, rows[to].balance+amount, to); err != nil {
		return err
	}
	return nil
}

func applyOptimistic(ctx context.Context, tx pgx.Tx, from, to, amount int64) error {
	firstAcc, firstDelta, secondAcc, secondDelta := lockOrder(from, to, amount)
	type row struct {
		balance int64
		accType string
		version int64
	}
	rows := map[int64]row{}
	for _, acc := range []int64{firstAcc, secondAcc} {
		var r row
		err := tx.QueryRow(ctx, `
			SELECT balance, acc_type , version
			FROM accounts
			WHERE acc_no = $1
		`, acc).Scan(&r.balance, &r.accType, &r.version)
		if err != nil {
			return err
		}
		rows[acc] = r
	}
	if rows[from].accType == "user" && rows[from].balance < amount {
		return ErrInsufficientFunds
	}
	const updateBalance = `
    UPDATE accounts
    SET balance = balance + $1,
        version = version + 1
    WHERE acc_no = $2
    AND version = $3`
	result, err := tx.Exec(ctx, updateBalance, firstDelta, firstAcc, rows[firstAcc].version)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrVersionConflict
	}
	result, err = tx.Exec(ctx, updateBalance, secondDelta, secondAcc, rows[secondAcc].version)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrVersionConflict
	}
	return nil
}
