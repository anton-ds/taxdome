# Firm Payments

A web service for the TaxDome "Firm Payments" challenge: bulk payments from one
firm to many firms. It starts, connects to PostgreSQL, creates the schema with
the seed firms, and answers `GET /health`, `POST /bulk_payments`, `GET /firms`
and `GET /payments`; it also serves a one-page UI.

## Run

Needs Docker with Compose.

```
docker compose up --build        # foreground
docker compose up --build -d --wait   # background, returns when both services are healthy
```

The app listens on `http://localhost:8080`. Development database credentials
default to the values in `.env.example`; copy it to `.env` to change them.

```
curl -i http://localhost:8080/health
# 200 {"status":"ok"}   or   503 {"error":"service unavailable"} when the database is down
```

Stop and delete the data: `docker compose down -v`. A volume created by an
older schema is not migrated: drop it with `docker compose down -v` before
starting.

## The page

Open `http://localhost:8080/`. It shows the firms and their balances, a form
with the sample bulk payment request (edit it and press `Send`; the HTTP status
and raw response are shown under the button) and the 50 most recent payments.
Both tables reload after every send.

## Read endpoints

- `GET /firms`: `{"firms":[{"id":1,"name":"...","uuid":"...","balance_cents":5000000}]}`,
  all firms ordered by `id`.
- `GET /payments`: `{"payments":[{"id":9,"payer_firm_id":1,"payee_firm_id":2,"amount_cents":120075,"description":"...","created_at":"2026-12-01T00:15:30Z"}]}`,
  the last 50 payments, newest first; `{"payments":[]}` when there are none.

Both take no parameters; a method other than `GET` or `HEAD` is `405`.

## Send a bulk payment

```
curl -i -X POST http://localhost:8080/bulk_payments -H 'Content-Type: application/json' --data-binary '{"payer_firm_uuid":"3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41","payments":[{"amount":"6250","payee_firm_uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","description":"Overflow returns, August 2026"},{"amount":"5800.5","payee_firm_uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","description":"Amended returns, August 2026"},{"amount":"1200.75","payee_firm_uuid":"8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10","description":"Bookkeeping cleanup, 3 clients"}]}'
# 201 {"status":"created"}
```

On a fresh database the balances become 3674875, 170075 and 1405050 cents
(`docker compose exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "SELECT id, balance_cents FROM firms ORDER BY id"'`).
Sent a fourth time, the same request gets `422 {"error":"insufficient funds"}`
and changes nothing.

| Status | Meaning |
|---|---|
| 201 | stored; `{"status":"created"}` |
| 400 | malformed request (bad JSON or UTF-8, bad field, more than 1000 or no payments) |
| 405 | method other than `POST` |
| 413 | body larger than 4194304 bytes |
| 422 | payment to oneself, unknown firm, insufficient funds, or a payee balance that would overflow |
| 503 | the request did not finish within 5 seconds (for example a locked row); nothing was written; `{"error":"request timed out"}` |
| 500 | internal failure; the cause is only in the log |

A `500` that follows a failed or timed-out commit means the
**outcome unknown**: the payment may or may not have been applied, and a client that
retries may pay twice. The cure is an idempotency key, which this service does
not have. `503` still means nothing was written.

Errors are `{"error":"<message>"}`. Details: `docs/architecture.md`.

## Verify

- `make check`: gofmt, `go vet`, tests that need no external service.
- `make vuln`: `govulncheck ./...` with the pinned Go toolchain inside
  Docker; fails when the code reaches a known vulnerability.
- `make test`: all tests. Needs Docker: it starts a throwaway PostgreSQL
  container on a free local port and removes it afterwards. Extra `go test`
  flags go in `GOTESTFLAGS`, for example
  `make test GOTESTFLAGS='-race -count=5 -run Concurrent -v'`.

## Assumptions

- Money columns are `BIGINT` cents (the challenge's `INTEGER` caps a balance
  near $21.4M); `firms.uuid` is `TEXT` (the database does not check
  its format; the request parser validates it); `payments.id` is `BIGINT`;
  `payments.description` is limited to 500 characters; `payments` has
  `created_at`.

## Known behaviour

- Duplicate JSON keys are accepted and the last one wins (`encoding/json`
  behaviour).
