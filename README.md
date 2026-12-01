# Firm Payments

A web service for the TaxDome "Firm Payments" challenge: one firm pays many
firms in a single bulk request. Either every payment in the request is applied
or none is.

This README is written as a pull request description, as the challenge asks.

## What this PR contains

- `POST /bulk_payments`: validates the request, and in one database transaction
  inserts the payments, debits the payer and credits the payees. `201` on
  success, `422` when the payer cannot cover the whole request.
- `GET /firms`, `GET /payments` and a one-page UI on `GET /` to try it by hand.
- `GET /health`.
- Go 1.26, standard library `net/http`, `pgx/v5` as the only dependency.
  PostgreSQL `postgres:16.12-alpine3.22`. Everything runs in Docker Compose.

Code layout and the request path are described in `docs/architecture.md`.

## Approach

The challenge says the server runs as several load-balanced instances, so
nothing in the process may take part in correctness. The database is the only
place where requests meet.

One request is one transaction:

1. Parse and validate the body before touching the database. Amounts go from
   a decimal string to `int64` cents by hand, never through a float.
2. Lock every firm of the request, payer and payees, in one statement:
   `SELECT ... WHERE uuid = ANY($1) ORDER BY id FOR UPDATE`.
3. Check the payer's balance on the locked value.
4. Insert all payments in one statement, update all balances in one statement.
5. Commit.

Why it holds under concurrency:

- Two requests of the same payer queue on the payer's row lock. The second one
  sees the balance the first one left, so the same money cannot be spent twice.
- Row locks are always taken in ascending `id` order. Two requests that pay
  each other (A pays B while B pays A) queue instead of deadlocking.
- Read committed isolation is enough, because every row a decision depends on
  is locked before the decision.
- The schema is the safety net: `CHECK (balance_cents >= 0)`,
  `CHECK (amount_cents > 0)`, foreign keys, a unique `uuid`.

How I verified it: integration tests against a real PostgreSQL run hundreds of
simultaneous requests, including opposing transfers and six connection pools
acting as six instances. They fail on a negative balance, on a changed sum of
all balances, on a balance that disagrees with the `payments` table, and on any
deadlock, even one that a retry would have hidden.

## Issues I ran into

- **First start race.** The `postgres` image reports ready over its unix socket
  while it is still initializing, so the app could start too early on the first
  `docker compose up`. The healthcheck now probes over TCP.
- **A payment applied after the client gave up.** A request waiting for a row
  lock could commit after the server had already dropped the connection. The
  client would see a failure, retry, and pay twice. The transaction now has a
  5-second deadline shorter than the server's write timeout. The commit is not
  cut short by that deadline or by a client disconnect; it has its own
  2-second limit, and a commit that fails leaves the outcome unknown (see
  "Possible improvements").
- **The write timeout also covers reading the body.** With a slow body the
  deadline and the commit no longer fit. The timeout is now computed from its
  parts in code.
- **A vulnerable toolchain behind a floating tag.** `golang:1.26-alpine` could
  resolve to a release with a known issue in `http.MaxBytesReader`, which this
  service uses. The build image is pinned to `1.26.11` and `make vuln` runs
  `govulncheck` on that exact toolchain.
- **HTML from a JSON API.** The standard router answers an unclean path such as
  `//health` with an HTML redirect. Those paths now get a JSON `404`.
- **Docs drifting from code.** Three times the review step caught a sentence in
  the docs that the code no longer backed.

## Assumptions

### Where I departed from the challenge's schema

| Column | Challenge | Here | Why |
|---|---|---|---|
| `firms.balance_cents`, `payments.amount_cents` | `INTEGER` | `BIGINT` | A 32-bit integer caps a balance near $21.4M |
| `payments.id` | `INTEGER` | `BIGINT` | Room for the table to grow |
| `payments.description` | `TEXT` | `TEXT`, at most 500 characters | Free text needs a limit |
| `payments.created_at` | absent | added | Every movement of money should carry its time |

Everything else in the schema matches the challenge, including `firms.uuid`
as `TEXT`. The seed `INSERT` from the challenge works unchanged.

