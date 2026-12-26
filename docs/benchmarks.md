# Transfer benchmarks

**Keep atomic updates as the default for this ledger.** With 50 workers and five funded accounts, atomic updates committed 179 transfers per second. Pessimistic locking committed 148, optimistic version checks 108, and serializable transactions 70. All four strategies preserved the ledger invariants.

![Committed transfers per second at each account count](benchmark-throughput.svg)

## What changes as contention falls?

- **Five accounts.** In the controlled workload, 389 of 3,000 optimistic requests and 826 of 3,000 serializable requests exhausted ten attempts. Both had P95 latency above 1.4 seconds. Every atomic and pessimistic transfer committed.
- **100 accounts.** Optimistic locking committed every controlled transfer, but 27.2% of requests needed at least one retry in the median run. Those retries still cost time.
- **1,000 accounts.** Optimistic retries fell to 2.6% and throughput reached 792 transfers per second, close to pessimistic locking at 804. Atomic reached 874. Serializable still retried 51.1% of requests in the median run. The benchmark counts retries without diagnosing the specific SQL dependency behind each one.

These results cover a two-account transfer with an overdraft constraint. A rule such as a daily limit across several accounts would need its own concurrency design and tests.

## Why rejections matter

With five accounts and variable amounts, pessimistic locking committed 2,473 requests across three runs, compared with 2,327 for atomic. Atomic finished the workload faster and delivered more committed transfers per second. Neither had a technical failure. The different order of debits and credits changes which accounts have funds when a transfer arrives.

Across both workloads, atomic had the highest median committed throughput in all six scenarios. Some ranges overlap. Serializable varied especially widely at 100 accounts with variable amounts, from 70.3 to 373.4 transfers per second. All runs are included.

The tables show median rates and latencies, with total outcomes across three runs. Retried requests can eventually commit, be rejected or fail.

## Controlled transfers

| Accounts | Strategy | Transfers/s (range) | Mean ms | P95 ms | P99 ms | Retried | Committed | Rejected | Failed |
|--:|:--|--:|--:|--:|--:|--:|--:|--:|--:|
| 5 | atomic | 179.2 (171–180.8) | 270.5 | 542.9 | 770.5 | 0% | 3,000 | 0 | 0 |
| 5 | pessimistic | 148.2 (147.4–149) | 326.3 | 652.9 | 718.5 | 0% | 3,000 | 0 | 0 |
| 5 | optimistic | 108.0 (106.5–109.5) | 372.8 | 1,407 | 1,662 | 79.8% | 2,611 | 0 | 389 |
| 5 | serializable | 70.3 (69.9–71.4) | 484.1 | 1,434 | 1,638 | 71.1% | 2,174 | 0 | 826 |
| 100 | atomic | 802.5 (797–803.9) | 60.5 | 76.4 | 84.6 | 0% | 3,000 | 0 | 0 |
| 100 | pessimistic | 716.7 (715.3–729.7) | 67.9 | 83.8 | 91.5 | 0% | 3,000 | 0 | 0 |
| 100 | optimistic | 587.8 (578.9–615.7) | 77.7 | 140.1 | 217.8 | 27.2% | 3,000 | 0 | 0 |
| 100 | serializable | 319.6 (182.8–359.3) | 131 | 592.3 | 1,330 | 65.1% | 2,875 | 0 | 125 |
| 1,000 | atomic | 873.6 (814.6–902.2) | 56.1 | 72.1 | 77.9 | 0% | 3,000 | 0 | 0 |
| 1,000 | pessimistic | 804.3 (801.2–828.3) | 60.7 | 72.4 | 81.1 | 0% | 3,000 | 0 | 0 |
| 1,000 | optimistic | 792.0 (739.3–792.1) | 61.6 | 84.6 | 96.2 | 2.6% | 3,000 | 0 | 0 |
| 1,000 | serializable | 536.0 (489.2–538.2) | 88.4 | 200.6 | 474.2 | 51.1% | 2,996 | 0 | 4 |

## Variable amounts and limited funds

