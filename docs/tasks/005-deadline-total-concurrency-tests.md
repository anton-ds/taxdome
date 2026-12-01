# 005: Transaction deadline, recomputed total, concurrency tests

Track: full
Basis: `docs/task.md` (Decisions); spec 004; `internal/bulkpay`,
`internal/httpapi`; `.claude/skills/conventions/SKILL.md` (Rules, Invariants)

Task:

1. Deadline in `internal/bulkpay`.
   - One execution of a request (locking, checks, insert, update, all retry
     attempts together) gets a deadline of `5` seconds, derived from the
     caller's context (GO-2). The value is a parameter of the service's
     constructor so tests can shorten it; `main` passes `5` seconds. It must
     stay below the server's `WriteTimeout` (10 seconds): say so in a comment
     next to both values.
   - When the deadline expires before the commit starts, the transaction is
     rolled back, nothing is written, and the use case returns a distinct
     timeout error that callers can match with `errors.Is`.
   - The commit is never interrupted by that deadline or by a cancelled
     request context: once all statements have succeeded, `Commit` runs on a
     context detached from them with its own limit of `2` seconds. If the
     deadline had already expired before reaching the commit, roll back
     instead and return the timeout error. A failed commit is an internal
     error.
   - No retry after the deadline has expired.
2. `internal/httpapi`: the timeout error maps to `503`, body
   `{"error":"request timed out"}`, in the same single place as the other
   domain errors (H-5). Add the row to the status tables in the docs.
3. Recomputed total in `internal/bulkpay`: compute the total from
   `req.Payments` with an overflow check (M-3) and debit that value; do not
   debit `req.TotalCents`. If the sum overflows or differs from
   `req.TotalCents`, return an internal error before any write (the handler
   answers `500`). The funds check uses the recomputed total.
4. Review leftovers in `internal/bulkpay`:
   - `defer rows.Close()` right after the error check of the locking query;
     drop the manual close (GO-10);
   - in `TestConcurrentOverlappingFirms` the case "only one kind of outcome
     happened" must fail the test, not log.
5. Concurrency tests against a real PostgreSQL (`integration` tag, PG-11),
   each going through separate pools that stand for separate instances:
   - `TestConcurrentOpposingTransfers`: two firms A and B with enough funds;
     many goroutines, half sending requests where A pays B and half where B
     pays A, all started together, at least `200` requests in total;
   - a test with many firms and requests whose payer and payees are picked so
     that lock sets overlap in different roles (extend
     `TestConcurrentOverlappingFirms` or add one), including requests with
     several payees.
   Each of these tests fails, with `t.Errorf`/`t.Fatalf`, when any of this
   happens:
   - a balance is below zero at the end (M-I1);
   - the sum of all balances differs from the sum before (M-I2);
   - a firm's final balance differs from its start plus the committed rows of
     `payments` for it;
   - `Execute` returned anything other than success or a domain rejection
     (insufficient funds), in particular a timeout or an internal error;
   - a deadlock occurred in the database at all, even one that a retry hid.
     Detect it reliably (for example by observing SQLSTATE `40P01` through a
     test hook or wrapper, or the database's own deadlock counter read in a
     way that is not subject to statistics lag) and say in the test comment
     how;
   - the test does not finish within a bound you set (a stuck lock must fail,
     not hang).
   Assert invariants only, never timing or ordering.
6. Other tests:
   - `TestExecuteDeadline` (integration): another connection holds
     `FOR UPDATE` on the payer's row; `Execute` with a short deadline returns
     the timeout error; after the lock is released balances and `payments`
     are unchanged;
   - an integration or unit test that a request built by hand with a wrong
     `TotalCents` is refused with an internal error and writes nothing;
   - a handler test for `503` with the exact body;
   - `make test` accepts extra `go test` flags through a make variable named
     `GOTESTFLAGS` (for example `make test GOTESTFLAGS='-race -count=5 -run Concurrent -v'`);
     record it under Commands in `conventions`.
7. Docs in the same commits: `docs/architecture.md` (deadline and commit
   behaviour, the recomputed total, what the concurrency tests assert and how
   deadlocks are detected), `README.md` status table, `conventions` Commands.

Don't touch:

- Rules and Invariants in `.claude/skills/conventions/SKILL.md`.
- `docs/task.md`, `docs/tasks/`, `docs/input/`, `.claude/` other than the
  worker-owned sections of `conventions`.
- `internal/db/schema.sql`.
- `internal/payreq`: no streaming count of list items, no other change.
- The locking strategy of spec 004 (one statement, `ORDER BY id FOR UPDATE`)
  and the isolation level. If a new test exposes a real deadlock or a broken
  invariant, stop and report it instead of changing the strategy.
- No idempotency, authentication, rate limiting, pool sizing or
  `lock_timeout` settings.

Done when:

`PSQL "<sql>"` stands for
`docker compose exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "<sql>"'`;
`SAMPLE` is the body from spec 004; `BAL` is
`PSQL "SELECT id, balance_cents FROM firms ORDER BY id"`.

1. `make check` exits 0.
2. `make test` exits 0.
3. `make test GOTESTFLAGS='-race -count=5 -v -run "Concurrent|TestExecuteDeadline"'`
   exits 0 and prints `--- PASS` for `TestConcurrentOpposingTransfers`,
   `TestConcurrentOverlappingFirms` and `TestExecuteDeadline`, and no
   `--- FAIL`.
4. `grep -n 'rows.Close' internal/bulkpay/bulkpay.go` shows a `defer`
   and no other close of the locking query's rows.
5. `docker compose down -v; docker compose up --build -d --wait` exits 0;
   `POST SAMPLE` returns `201`; `BAL` prints `1|3674875`, `2|170075`,
   `3|1405050`.
6. While a `psql` session holds the payer's row
   (`PSQL "BEGIN; SELECT 1 FROM firms WHERE id = 1 FOR UPDATE; SELECT pg_sleep(8); COMMIT"`
   started in the background), `POST SAMPLE` returns `503`, body
   `{"error":"request timed out"}`, after about 5 seconds and in less than 8.
   After the session ends `BAL` prints the same three lines as in step 5 and
   `PSQL "SELECT count(*) FROM payments"` prints `3`.
7. After `docker compose down -v; docker compose up -d --wait`, ten
   `POST SAMPLE` in parallel give exactly three `201` and seven `422`; `BAL`
   prints `1|1024625`, `2|410225`, `3|3815150`.
8. `docker compose down -v` exits 0.