### Where the challenge is silent

1. At most 1000 payments in one request; more is `400`. This bounds the
   transaction, not memory: the list is counted after it is decoded (see
   "Smaller known gaps").
2. The request body is at most 4 MiB; more is `413`.
3. A malformed request is `400`: broken JSON, a missing field, an empty
   payment list, a bad amount or uuid.
4. A well-formed request that cannot be carried out is `422`: insufficient
   funds (from the challenge), an unknown firm, a payment to oneself.
5. A uuid is accepted only in the canonical 36-character form, in either case,
   and is lower-cased before it reaches the database.
6. An amount is digits, optionally a dot and one or two digits. `"5."`, `".5"`,
   signs, spaces and exponents are `400`.
7. A `description` with U+0000 or invalid UTF-8 is `400`.
8. Unknown JSON fields are ignored. With duplicate keys the last one wins
   (`encoding/json` behaviour).
9. Success is `201` with the body `{"status":"created"}`.
10. A credit that would overflow the payee's balance is `422`.
11. On a deadlock or serialization failure the transaction is retried, at most
    3 attempts in total.
12. The payment transaction has 5 seconds. If it does not finish, it is rolled
    back, nothing is written, and the answer is `503`.

## Possible improvements

### Deliberately not built

1. **Idempotency.** Repeating a request charges the payer twice. The fix is an
   idempotency key in a header. For the same reason a `500` after a failed
   commit means "outcome unknown": the payment may have been applied, and a
   retry may pay again.
2. **Authentication and authorization.**
3. **Migrations.** When the schema changes, the database is recreated with
   `docker compose down -v`.
4. **Indexes on `payments`.** Nothing reads the table by payer or payee yet.

### What I would do in a real system

1. **A double-entry ledger instead of updating a balance in place.** The
   challenge fixes a schema with a mutable `balance_cents`, so here `payments`
   acts as the journal and `balance_cents` as a cached balance. The gap is that
   opening balances come from the seed and not from entries, so a balance
   cannot be recomputed and reconciled from the journal alone. In a ledger
   every movement produces a debit and a credit, balances are derived from
   entries, and reconciliation runs regularly.
2. **UUID v7 for identifiers the service issues itself** (a public payment or
   batch id, an idempotency key). They are ordered by time and sit better in
   an index. Firm uuids come from outside and stay as they are.
3. **`sqlc` for queries.** With three queries it would be over-engineering; as
   the project grows it gives compile-time checking of SQL.
4. **A second body size limit on the load balancer,** on top of the one in code.

### Smaller known gaps

- The 1000-item limit is checked after the whole list is decoded. A 4 MiB
  body of tiny items can cost on the order of 100 MB before the `400`, so
  enough parallel requests of that kind can exhaust memory. The security
  review rated this as major; I left it open on purpose, because the fix is a
  streaming parser in the most sensitive code and the service has no
  authentication to begin with.
- No pool size, `lock_timeout` or `statement_timeout` is set; no rate limiting.
  The default `pgx` pool is small and shared by payments, reads and
  `/health`, so it is easy to occupy completely.
- The read endpoints have no pagination and no deadline of their own.
- The page can show stale balances when two table reloads overlap.
- `POST /bulk_payments` refuses a request whose `Origin` header differs from
  `Host` with `403`, so a page on another site cannot post a payment through
  a visitor's browser. This does not cover DNS rebinding or non-browser
  clients, and `Content-Type: application/json` is not required.
- Port 8080 is published on all host interfaces.
- The Go image tag is written in both `Makefile` and `Dockerfile`, and is
  pinned by tag, not by digest.
- A few test branches are not covered: "deadline expired just before commit",
  "commit survives a cancelled caller", a failed body read.

## How to run

Needs Docker with Compose.

```
docker compose up --build -d --wait
```

The app listens on `http://localhost:8080`. Database credentials default to
the values in `.env.example`. They are for local runs only and must be
replaced anywhere else.

Stop and delete the data: `docker compose down -v`.

## How to verify

### The sample request from the challenge

