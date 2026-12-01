# Project brief

The lead agent owns this file. It writes it from the user's first message and
keeps it current. Decisions are marked `(user)` or `(lead)`.

## What we are building

A solution to the TaxDome technical challenge "Firm Payments": a web service
that accepts bulk payment requests from a single firm.

Firms on the platform each hold a balance and settle debts with each other
through it. One request lets a firm pay many firms at once. The service checks
that the paying firm can cover the total of all payments in the request:

- If it cannot, the entire request is denied with `422` and nothing changes.
- Otherwise the service stores the payments, debits the payer, credits each
  payee and answers `201`.

Request body (JSON):

```json
{
  "payer_firm_uuid": "3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41",
  "payments": [
    {
      "amount": "1200.75",
      "payee_firm_uuid": "8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10",
      "description": "Bookkeeping cleanup, 3 clients"
    }
  ]
}
```

- `amount`: US dollars as a string, at most 2 optional decimal places, always
  positive (`"300"`, `"5800.5"`, `"1200.75"`).
- The same payee may appear in several payments of one request.

Database given by the challenge, two tables:

- `firms`: `id` INTEGER, `name` TEXT, `balance_cents` INTEGER (US cents),
  `uuid` TEXT (public identifier used in requests).
- `payments`: `id` INTEGER, `payer_firm_id` INTEGER, `payee_firm_id` INTEGER,
  `amount_cents` INTEGER, `description` TEXT.

Seed data and the sample request from the challenge:

| id | name | balance_cents | uuid |
|---|---|---|---|
| 1 | Pinecrest CPA Group | 5000000 | `3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41` |
| 2 | Lopez Bookkeeping | 50000 | `8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10` |
| 3 | Nair Tax Services | 200000 | `e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25` |

Pinecrest pays Nair `6250` and `5800.5`, and Lopez `1200.75` (total
$13,251.25). Expected: `201`; afterwards Pinecrest has $36,748.75, Lopez
$1,700.75, Nair $14,050.50.

## Constraints

- The server runs as multiple load-balanced instances; correctness must hold
  under concurrent requests on different instances.
- Relational database; language is one of Ruby, Python, Go (challenge).
- Stack: Go, PostgreSQL, image `postgres:16.12-alpine3.22`. (user)
- The application runs in Docker too; everything starts with one
  `docker compose up --build`. (user)
- Prefer commonly used libraries (challenge).
- Nothing is pushed until the user says so. (user)

## Deliverables

1. Source code in a repository that a reviewer can clone, run and send the
   sample request to. How the service is verified and how much testing it gets
   is part of the design.
2. How we worked: the commit history, plus the unedited AI conversation logs,
   with the tools named and where each fit into the workflow.
3. `README.md`, written like a pull request description for teammates: the
   solution and approach, issues run into, assumptions, possible improvements,
   how to run and verify. It ends with answers to two questions: time spent
   (<3h / 3h to 6h / more than 6h) and how proud we are of the work (very /
   fairly / good enough / somewhat disappointed).

## Decisions

### Schema

- Money columns (`balance_cents`, `amount_cents`) are `BIGINT`, not the
  challenge's `INTEGER`: 32 bits cap a balance near $21.4M. The README states
  this as an assumption. (user)
- The challenge's schema (tables, columns, types, names) is the user's
  decision. Nobody changes it without the user's explicit yes. (user)
- `firms.uuid` is `TEXT` with a unique constraint, as in the challenge. Its
  format is validated in code, not by the column type. (user; replaces the
  lead's earlier native `UUID` column)
- `payments.id` is `BIGINT`, not the challenge's `INTEGER`. (user)
- `description` is at most 500 characters, enforced both by the schema and by
  request validation. (user)
- `payments` keeps a `created_at` column beyond the challenge's schema (M-7
  needs the time of every movement). The README states it as an assumption.
  (user)
- The schema is not migrated in place: nothing is released yet, so a database
  created by an older schema is dropped with `docker compose down -v`. (lead)
- No startup check that the live column types match `schema.sql`. Declined by
  the user; do not raise again. (user)
