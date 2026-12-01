# Architecture

One Go binary (`cmd/app`) in front of PostgreSQL. The service keeps no state
between requests, so any number of instances can run against one database.

## Modules

- `cmd/app`: reads the configuration, opens the pool, applies the schema,
  starts the HTTP server, shuts it down on SIGINT/SIGTERM. Wiring only. The
  graceful shutdown limit is `writeTimeout` (20 s), because a request in flight
  may legitimately run that long; the `app` service in `docker-compose.yml` has
  `stop_grace_period: 25s`, so Docker does not kill the process before the
  limit.
- `internal/config`: reads `APP_ADDR` (default `:8080`) and `DB_HOST`,
  `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME` once. The user, password and
  database name are required.
- `internal/db`: builds the connection URL, opens a `pgxpool` pool and applies
  `schema.sql` (embedded).
- `internal/httpapi`: the router and handlers: `/health`, `POST /bulk_payments`,
  `GET /firms`, `GET /payments` and the embedded page on `GET /` (with its
  CSP computation). `/health` pings the database
  through a small `Pinger` interface (so the handler is testable without
  PostgreSQL); the two read endpoints use a `Lister` interface the same way
  (see "The page and the read endpoints"). Unknown paths and wrong methods
  are answered by the same JSON error writer, so every response except the
  page on `GET /` is `application/json` (P-2) and errors are
  `{"error":"..."}`. A path that is not in clean form (`//health`,
  `/health/`) gets the same JSON `404` from a wrapper in front of the mux,
  which would otherwise answer with its own HTML redirect. Driver errors are logged, never sent to the client. The
  writer marshals before writing the header; a value that cannot be encoded
  becomes a logged generic 500.
- `internal/query`: the read queries behind `GET /firms` (all firms by `id`)
  and `GET /payments` (`ORDER BY id DESC LIMIT 50`). One statement each, no
  transaction, parameters only; an empty result is an empty slice, so it
  encodes as `[]`. `httpapi` reaches it through its `Lister` interface.
- `internal/bulkpay`: the use case behind `POST /bulk_payments`; see "A bulk
  payment request" below.
- `internal/payreq`: pure logic, no HTTP and no database. `Parse(body)` turns
  the raw JSON of a bulk payment request into a `Request` (payer uuid and payee
  uuids in lower case, amounts as `int64` cents, descriptions unchanged, total
  in cents) or an `*Error`. Amounts are parsed by hand from decimal strings
  with overflow checks on each amount and on the total. Every error message
  names the field (for a payment, its zero-based index, such as
  `payments[2].amount`) and never echoes the description. There are two
  kinds, told apart with `errors.Is`: `ErrMalformed` (bad JSON, missing or
  wrongly typed field, bad uuid or amount, too many or no payments, bad
  description, overflow) and `ErrUnprocessable` (a payee equal to the payer).
  A body that is not valid UTF-8, and a string holding a lone surrogate
  escape such as `"\ud800"`, are malformed (`encoding/json` would turn both
  into U+FFFD); a real U+FFFD, raw or escaped, is kept. Duplicate JSON keys are
  not detected: the last one wins.
  The whole request is checked for malformed input first, so a self-payment is
  reported only for an otherwise well-formed request. Mapping the kinds to
  `400` and `422`, the body size limit and all database checks belong to the
  handler and use case that call it.

## A bulk payment request

`POST /bulk_payments` travels through three layers:

1. `httpapi` (thin handler): checks the method and the `Origin` header (see
   "Cross-origin requests"), reads at most 4194304 bytes
   (`http.MaxBytesReader`), calls `payreq.Parse`, then `Payer.Execute`, and
   writes the result. The `Payer` interface is declared there so handler tests
   need no database.
2. `payreq.Parse`: pure validation (see above), no database.
3. `bulkpay.Service.Execute`: one transaction, retried as a whole. Before
   anything else it recomputes the total from the payments (overflow-checked)
   and debits that value, never `req.TotalCents`; a request whose claimed total
   differs, or whose sum overflows, is an internal error (`500`) before any
   write. The funds check uses the recomputed total too.
   1. `SELECT id, uuid, balance_cents FROM firms WHERE uuid = ANY($1) ORDER BY
      id FOR UPDATE` locks the payer and every payee (each once) in one
      statement.
   2. A uuid of the request with no row: unknown firm (the first one in
      request order, payer first).
   3. On the locked values: payer balance below the total is insufficient
      funds; a payee balance that plus its credits would pass the `int64`
      range is balance overflow. Both roll back.
   4. One `INSERT ... SELECT FROM unnest(...) WITH ORDINALITY ... ORDER BY ord`
      writes all payments in request order.
   5. One `UPDATE firms ... FROM unnest(ids, deltas)` moves the money: the
      payer by `-total`, each payee by the sum of its payments.
   6. Commit (see "Deadline and commit").

   Arrays are passed as parameters; no SQL is built from request data. Parsing
   and the list of distinct uuids are prepared before `Begin`. The insert and
   update arrays are built in memory after the locking SELECT, because they
   need the firm ids it returns.

