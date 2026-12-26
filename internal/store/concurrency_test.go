package store

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestConcurrentTransfers(t *testing.T) {
	ctx := context.Background()

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL EMPTY")
	}

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	defer pool.Close()

	// Run the whole test once per locking strategy, each on fresh accounts.
	for _, strategy := range []Strategy{
		StrategyAtomic,
		StrategyPessimistic,
		StrategyOptimistic,
		StrategySerializable,
	} {
		t.Run(strategy.String(), func(t *testing.T) {
			// 3. Create 5 users, each with one INR account holding ₹1,000.
			//    Keep two slices: owners[i] = user ID, accounts[i] = acc_no.
			st := New(pool)
			st.SetStrategy(strategy)
			run := time.Now().UnixNano() // makes emails unique on every run
			var owners, accounts []int64
			for i := 0; i < 5; i++ {
				email := fmt.Sprintf("conc-%d-%d@test.local", run, i)
				userID, _, err := st.CreateUser(ctx, email, fmt.Sprintf("User %d", i))
				if err != nil {
					t.Fatalf("create user %d: %v", i, err)
				}

				accNo, err := st.CreateAccount(ctx, userID, "INR")
				if err != nil {
					t.Fatalf("create account for user %d: %v", i, err)
				}

				if _, _, err := st.Deposit(ctx, userID, fmt.Sprintf("seed-%d", i), accNo, 100000); err != nil {
					t.Fatalf("deposit into account %d: %v", accNo, err)
				}

				owners = append(owners, userID)
				accounts = append(accounts, accNo)
			}
			t.Logf("set up accounts %v owned by users %v", accounts, owners)

			n := 1000
			// CI checks opposite directions on one pair without depending on
			// how many retries a saturated database can complete.
			if testing.Short() && (strategy == StrategyOptimistic || strategy == StrategySerializable) {
				n = 2
			}
			var wg sync.WaitGroup
			var mu sync.Mutex
			var succeeded, insufficient int
			var unexpected []error

			for i := 0; i < n; i++ {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					f := rand.Intn(5)
					to := rand.Intn(5)
					for to == f {
						to = rand.Intn(5)
					}
					amount := int64(rand.Intn(50000) + 1)
					if n == 2 {
						f, to, amount = i, 1-i, 100
					}
					_, _, err := st.Transfer(ctx, owners[f], fmt.Sprintf("conc-%d", i), accounts[f], accounts[to], amount)
					mu.Lock()
					defer mu.Unlock()
					switch {
					case err == nil:
						succeeded++
					case errors.Is(err, ErrInsufficientFunds):
						insufficient++
					default:
						unexpected = append(unexpected, err)
					}
				}(i)
			}
			wg.Wait()
			if succeeded+insufficient != n || succeeded == 0 || (n == 2 && succeeded != n) {
				t.Errorf("outcomes for %d transfers: %d succeeded, %d rejected", n, succeeded, insufficient)
			}
			var userTotal, journals int64
			err := pool.QueryRow(ctx, `
				SELECT (SELECT sum(balance) FROM accounts WHERE acc_no = ANY($1)),
				       (SELECT count(*) FROM idempotency_keys
				        WHERE user_id = ANY($2) AND entry_type = 'transfer' AND journal_id IS NOT NULL)`,
				accounts, owners).Scan(&userTotal, &journals)
			if err != nil {
				t.Fatal(err)
			}
			if userTotal != 500000 || journals != int64(succeeded) {
				t.Errorf("user funds=%d, recorded transfers=%d, want 500000 and %d", userTotal, journals, succeeded)
			}
			if len(unexpected) > 0 {
				conflicts, serializationFailures := 0, 0
				for _, err := range unexpected {
					if errors.Is(err, ErrVersionConflict) {
						conflicts++
					} else if isSerializationFailure(err) {
						serializationFailures++
					}
				}
				t.Errorf("got %d unexpected errors (%d version conflicts, %d serialization failures), first error: %v",
					len(unexpected), conflicts, serializationFailures, unexpected[0])
			}
			var total int64
			err = pool.QueryRow(ctx, `SELECT SUM(amount)::bigint FROM postings`).Scan(&total)
			if err != nil {
				t.Fatalf("sum postings: %v", err)
			}
			if total != 0 {
				t.Errorf("postings sum to %d, want 0", total)
			}
			t.Logf("succeeded=%d insufficient=%d unexpected=%d", succeeded, insufficient, len(unexpected))

			var mismatched int64
			err = pool.QueryRow(ctx,
				`SELECT count(*) FROM accounts a
			WHERE a.balance <> (SELECT COALESCE(sum(p.amount), 0)::bigint
	                    FROM postings p
	                    WHERE p.acc_no = a.acc_no)`).Scan(&mismatched)
			if err != nil {
				t.Fatalf("check balances: %v", err)
			}

			var belowzero int64
			err = pool.QueryRow(ctx,
				`SELECT count(*) FROM accounts WHERE acc_type = 'user' AND balance < 0`).Scan(&belowzero)
			if err != nil {
				t.Fatalf("check below zero balances: %v", err)
			}
			if belowzero > 0 {
				t.Errorf("%d accounts' balance goes below zero", belowzero)
			}
			if mismatched > 0 {
				t.Errorf("%d accounts' balance doesn't match their postings", mismatched)
			}
		})
	}
}
