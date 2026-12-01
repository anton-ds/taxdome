---
name: conventions
description: Stack, commands, layout, coding rules and invariants of this repository, as decided so far. Use when writing, checking or reviewing any code here.
---

# Project conventions

Nobody fills this in by hand. It grows from the conversation:

- The **lead** writes down what the user decides, in the user's terms. Rules
  and Invariants hold only what the user decided or approved, usually by adding
  a rule pack from `.claude/rule-packs/`.
- The **worker** adds what it actually chose while building: libraries,
  commands, layout. Same commit as the code.
- The worker never removes or weakens a line under Rules or Invariants.

An empty section means nothing is decided yet. The worker then makes the
ordinary choice for the stack and records it here.

## Stack

_Languages, databases, images, runtime. Decided by the user, written by the lead._

- Go. (user)
- PostgreSQL, image `postgres:16.12-alpine3.22`. (user)
- The application runs in Docker as well; the whole system starts with one
  `docker compose up --build`. (user)
- The build image is pinned to an exact patch release of Go 1.26, the latest
  one, never the floating `golang:1.26-alpine`. (user) The exact tag is under
  Libraries.

## Packs in use

_Names of the rule packs added to this project._

- `go` (user)
- `http-api` (user)
- `money` (user)
- `postgres-concurrency` (user)

## Libraries

_Each dependency with one line on why it is there. Written by the worker._

- Go 1.26 (`go.mod`; build image `golang:1.26.11-alpine`, runtime
  `alpine:3.22`). `1.26.11` is the newest 1.26 patch on go.dev/dl and Docker
  Hub; the same tag is `GO_IMAGE` in the `Makefile`.
- `golang.org/x/vuln/cmd/govulncheck` v1.10.0: run by `make vuln` through
  `go run`, not a module dependency.
- `github.com/jackc/pgx/v5` (`pgxpool`): the standard PostgreSQL driver for Go
  with a built-in pool; it exposes SQLSTATE codes for PG-8 and the tests.
- Everything else is the standard library (`net/http` router, `log/slog`,
  `encoding/json`, `embed`).

## Commands

_How to run the fast checks, the full tests, and the project itself. Written
by the worker as soon as they exist._

| Purpose | Command |
|---|---|
| Fast checks (gofmt, vet, tests without services) | `make check` |
| All tests, incl. PostgreSQL | `make test` (needs Docker; starts a throwaway `postgres:16.12-alpine3.22` on a free local port, passes `TEST_DATABASE_URL`, runs `go test -tags integration ./...`, removes the container) |
| Extra `go test` flags for `make test` | `make test GOTESTFLAGS='-race -count=5 -run Concurrent -v'` |
| Run the system | `docker compose up --build` (or `make run`) |
| Wait until ready | `docker compose up --build -d --wait` |
| Stop and drop data | `docker compose down -v` (or `make clean`) |
| Vulnerability scan | `make vuln` (needs Docker; `govulncheck ./...` inside `golang:1.26.11-alpine`, source mounted read-only; non-zero on a reachable vulnerability) |
| Format | `make fmt` |

## Layout

_Directories and what each is responsible for. Written by the worker._

- `cmd/app/`: `main`, wiring only.
- `internal/config/`: environment configuration.
- `internal/db/`: pool, embedded idempotent `schema.sql` (schema and seed),
  `Migrate`; integration tests behind the `integration` build tag.
- `internal/httpapi/`: router and handlers (`/health`, `POST /bulk_payments`,
  `GET /firms`, `GET /payments`) and the embedded page `index.html` served on
  `GET /`.
- `internal/ledger/`: read queries for `GET /firms` and `GET /payments`;
  integration tests behind the `integration` build tag.
- `internal/bulkpay/`: the use case that executes a validated request in one
  PostgreSQL transaction (locking, checks, batch insert, balance update,
  retry, execution deadline, detached commit); integration tests behind the `integration` build tag.
- `internal/payreq/`: pure parsing and validation of a bulk payment request
  body (no HTTP, no database).
- `Dockerfile`, `docker-compose.yml`, `.env.example`: the containerised system.
- Details: `docs/architecture.md`.

## Rules

_How code is written here. Decided by the user, written by the lead. Each rule
keeps its id._

### go

- GO-1. Standard library first. A dependency needs a reason, recorded under
  Libraries.
- GO-2. `context.Context` is the first parameter and comes from the caller.
  Never store it in a struct.
- GO-3. Wrap errors with `%w`. Check them with `errors.Is` / `errors.As`.
  Never ignore a returned error.
- GO-4. No package-level mutable state. Dependencies go through constructors.
- GO-5. Declare an interface where it is used, and only when a second
  implementation or a test needs it.
- GO-6. Read configuration from the environment once, in `main`.
- GO-7. `main` only wires things together. Logic lives in packages under
  `internal/`.
- GO-8. Table-driven tests for pure logic. Tests that need external services
  sit behind a build tag.
- GO-9. `gofmt` and `go vet` are clean before every commit.
- GO-10. Close what you open (rows, bodies, files) on every path.

### http-api

- H-1. Handlers are thin: decode, validate, call the use case, encode.
- H-2. Limit the request body size, the number of items in a list and the
  length of free text.
- H-3. Reject malformed input with `400`. Reject a well-formed request that
  breaks a business rule with the status the brief names for it.
- H-4. Every response has the same content type. Errors have one shape.
- H-5. Map domain errors to status codes in one place.
- H-6. Never send internal error text (queries, driver messages, stack traces)
  to the client. Log it, return a generic message.
- H-7. Set server timeouts for reading and writing. Shut down gracefully on
  termination signals.
- H-8. The service is stateless between requests. Any instance can serve any
  request.
- H-9. User-supplied text shown in a web page goes in as text, never as HTML.
- H-10. Each endpoint has a test for the success path and for each rejection.

### money

- M-1. Amounts are integers in the smallest unit (cents). Never floating point,
  in code or in the database.
- M-2. Parse decimal strings by hand: digits, an optional dot, a fixed maximum
  of decimals. Reject signs, exponents, spaces and empty strings.
- M-3. Check for overflow when converting to the smallest unit and when summing.
- M-4. Reject zero and negative amounts at the boundary, unless the feature
  explicitly needs them.
- M-5. A transfer debits and credits in one atomic operation. It all happens or
  none of it does.
- M-6. Decide "are there enough funds" on the value read under the lock, never
  on a value read earlier.
- M-7. Every movement of money leaves a row that says who paid whom, how much
  and when.

### postgres-concurrency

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

### project

- P-1. A firm uuid taken from a request is checked for format and length and
  converted to lower case before it reaches the database. (user) The column is
  `TEXT`, so the database neither validates nor case-folds it.
- P-2. `GET /` serves the one static HTML page as `text/html`. H-4 (one
  content type, one error shape) applies to every other response. (the page
  is the user's request; the wording of this exception is the lead's)

## Invariants

_What must stay true after any sequence of operations. Reviewers treat a break
as a BLOCKER. Decided by the user, written by the lead._

- M-I1. No balance goes below its allowed minimum.
- M-I2. The sum of all balances changes only by money that entered or left the
  system. A transfer inside the system does not change it.
- M-I3. A rejected operation changes no data.
- PG-I1. Any number of instances running the same requests in any order leave
  the data in a state that some one-at-a-time order would also produce.