```
curl -i -X POST http://localhost:8080/bulk_payments -H 'Content-Type: application/json' --data-binary '{"payer_firm_uuid":"3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41","payments":[{"amount":"6250","payee_firm_uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","description":"Overflow returns, August 2026"},{"amount":"5800.5","payee_firm_uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","description":"Amended returns, August 2026"},{"amount":"1200.75","payee_firm_uuid":"8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10","description":"Bookkeeping cleanup, 3 clients"}]}'
```

Expected: `201 {"status":"created"}`. Balances afterwards:

```
curl -s http://localhost:8080/firms
```

| Firm | Before | After |
|---|---|---|
| Pinecrest CPA Group | 5000000 | 3674875 |
| Lopez Bookkeeping | 50000 | 170075 |
| Nair Tax Services | 200000 | 1405050 |

Send the same request three more times. The second and third succeed; the
fourth gets `422 {"error":"insufficient funds"}` and changes nothing.

### The page

Open `http://localhost:8080/`. It shows the firms with balances, a form with
the sample request and a `Send` button, and the 50 most recent payments.

### Tests

- `make check`: gofmt, `go vet`, tests that need no external service.
- `make test`: all tests. Needs Docker; it starts a throwaway PostgreSQL
  container and removes it afterwards.
- `make test GOTESTFLAGS='-race -count=5 -run Concurrent -v'`: the concurrency
  tests with the race detector, five times.
- `make vuln`: `govulncheck` on the pinned Go toolchain.

### Status codes

| Status | Meaning |
|---|---|
| 201 | stored |
| 400 | malformed request |
| 403 | `Origin` header present and not equal to `Host` |
| 405 | method other than `POST` |
| 413 | body larger than 4 MiB |
| 422 | payment to oneself, unknown firm, insufficient funds, or a payee balance that would overflow |
| 503 | the transaction did not finish within 5 seconds; nothing was written |
| 500 | internal failure; after a failed commit the outcome is unknown |

## How I worked with AI

I acted as the architect and the reviewer of last resort. I chose the stack,
the status codes, the limits and every departure from the challenge's schema;
I accepted or declined each review finding; and I gave the work to the agents
one task at a time. The agents wrote the code, the tests and the docs under
those decisions. `docs/task.md` marks every decision as mine `(user)` or the
lead agent's `(lead)`, so you can see exactly where the line was.

Tools:

- **Claude (chat).** Design discussion, and building the agent setup itself.
- **Claude Code (CLI)** with four agents defined in `.claude/agents/`:
  - `lead` (Claude Fable 5.2): records my decisions, writes a task spec, runs
    the others, runs the acceptance commands itself.
  - `worker` (Claude Sonnet): implements the spec, updates the docs, commits.
  - `reviewer` (Claude Fable 5.2): reviews the commit range without knowing the
    business task. Read-only.
  - `security` (Claude Fable 5.2): security review of the range. Read-only.

Where to look:

- `TEMPLATE.md`: how the setup works.
- `docs/task.md`: the brief, with every decision marked `(user)` or `(lead)`.
- `docs/tasks/`: one spec and one round-by-round log per task.
- `.claude/rule-packs/`: the rules the reviewer checks the code against.
- The commit history: fixes after review are separate commits, nothing is
  amended.

**This pipeline is over-engineered for a task of this size, and I know it.**
One agent in one session would have built this service faster. I used the full
setup here to show how I work with agents on larger, longer-lived projects,
not because this task needs it.

## Two questions

**How much time did you spend on this task?**

Less than 3h: about 2.5 hours. Roughly half an hour reading the challenge and
making the first decisions, 1.5 hours of agent runs that produced the code and
tests (tasks 001 to 009), and half an hour (+/-) of my own work on review, the
browser check and this README.

**How proud are you of your work?**

Fairly proud. The part I care about most, correctness under concurrent
requests from several instances, is solid and proven by tests rather than
argued. What keeps it from "very proud" is the data model: I would much rather
have built a real double-entry ledger than update balances in place, but the
challenge fixes the schema and the time, so that stays in "Possible
improvements".