- No indexes on `payments` and no length or non-empty check on `firms.name`.
  (user)

### API and status codes

- A malformed request is rejected with `400`. (user)
- A well-formed request refused on its meaning is rejected with `422`:
  insufficient funds, unknown firm, payment to oneself. (user)
- Idempotency and authorization are not built; the README lists them as
  possible improvements, along with others. (user)
- The service listens on port `8080`, published to the host as `8080`. Compose
  services are named `app` and `db`. (lead)
- Errors have the shape `{"error":"<message>"}`; all responses are
  `application/json`. (lead)
- `GET /health` checks the database: `200 {"status":"ok"}`, or `503` in the
  error shape when the database is unreachable. (lead)
- A firm uuid from a request is validated (format, length) and lower-cased
  before the database: rule P-1 in `conventions`. (user)
- One request holds at most 1000 payments; more is rejected with `400`. (user)
- An empty `payments` list is rejected with `400`. (lead)
- Accepted uuid form: the canonical 36 characters `8-4-4-4-12` of hex digits,
  either case. No braces, `urn:` prefix or hyphen-less form. (lead)
- `description` is a required string, may be empty, at most 500 Unicode code
  points (as PostgreSQL `char_length` counts), and may not contain U+0000,
  which PostgreSQL `TEXT` cannot store. (lead)
- Unknown JSON fields are ignored; anything after the JSON object is `400`.
  (lead)
- A request body with invalid UTF-8 is rejected with `400`. (user) The same
  goes for a lone surrogate escape such as `"\ud800"` in a string. (lead)
- Duplicate JSON keys are left as they are (the last one wins); the README
  lists it as known behaviour. (user)
- The request body is limited in size. (user) The limit is 4 MiB (4194304
  bytes): the largest valid request, 1000 payments with 500-character
  descriptions of 4-byte characters, is about 2.1 MB. A larger body is
  rejected with `413`. (lead)
- Success is `201` with the body `{"status":"created"}`. (lead)
- The payment list is not counted while streaming; the 1000-item limit is
  checked after decoding, under the 4 MiB body limit. Declined by the user; do
  not raise again. (user)
- A `500` after a failed commit means "outcome unknown", not "nothing
  written"; the cure is an idempotency key. The README and the architecture
  doc say so. (user)

- `POST /bulk_payments` is refused with `403`, nothing written, when the
  request carries an `Origin` header that does not match the service's own
  address. A request with no `Origin` (curl) and the service's own page keep
  working. (user) "Own address" is the request's `Host` header: the host and
  port of `Origin` are compared with it, case-insensitively; `Origin: null`
  and an unparsable `Origin` are refused; the body is
  `{"error":"cross-origin request refused"}`. No `415` and no configured
  allow-list, so DNS rebinding is not covered. (lead)
- The 1000-item limit stays checked after decoding although the security
  review rates the memory cost MAJOR; pushed as a known finding, the README
  states the consequence. Decided again by the user; do not raise again.
  (user)
- `README.md` is written by the user. The team does not edit it; what it
  should say after a change is reported to the user as a list. (user)

### Money and concurrency

- Accepted amount form: one or more digits, optionally a dot and one or two
  digits. `"5."`, `".5"`, signs, exponents and spaces are rejected; leading
  zeros are accepted. An amount, and the total of a request, must fit a signed
  64-bit number of cents; otherwise `400`. (lead)
- The endpoint is `POST /bulk_payments`. It works in one transaction: lock
  all firms of the request in `id` order, check the balance on the locked
  rows, insert the payments in one batch, update the balances. An unknown firm
  and insufficient funds are `422` and nothing is written. (user)
- A credit that would push a payee's balance past the signed 64-bit range is
  rejected with `422` and nothing is written. (lead)
- The transaction is retried on serialization failure and deadlock (PG-8) at
  most 3 attempts in total; after that the answer is `500` in the error shape.
  (lead)