Why this locking order: two requests that touch the same firms, even in
opposite payer and payee roles, all take their row locks in ascending `id`
order inside the one locking statement, so they queue behind each other and
cannot deadlock. The balance is checked only after the lock, on the value the
lock returned, so two requests of one payer cannot both spend the same money.
No in-process state takes part in correctness: any instance can serve any
request. The default isolation level (read committed) is enough because every
row a decision depends on is locked first. If the transaction still fails
with `40001` or `40P01`, it is run again, at most 3 attempts in total; a
different error is not retried.

### Deadline and commit

`New(pool, deadline)` takes the execution deadline; `main` passes 5 seconds.
One call to `Execute` (locking, checks, writes, all retry attempts together)
runs under a context derived from the caller's with that deadline. The
server's `WriteTimeout` starts when the request headers have been read, so
`main` computes it as `ReadTimeout` (10 s) + the deadline (5 s) +
`CommitTimeout` (2 s) + a 3-second margin, 20 seconds: reading the body, the
execution and the commit all fit before the client's answer is written. When the deadline expires before the commit starts, the
transaction is rolled back, nothing is written, and `Execute` returns an error
matching `bulkpay.ErrTimeout`; the cause (`context.DeadlineExceeded`) stays in
the error chain too. There is no retry after the deadline.

The commit is never cut short by the deadline or by a cancelled request: once
every statement has succeeded, `Commit` runs on a context detached from the
request (`context.WithoutCancel`) with its own limit of 2 seconds
(`CommitTimeout`). If the deadline had already expired when the statements
finished, the transaction is rolled back instead and the result is
`ErrTimeout`. A failed commit is an internal error, not a timeout. A
failed commit leaves the outcome unknown (see the status table). The rollback
runs detached, and it is a real rollback only when the context ended between
statements. When the deadline hits while a statement is waiting (the usual
case, a lock wait), the driver cancels the query and closes the connection and
the server rolls the transaction back; each such timeout costs one pool
connection.

Status codes (one mapping function in `httpapi`):

| Status | When | Body message |
|---|---|---|
| 201 | all payments stored | `{"status":"created"}` |
| 400 | malformed body or field (`payreq.ErrMalformed`) | the message from `payreq` |
| 403 | `Origin` header present and not equal to `Host` | `cross-origin request refused` |
| 405 | method other than `POST` | `method not allowed` (with `Allow: POST`) |
| 413 | body larger than 4194304 bytes | `request body too large` |
| 422 | payment to oneself (`payreq.ErrUnprocessable`) | `a firm cannot pay itself` |
| 422 | a uuid matches no firm | `unknown firm: <uuid>` |
| 422 | payer balance below the total | `insufficient funds` |
| 422 | a payee balance would pass the `int64` range | `payee balance would exceed the allowed maximum` |
| 503 | execution deadline expired, nothing written (`bulkpay.ErrTimeout`) | `request timed out` |
| 500 | anything else, retries exhausted included | `internal error`; the cause is logged only |

A `500` that follows a failed or timed-out commit means the
**outcome unknown**: the payment may or may not have been applied, and a client that
retries may pay twice. The cure is an idempotency key, which this service does
not have. `503` (`request timed out`) still means nothing was written.

### Cross-origin requests

Before the body is read, `POST /bulk_payments` compares the `Origin` header
with the request's `Host`. No `Origin` (curl) goes on. One `Origin` of the form
`scheme://host[:port]` whose host and port equal `Host`, case-insensitively
and ignoring the scheme, goes on; no default port is added to either side.
`Origin: null`, an empty value, several headers and anything unparsable get
`403`, with nothing read and nothing written; the refusal is logged at Warn.
There is no `Content-Type` requirement, no CORS handling and no allow-list.

This stops a web page on another origin from posting through a visitor's
browser, because browsers always send `Origin` on a cross-origin `POST`. It
does not stop DNS rebinding (the attacker's name arrives as `Host` and
`Origin` alike) or a non-browser client, which can send any header or none;
that needs authentication, which the service does not have.

