# Firm Payments

A web service for the TaxDome "Firm Payments" challenge: bulk payments from one
firm to many firms. The service is currently a skeleton: it starts, connects to
PostgreSQL, creates the schema with the seed firms, and answers `GET /health`.
Payments are not implemented yet.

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

## Verify

- `make check`: gofmt, `go vet`, tests that need no external service.
- `make test`: all tests. Needs Docker: it starts a throwaway PostgreSQL
  container on a free local port and removes it afterwards.

## Assumptions

- Money columns are `BIGINT` cents (the challenge's `INTEGER` caps a balance
  near $21.4M); `firms.uuid` is `TEXT` (the database does not check
  its format and no code validates it yet; the only writer is the seed); `payments.id` is `BIGINT`;
  `payments.description` is limited to 500 characters; `payments` has
  `created_at`.
