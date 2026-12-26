package store

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Run with -benchtime=1000x so every strategy receives the same request count.
func BenchmarkTransfers(b *testing.B) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		b.Skip("set DATABASE_URL to a test database")
	}
	for _, workload := range []string{"controlled", "realistic"} {
		for _, n := range []int{5, 100, 1000} {
			for _, strategy := range []Strategy{StrategyAtomic, StrategyPessimistic, StrategyOptimistic, StrategySerializable} {
				b.Run(fmt.Sprintf("%s/%d/%s", workload, n, strategy), func(b *testing.B) {
					benchmarkTransfers(b, url, workload, n, strategy)
				})
			}
		}
	}
}

// Count transaction starts per request without changing production code.
type attemptTracer struct{}
type attemptKey struct{}

func (attemptTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(q.SQL, "begin") {
		if n, ok := ctx.Value(attemptKey{}).(*int); ok {
			(*n)++
		}
	}
	return ctx
}

func (attemptTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func benchmarkPool(b *testing.B, url string) *pgxpool.Pool {
	ctx := b.Context()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		b.Fatal(err)
	}
	schema := fmt.Sprintf("ledger_bench_%d_%d", os.Getpid(), time.Now().UnixNano())
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.ConnConfig.Tracer = attemptTracer{}
	cfg.MaxConns = 16
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	if _, err = pool.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := pool.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			b.Error(err)
		}
	})
	files, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(files) == 0 {
		b.Fatalf("finding migrations: %v", err)
	}
	for _, file := range files {
		sql, err := os.ReadFile(file)
		if err != nil {
			b.Fatal(err)
		}
		if _, err = pool.Exec(ctx, string(sql)); err != nil {
			b.Fatalf("%s: %v", file, err)
		}
	}
	// Hold every connection until the pool is warm, then release them together.
	var wg sync.WaitGroup
	ready := make(chan struct{})
	var acquired sync.WaitGroup
	for range cfg.MaxConns {
		acquired.Add(1)
		wg.Go(func() {
			conn, err := pool.Acquire(ctx)
			acquired.Done()
			if err != nil {
				b.Error(err)
				return
			}
			<-ready
			conn.Release()
		})
	}
	acquired.Wait()
	close(ready)
	wg.Wait()
	if b.Failed() {
		b.FailNow()
	}
	return pool
}

type benchAccount struct{ owner, number int64 }

func seedAccounts(b *testing.B, pool *pgxpool.Pool, n int, balance int64) []benchAccount {
	// Bulk seed balanced deposits in a fresh schema. User and journal identity
	// sequences both start at one and have no previous rows.
	sql := fmt.Sprintf(`
		INSERT INTO users(email, holder_name)
			SELECT i || '@bench.local', 'Bench' FROM generate_series(1, %d) i;
		INSERT INTO accounts(user_id, acc_type, currency, balance)
			SELECT user_id, 'user', 'INR', %d FROM users;
		INSERT INTO journal_entries(type_of_transaction)
			SELECT 'deposit' FROM users;
		INSERT INTO postings(journal_id, acc_no, amount)
			SELECT user_id, acc_no, balance FROM accounts WHERE acc_type = 'user';
		INSERT INTO postings(journal_id, acc_no, amount)
			SELECT j_id, acc_no, -%d FROM journal_entries CROSS JOIN accounts
			WHERE acc_type = 'system' AND currency = 'INR';
		UPDATE accounts SET balance = -%d WHERE acc_type = 'system' AND currency = 'INR';
		ANALYZE accounts;`, n, balance, balance, int64(n)*balance)
	if _, err := pool.Exec(b.Context(), sql); err != nil {
		b.Fatal(err)
	}
	rows, err := pool.Query(b.Context(), "SELECT user_id,acc_no FROM accounts WHERE acc_type='user' ORDER BY acc_no")
	if err != nil {
		b.Fatal(err)
	}
	accounts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (benchAccount, error) {
		var account benchAccount
		err := row.Scan(&account.owner, &account.number)
		return account, err
	})
	if err != nil || len(accounts) != n {
		b.Fatalf("seeded %d accounts: %v", len(accounts), err)
	}
	return accounts
}