| Accounts | Strategy | Transfers/s (range) | Mean ms | P95 ms | P99 ms | Retried | Committed | Rejected | Failed |
|--:|:--|--:|--:|--:|--:|--:|--:|--:|--:|
| 5 | atomic | 171.6 (168.1–172.7) | 220.3 | 423.6 | 649.7 | 0% | 2,327 | 673 | 0 |
| 5 | pessimistic | 130.6 (129.8–138.7) | 299.5 | 585.9 | 754 | 0% | 2,473 | 527 | 0 |
| 5 | optimistic | 106.1 (105.7–110.2) | 255.3 | 1,230 | 1,534 | 74.6% | 1,850 | 964 | 186 |
| 5 | serializable | 70.5 (70.1–70.8) | 368.4 | 1,349 | 1,605 | 66.9% | 1,680 | 812 | 508 |
| 100 | atomic | 714.6 (698–757.3) | 59.2 | 85.2 | 104.4 | 0% | 2,614 | 386 | 0 |
| 100 | pessimistic | 698.0 (683.3–704.8) | 60.8 | 80.2 | 89.4 | 0% | 2,619 | 381 | 0 |
| 100 | optimistic | 630.6 (496.9–656) | 65.5 | 111.8 | 158.4 | 23% | 2,613 | 387 | 0 |
| 100 | serializable | 369.2 (70.3–373.4) | 101.9 | 315.7 | 993.5 | 56.9% | 2,367 | 373 | 260 |
| 1,000 | atomic | 852.4 (764.4–892.9) | 56.2 | 73.8 | 80.2 | 0% | 2,943 | 57 | 0 |
| 1,000 | pessimistic | 659.1 (613–791.2) | 72.7 | 104.9 | 140.7 | 0% | 2,943 | 57 | 0 |
| 1,000 | optimistic | 632.0 (603.3–690.5) | 76.3 | 96.6 | 118.4 | 2.3% | 2,943 | 57 | 0 |
| 1,000 | serializable | 449.8 (310.8–507.5) | 89.9 | 230.7 | 613.6 | 50% | 2,936 | 57 | 7 |

## How to read the results

- **Transfers/s** counts committed transfers divided by the elapsed time for all requests. The number in parentheses is the minimum to maximum across three runs.
- **Mean, P95 and P99** measure each call to `Store.Transfer` from start to finish, including connection waits, rejected requests, retries and backoff. P95 means 95% of calls in a run finished within that time. Go's default `ns/op` divides elapsed time by the number of requests across all workers, so it measures a different quantity.
- **Retried** is the share of requests that started at least two database transactions. A test-only pgx tracer counts transaction starts. The CSV also records total extra attempts.
- **Committed, rejected and failed** are totals across all three runs, adding to 3,000 requests per row. Rejections mean insufficient funds. Failures mean an unresolved version conflict or PostgreSQL serialization failure after the retry budget. Other errors fail the benchmark.
- Throughput, latency and retry percentages are medians of three per-run values. Percentiles use nearest rank within each run. The [raw CSV](benchmark-runs.csv) includes all 72 runs, including per-run failure percentages.

## Experiment design

Each run sends 1,000 requests through 50 workers sharing 16 open PostgreSQL connections. Each worker takes another request when its previous call returns. This measures the Go store and database together. It excludes HTTP, authentication middleware and network traffic from external clients.

| Workload | Starting balance per user | Transfer amount | Question |
|---|---:|---:|---|
| Controlled | ₹11,000 | ₹1 | How much work can commit when every sender has funds? |
| Realistic (synthetic) | ₹1,000 | ₹0.01 to ₹500 | How do normal rejections affect successful throughput? |

Each user owns one INR account. A fixed seed of 42 generates uniformly distributed sender and recipient pairs with distinct accounts. All four strategies receive the same request list for each account count. The second workload uses uniformly distributed amounts in paise. Execution order and retry jitter vary, so the same request can encounter a different balance across runs.

Atomic uses ordered SQL balance updates. Pessimistic locks both rows before calculating balances. Optimistic checks both versions. Serializable runs the atomic updates at PostgreSQL's serializable isolation level. The last two allow ten total attempts with randomized exponential backoff starting at 10 ms and capped at 500 ms.

Setup creates a unique schema, applies migrations, seeds double-entry deposits, opens connections and prepares requests. Only the worker run is timed. Afterward the benchmark checks that user funds are conserved, no user is overdrawn, every balance matches its postings, each journal has two postings summing to zero, and the number of transfer journals matches successful calls. It drops the schema after each run.

## Reproduce locally

Set `DATABASE_URL` to a dedicated PostgreSQL test database where the role can create schemas. From the repository root run

```powershell
go test ./internal/store -run '^$' -bench '^BenchmarkTransfers$' -benchtime 1000x -count 3 -timeout 40m
```

The fixed iteration count keeps the number of requests identical across strategies. To run only the five-account controlled comparison, replace the benchmark filter with `'^BenchmarkTransfers$/^controlled$/^5$'`.

## Scope

Measured on Windows amd64, AMD Ryzen 7 7840HS, Go 1.27.3 and local Docker PostgreSQL 18.7 with synchronous commit enabled. The default isolation level was read committed. Runs were sequential in a fixed order. Connection limits, storage latency, caching and other machine activity can affect results. Three repetitions give a local comparison. Production capacity will depend on the deployment. The synthetic workloads do not model hot merchants or traffic bursts.
