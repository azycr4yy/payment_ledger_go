# Payments ledger

[![Ledger CI](https://github.com/azycr4yy/payment_ledger_go/actions/workflows/ci.yml/badge.svg)](https://github.com/azycr4yy/payment_ledger_go/actions/workflows/ci.yml)
[API reference](docs/api.md) · [OpenAPI](docs/openapi.yaml) · [Benchmark report](docs/benchmarks.md) · [Database schema](docs/schema.svg)

A Go and PostgreSQL wallet API that records deposits and same-currency transfers as double-entry journal entries. It compares four ways of handling concurrent payments against the same ledger.

**What happens if a transfer commits and the client times out?** The client sends the same request with the same idempotency key. The API returns the original journal ID without moving the money again.

## How a transfer works

```mermaid
flowchart TD
    C["Client"] --> H["Go HTTP API · net/http"]
    H --> A["Verify bearer key and source ownership"]
    A --> S["Transfer service · pgx"]
    subgraph DB["PostgreSQL transaction"]
      K["Claim user + idempotency key"] --> V["Check currencies and update balances"]
      V --> J["Write journal entry and two postings"]
      J --> I["Save journal ID on the key"]
      I --> D["Commit"]
    end
    S --> K
    K -->|Existing key| R["Compare with saved request"]
    R -->|Match| OK["201 · original journal ID"]
    R -->|Different payment| E["422 · key reused"]
    D --> NEW["201 · new journal ID"]
```

A ₹25 transfer records **−2,500 paise** on the sender and **+2,500 paise** on the recipient under one journal ID. A deposit uses the currency's system account as the debit side. PostgreSQL enforces nonnegative user balances. Each write updates the cached balances and postings together. Tests reconcile them after concurrent transfers.

The [store](internal/store/transfer.go) updates accounts in ascending account-number order even when the money flows in the other direction. This keeps opposing transfers from acquiring the same two rows in opposite orders. Failed transactions roll back the balance changes, postings and idempotency claim together.

## Run locally

Install Go as specified in [go.mod](go.mod), Docker Compose and the [golang-migrate CLI](https://github.com/golang-migrate/migrate) with PostgreSQL support. From the repository root in PowerShell, run

```powershell
docker compose up -d --wait postgres
$env:DATABASE_URL = 'postgres://ledger:ledger@127.0.0.1:5434/ledger?sslmode=disable'
migrate -path migrations -database $env:DATABASE_URL up
go run ./cmd/api
```

For Bash, use `export DATABASE_URL='postgres://ledger:ledger@127.0.0.1:5434/ledger?sslmode=disable'` in place of the PowerShell assignment. The API uses port 8081 unless you set `PORT`. In a second terminal, check `curl -i http://localhost:8081/healthz` and follow the [payment walkthrough](docs/api.md#try-a-transfer).

This is a local demonstration. Registration is public and users can simulate deposits into their own accounts. There is no external settlement, currency conversion or verification of incoming funds. Keep the development database credentials local.

## Concurrency results

Median **committed transfers per second** across three local runs per cell. Each run used 1,000 fixed ₹1 requests, 50 workers and 16 database connections. Accounts had sufficient funds for every request.

| Strategy | 5 accounts | 100 accounts | 1,000 accounts |
|---|---:|---:|---:|
| Atomic SQL updates | 179 | 803 | 874 |
| Pessimistic row locks | 148 | 717 | 804 |
| Optimistic version checks | 108 | 588 | 792 |
| Serializable transactions | 70 | 320 | 536 |

The API defaults to atomic updates. With five accounts, optimistic and serializable exhausted their ten-attempt budgets on 389 and 826 of 3,000 controlled requests respectively. All runs passed ledger reconciliation. The [72,000-request study](docs/benchmarks.md) also includes variable amounts, insufficient-funds rejections, retry rates, P95 and P99 latency. These measurements cover the store and database on one machine.

## Tests

Run `go test ./...` with `DATABASE_URL` unset for database-free checks. The database tests create persistent test users and payments. Use a separate test database. For a fresh Compose installation, run the following once from PowerShell to create and migrate it.

```powershell
docker compose exec -T postgres createdb -U ledger ledger_test
$env:DATABASE_URL = 'postgres://ledger:ledger@127.0.0.1:5434/ledger_test?sslmode=disable'
migrate -path migrations -database $env:DATABASE_URL up
go test -race -short -count=1 ./...
```

[CI](.github/workflows/ci.yml) builds and vets the code, checks the migrations up, down and up again on an empty PostgreSQL 18 database, then runs the race detector with the API and concurrency tests. Short mode runs 1,000 transfers each for atomic and pessimistic locking and a pair of opposing transfers each for optimistic and serializable.

For the full stress test, run `go test ./internal/store -run '^TestConcurrentTransfers$' -count=1 -v` with the test database configured. It sends 1,000 concurrent requests per strategy and reports exhausted retries as failures. Under heavy contention the retry-based strategies can fail this stricter test even when all balances reconcile.