func benchmarkTransfers(b *testing.B, url, workload string, n int, strategy Strategy) {
	b.StopTimer()
	pool := benchmarkPool(b, url)
	st := New(pool)
	st.SetStrategy(strategy)
	balance := int64(100000)
	if workload == "controlled" {
		balance = 1000000 + int64(b.N)*100
	}
	accounts := seedAccounts(b, pool, n, balance)

	// Generate the same account pairs for both workloads, regardless of scheduling.
	type request struct {
		from, to benchAccount
		amount   int64
		key      string
		ctx      context.Context
		attempts int
		elapsed  time.Duration
		err      error
		replay   bool
	}
	requests := make([]request, b.N)
	rng := rand.New(rand.NewSource(42))
	for i := range requests {
		r := &requests[i]
		f, t := rng.Intn(n), rng.Intn(n-1)
		if t >= f {
			t++
		}
		r.from, r.to = accounts[f], accounts[t]
		r.amount = int64(rng.Intn(50000) + 1)
		if workload == "controlled" {
			r.amount = 100
		}
		r.key = strconv.Itoa(i)
		r.ctx = context.WithValue(b.Context(), attemptKey{}, &r.attempts)
	}

	var next atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range min(50, b.N) {
		wg.Go(func() {
			<-start
			for {
				i := next.Add(1) - 1
				if i >= int64(len(requests)) {
					return
				}
				r := &requests[i]
				began := time.Now()
				_, r.replay, r.err = st.Transfer(r.ctx, r.from.owner, r.key, r.from.number, r.to.number, r.amount)
				r.elapsed = time.Since(began)
			}
		})
	}
	b.ResetTimer()
	b.StartTimer()
	close(start)
	wg.Wait()
	b.StopTimer()
	elapsed := b.Elapsed()

	var ok, rejected, failed, retried, retries int
	var total time.Duration
	durations := make([]time.Duration, b.N)
	for i, r := range requests {
		if r.replay || r.attempts == 0 {
			b.Fatalf("request %d: replay=%t attempts=%d err=%v", i, r.replay, r.attempts, r.err)
		}
		switch {
		case r.err == nil:
			ok++
		case errors.Is(r.err, ErrInsufficientFunds):
			rejected++
		case errors.Is(r.err, ErrVersionConflict), isSerializationFailure(r.err):
			failed++
		default:
			b.Fatal(r.err)
		}
		if r.attempts > 1 {
			retried++
			retries += r.attempts - 1
		}
		durations[i] = r.elapsed
		total += r.elapsed
	}
	if workload == "controlled" && rejected > 0 {
		b.Fatal("unexpected rejection in controlled workload")
	}
	verifyBenchmarkLedger(b, pool, int64(n)*balance, ok)
	slices.Sort(durations)
	b.ReportMetric(float64(ok)/elapsed.Seconds(), "transfers/s")
	b.ReportMetric(float64(ok), "committed")
	b.ReportMetric(float64(rejected), "rejected")
	b.ReportMetric(float64(failed), "failed")
	b.ReportMetric(float64(retries), "retries")
	b.ReportMetric(100*float64(retried)/float64(b.N), "retry-%")
	b.ReportMetric(100*float64(failed)/float64(b.N), "failure-%")
	b.ReportMetric(float64(total)/1e6/float64(b.N), "mean-ms")
	for _, p := range []int{95, 99} {
		b.ReportMetric(float64(durations[(b.N*p-1)/100])/1e6, fmt.Sprintf("p%d-ms", p))
	}
}

func verifyBenchmarkLedger(b *testing.B, pool *pgxpool.Pool, wantBalance int64, committed int) {
	var valid bool
	err := pool.QueryRow(b.Context(), `
		SELECT (SELECT sum(balance) FROM accounts WHERE acc_type = 'user') = $1::bigint
		AND (SELECT count(*) FROM journal_entries WHERE type_of_transaction = 'transfer') = $2
		AND NOT EXISTS (
			SELECT 1 FROM accounts a
			LEFT JOIN (SELECT acc_no, sum(amount) AS net FROM postings GROUP BY acc_no) p USING(acc_no)
			WHERE a.balance <> coalesce(p.net, 0) OR (a.acc_type = 'user' AND a.balance < 0))
		AND NOT EXISTS (
			SELECT 1 FROM journal_entries j LEFT JOIN postings p ON p.journal_id = j.j_id
			GROUP BY j.j_id HAVING count(p.p_id) <> 2 OR sum(p.amount) <> 0)`, wantBalance, committed).Scan(&valid)
	if err != nil {
		b.Fatal(err)
	}
	if !valid {
		b.Fatal("benchmark ledger failed reconciliation")
	}
}