- The payment transaction has a deadline shorter than the server's write
  timeout. (user) It is 5 seconds for the whole of locking, checks and writes,
  retries included. When it expires the transaction is rolled back, nothing is
  written and the answer is `503` `{"error":"request timed out"}`. (lead)
- The deadline and a client disconnect never interrupt a commit halfway: once
  the work is done the commit runs under its own 2-second limit, so the client
  is not told "timed out" about a payment that was applied. (lead)
- The use case recomputes the request total from the payments and debits that
  value. (user) A total that overflows or differs from the one the parser
  computed is an internal error (`500`), nothing written. (lead)
- Concurrency tests run against a real PostgreSQL with many simultaneous
  requests, including opposing transfers A to B and B to A, and fail (not
  log) on a negative balance, a changed sum of balances or a deadlock. (user)
- The server's `WriteTimeout` covers reading the body, the execution deadline
  and the commit. (user) It is computed as `ReadTimeout` (10 s) + deadline
  (5 s) + commit limit (2 s) + a 3-second margin = 20 s. (lead)
- The graceful shutdown limit is derived from the same constants as
  `WriteTimeout`. (user) It equals `WriteTimeout` (20 s), and the `app`
  service gets `stop_grace_period: 25s` so Docker does not kill it first.
  (lead)

### UI

- A UI: `GET /firms` (`id`, `name`, `uuid`, `balance_cents`), `GET /payments`
  (the last 50), and one static page on `GET /`, no frameworks, served by the
  application. Left panel "Firms" with balances in dollars; right panel "Bulk
  payment" with a textarea holding the challenge's sample, a "Send" button and
  a block with the response code and body; below, "Recent payments". The
  tables refresh after a send. Text from the database goes into the page as
  text, never as HTML. (user)
- `GET /firms` answers `{"firms":[...]}` ordered by `id`; `GET /payments`
  answers `{"payments":[...]}`, newest first by `id`, each with `id`,
  `payer_firm_id`, `payee_firm_id`, `amount_cents`, `description`,
  `created_at` (RFC 3339, UTC). (lead)
- Cents travel as JSON numbers. The page formats dollars with integer
  arithmetic, exact up to 2^53 cents (about $90 trillion); beyond that only
  the display in the browser loses precision, never the stored data. (lead)
- The page is one HTML document with no external resources and a
  Content-Security-Policy that allows no arbitrary inline script. (lead)
- The sample request shown in the page's textarea and in the README carries
  the challenge's descriptions: `6250` "Overflow returns, August 2026",
  `5800.5` "Amended returns, August 2026", `1200.75` "Bookkeeping cleanup, 3
  clients". (user)

### Process

- The user gives tasks one at a time; the team keeps no roadmap. (user)
- Libraries are chosen by the team (the worker records them under Libraries in
  `conventions`). (user)
- Makefile entry points: `make check` (formatting, vet, tests without external
  services) and `make test` (all tests, including those needing PostgreSQL).
  (lead)
- Small decisions about input and formats are made by the lead and marked
  `(lead)`. The user is asked only about the schema, money, concurrency and
  departures from the challenge. (user)
- The build image is pinned to the latest patch release of Go 1.26 and
  `govulncheck` must show no `MaxBytesReader` vulnerability with that
  toolchain. (user)
