# Architecture

One Go binary (`cmd/app`) in front of PostgreSQL. The service keeps no state
between requests, so any number of instances can run against one database.

## Modules

- `cmd/app`: reads the configuration, opens the pool, applies the schema,
  starts the HTTP server, shuts it down on SIGINT/SIGTERM. Wiring only.
- `internal/config`: reads `APP_ADDR` (default `:8080`) and `DB_HOST`,
  `DB_PORT`, `DB_USER`, `DB_PASSWORD`, `DB_NAME` once. The user, password and
  database name are required.
- `internal/db`: builds the connection URL, opens a `pgxpool` pool and applies
  `schema.sql` (embedded).
- `internal/httpapi`: the router and handlers. `/health` pings the database
  through a small `Pinger` interface (so the handler is testable without
  PostgreSQL). Unknown paths and wrong methods are answered by the same JSON
  error writer, so every response is `application/json` and errors are
  `{"error":"..."}`. A path that is not in clean form (`//health`,
  `/health/`) gets the same JSON `404` from a wrapper in front of the mux,
  which would otherwise answer with its own HTML redirect. Driver errors are logged, never sent to the client. The
  writer marshals before writing the header; a value that cannot be encoded
  becomes a logged generic 500.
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

## Schema and seed

`internal/db/schema.sql` is idempotent (`CREATE TABLE IF NOT EXISTS`, seed with
`ON CONFLICT DO NOTHING`). Each instance runs it at startup inside one
transaction that first takes a transaction-level advisory lock, so instances
starting together apply it one after another and a restart never duplicates
firms or resets balances. The database container is plain PostgreSQL; the
schema belongs to the application. The schema is not migrated in place: a
volume created by an older schema must be dropped with `docker compose down -v`.

`firms.uuid` is `TEXT NOT NULL UNIQUE` (the database does not check its format and no code
validates it yet; the only writer is the seed in `schema.sql`). `payments.id` is a `BIGINT` identity. `payments.description` is
`TEXT NOT NULL` with a check of at most 500 characters (`char_length`, not
bytes).

The constraints (`NOT NULL`, `CHECK`, `UNIQUE`, foreign keys) are the safety
net for later payment logic; `internal/db/db_integration_test.go` checks them
against a real PostgreSQL.

## Containers

`docker-compose.yml` has `db` (`postgres:16.12-alpine3.22`, healthcheck
`pg_isready` over TCP, because the image's temporary init server listens on
the unix socket only) and `app` (built from `Dockerfile`, healthcheck on
`/health`, starts after `db` is healthy, restarts on failure, published on
host port 8080).

## Tests

Pure tests run with plain `go test`. Tests that need PostgreSQL carry the
`integration` build tag and read `TEST_DATABASE_URL`; each test creates its own
empty database on that server. `make test` provides the server.
