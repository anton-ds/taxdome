# Pack: postgres-concurrency

Use when: several processes or instances write to the same PostgreSQL rows.

## Rules

- PG-1. Everything one request changes happens in a single transaction.
- PG-2. Roll back on every error path (defer the rollback right after begin).
  Commit is the last step.
- PG-3. No network calls or slow work inside a transaction. Parse and validate
  before it starts.
- PG-4. When a request must lock several rows, lock them all in one statement
  in a fixed order (`ORDER BY id ... FOR UPDATE`). The fixed order prevents
  deadlocks between requests that touch the same rows.
- PG-5. Check conditions after the rows are locked, on the locked values.
- PG-6. Keep the locked section short: batch inserts, no per-row round trips.
- PG-7. Queries use parameters only. Never build SQL from request data.
- PG-8. Retry only on serialization failure (`40001`) and deadlock (`40P01`),
  a bounded number of times.
- PG-9. The schema is the safety net: `NOT NULL`, `CHECK`, `UNIQUE` and foreign
  keys for everything the code assumes.
- PG-10. Correctness never depends on in-process memory or locks. No mutex or
  cache stands in for a database lock.
- PG-11. Tests of concurrent behaviour run against a real PostgreSQL and assert
  invariants, not timing.

## Invariants

- PG-I1. Any number of instances running the same requests in any order leave
  the data in a state that some one-at-a-time order would also produce.