- Work on the payment endpoint ends here. The MINOR findings still open are
  not fixed; the README lists them among possible improvements (see "Possible
  improvements" below). (user)
- The package with the read queries is `internal/query`, renamed from
  `internal/ledger`: there is no ledger here and the name misled. (rename:
  user; name: lead)
- The MINOR findings left open by task 007 are not fixed either; they are in
  "Possible improvements". (user)

## Possible improvements

_Collected for the README. Known gaps and the MINOR findings left open by
the user's decision._

- No authentication or authorization; no idempotency key (a retry after a
  lost response or a `500` with unknown outcome pays twice); no rate limiting
  or cap on concurrent connections (a connection may be held up to 20 s).
- The 1000-item limit is checked after the whole list is decoded; a 4 MiB
  body of tiny items costs tens of megabytes before the `400`. A streaming
  count would bound it.
- The schema is not migrated in place and nothing detects a database created
  by an older `schema.sql`.
- No pool size, `lock_timeout` or `statement_timeout` is set; requests on one
  payer queue on the row lock and `/health` shares the pool.
- A timeout during a lock wait closes one pool connection each time.
- Duplicate JSON keys are accepted, the last one wins.
- The Go image tag is written in both `Makefile` and `Dockerfile` with nothing
  keeping them equal, and is pinned by tag, not by digest.
- Tests: the branches "deadline expired just before commit" and "commit
  survives a cancelled caller" are not covered; the relation between the
  timeouts is not tested; no handler test for a failed body read (`400`);
  two concurrency tests could panic or hang instead of failing cleanly;
  `TestColumnTypes` does not filter by schema; accepted descriptions are not
  compared with the input in every case.
- Small code and doc points: `bulkpay.New` accepts a zero or negative
  deadline; the retry log says "giving up after 3 attempts" when the context
  was cancelled; a comment promises `context.DeadlineExceeded` in the chain
  in every timeout case.
- No indexes on `payments` (by decision); a payment history query would need
  them.
- The page: two overlapping table reloads can leave stale balances on screen;
  amounts above 2^53 cents are shown rounded; the textarea content is sent
  as typed with no client-side check.
- `GET /firms` and `GET /payments` have no deadline of their own and no
  pagination; JSON responses lack `X-Content-Type-Options: nosniff`.
- Port 8080 is published on all host interfaces, and `POST /bulk_payments`
  does not require `Content-Type: application/json`, so a page on another
  origin can post to `localhost`. Without authentication this is not a new
  hole, but it should close together with it.
- Tests: the CSP test computes the expected hashes with the production
  helpers; the test database helper exists in three copies.
- The `Origin` check does not stop DNS rebinding (there `Origin` and `Host`
  agree); a `Host` allow-list on every route would. It logs the raw `Origin`
  with no length cap (headers may be up to 1 MiB). It compares with Unicode
  case folding, wider than ASCII, and has no test for a host without a port.
- A client disconnect is logged at Error; the database password falls back
  silently to the committed development default; the application connects as
  the database superuser; `alpine:3.22` floats; the container has no
  `read_only` or `cap_drop`.

## Out of scope

- Idempotency of requests: named as an improvement in the README. (user)
- Authorization / authentication: named as an improvement in the README. (user)

## Status

_One line per finished task: number, title, track._

- 001: Project skeleton (compose, schema, seed, `GET /health`, Makefile), `full`.
- 002: Schema corrections (`firms.uuid` TEXT, `payments.id` BIGINT,
  `description` at most 500 characters), `full`. The `uuid` format check and
  the 500-character limit in code are still to be built with the payment
  endpoint.
- 003: Bulk payment request parsing and validation (`internal/payreq`, pure
  logic, no HTTP or database), `normal`.
- 004: `POST /bulk_payments` (`internal/bulkpay` use case, handler, invalid
  UTF-8 rejected in `payreq`), `full`.
- 005: Transaction deadline (5 s, `503`), detached commit, recomputed total,
  concurrency tests that fail on a broken invariant or a deadlock, `full`.
- 006: `WriteTimeout` computed to cover body read, deadline and commit (20 s),
  build image pinned to Go 1.26.11 with `make vuln` clean, "outcome unknown"
  documented for a `500` after a failed commit, `full`.
- 007: Shutdown limit tied to `WriteTimeout` with `stop_grace_period: 25s`;
  `GET /firms`, `GET /payments`, the page on `GET /`, `full`. The user checked
  the page in a browser. Its open MINOR findings are under "Possible
  improvements".
- 008: Sample descriptions from the challenge in the page and the README;
  `internal/ledger` renamed to `internal/query`, `fast`.
- 009: `POST /bulk_payments` refuses a request whose `Origin` differs from
  `Host` with `403`, `full`. Found by the pre-push security review of the
  whole history (S1). Its other MAJOR, the item limit checked after decoding
  (S2), is accepted by the user and pushed as a known finding.