Errors are `{"error":"<message>"}`; every `POST /bulk_payments` response is
`application/json`. No
message reveals a balance.

## The page and the read endpoints

`GET /firms` and `GET /payments` answer `200` with `{"firms":[...]}` and
`{"payments":[...]}` (`created_at` is RFC 3339 in UTC); other methods but `GET`
and `HEAD` get the JSON `405`, a read failure is a logged, generic `500`.

`GET /` (the exact path, `"/{$}"` in the mux) serves `internal/httpapi/index.html`,
embedded in the binary: one document with one inline `<style>`, one inline
`<script>`, no external resource. It is the one response that is not JSON
(P-2). Its headers are `X-Content-Type-Options: nosniff` and a
`Content-Security-Policy` with `default-src 'none'`, `connect-src 'self'`,
`base-uri 'none'`, `form-action 'none'`, `frame-ancestors 'none'`, and
`script-src` and `style-src` each set to the SHA-256 of the exact content of
the document's one `<script>` and one `<style>` element. `New` computes the
hashes from the embedded file when the router is built (and panics if the file
does not hold exactly one of each), so editing the page cannot leave a stale
hash. `'unsafe-inline'` is not used; the script therefore registers its click
handler with `addEventListener` and sets no `style` attributes or inline event
handlers. The script puts every server value into the page with `textContent`
and uses none of the HTML-parsing APIs (H-9). Money is shown from cents with
`BigInt` integer arithmetic.

## Schema and seed

`internal/db/schema.sql` is idempotent (`CREATE TABLE IF NOT EXISTS`, seed with
`ON CONFLICT DO NOTHING`). Each instance runs it at startup inside one
transaction that first takes a transaction-level advisory lock, so instances
starting together apply it one after another and a restart never duplicates
firms or resets balances. The database container is plain PostgreSQL; the
schema belongs to the application. The schema is not migrated in place: a
volume created by an older schema must be dropped with `docker compose down -v`.

`firms.uuid` is `TEXT NOT NULL UNIQUE` (the database does not check its format;
`payreq` validates and lower-cases the uuids of a request, and the only writer
of the column is the seed in `schema.sql`). `payments.id` is a `BIGINT` identity. `payments.description` is
`TEXT NOT NULL` with a check of at most 500 characters (`char_length`, not
bytes).

The constraints (`NOT NULL`, `CHECK`, `UNIQUE`, foreign keys) are the safety
net for the payment logic; `internal/db/db_integration_test.go` checks them
against a real PostgreSQL.

## Containers

`docker-compose.yml` has `db` (`postgres:16.12-alpine3.22`, healthcheck
`pg_isready` over TCP, because the image's temporary init server listens on
the unix socket only) and `app` (built from `Dockerfile`, healthcheck on
`/health`, starts after `db` is healthy, restarts on failure, published on
host port 8080, `stop_grace_period: 25s`).

## Tests

Pure tests run with plain `go test`. Tests that need PostgreSQL carry the
`integration` build tag and read `TEST_DATABASE_URL`; each test creates its own
empty database on that server. `make test` provides the server. The `bulkpay`
integration tests cover the sample request, rejections that must leave the
data unchanged, the deadline (`TestExecuteDeadline`: another connection holds
the payer's row), a request with a wrong total, and concurrent requests from
several pools (separate connections, as separate instances would have):
firms paying each other in opposite directions
(`TestConcurrentOpposingTransfers`, 400 requests), random requests among 5 and
among 30 firms with several payees (`TestConcurrentOverlappingFirms`,
`TestConcurrentManyFirms`), and one payer who can afford exactly three
requests. They assert invariants only: no negative balance, a constant sum,
each balance equal to its start plus the rows of `payments`, every `Execute`
result either success or insufficient funds (a timeout or an internal error
fails the test), no deadlock, and a bound on the whole run so a stuck lock
fails instead of hanging.

Deadlocks are detected by a `pgx.QueryTracer` set on every connection of every
test instance. It counts statements that ended with SQLSTATE `40P01` at the
moment the driver receives them, so a deadlock that the retry in `Execute`
would hide is still seen, and nothing depends on the lagging statistics views.
`TestDeadlockTracerSeesDeadlock` creates a real deadlock to show the tracer
counts it. `make test GOTESTFLAGS='-race -count=5 -run Concurrent -v'` repeats
the concurrent tests.
