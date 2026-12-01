# 004: `POST /bulk_payments`

Track: full
Basis: `docs/task.md` (What we are building, Constraints, Decisions);
`.claude/skills/conventions/SKILL.md` (all Rules and Invariants);
`internal/payreq` (spec 003)

Task:

1. `internal/payreq`: reject invalid UTF-8 as malformed.
   - A body whose bytes are not valid UTF-8 is malformed.
   - A JSON string holding a lone surrogate escape (for example `"\ud800"`)
     in any of the fields the parser reads is malformed.
   - A string that really contains the character U+FFFD, sent as valid UTF-8
     or as the escape `�`, is still accepted and returned unchanged.
   - Unit tests for all three. Duplicate JSON keys stay as they are: the last
     one wins, no code change.
2. A use case, separate from the HTTP handler (H-1), that executes a validated
   request from `payreq` against PostgreSQL. In one transaction (PG-1, PG-2):
   1. Lock every firm of the request, payer and all payees, in one statement
      selected by `uuid`, `ORDER BY id ... FOR UPDATE` (PG-4).
   2. If any uuid of the request matched no firm: unknown firm, roll back.
   3. On the locked values (PG-5, M-6): if the payer's `balance_cents` is less
      than the request total: insufficient funds, roll back. If the credits to
      any payee would push its balance past the `int64` range: balance
      overflow, roll back.
   4. Insert all payments in one batch, one row per payment of the request in
      request order (PG-6, M-7): `payer_firm_id`, `payee_firm_id`,
      `amount_cents`, `description`.
   5. Update the balances without a round trip per firm (PG-6): the payer is
      debited the total, each payee is credited the sum of its payments.
   6. Commit.
   Parameters only, no SQL built from request data (PG-7). Nothing but
   database work between begin and commit (PG-3). The transaction is retried
   only on SQLSTATE `40001` and `40P01`, at most `3` attempts in total (PG-8).
   No mutex, cache or other in-process state takes part in correctness
   (PG-10, H-8).
3. `POST /bulk_payments` in `internal/httpapi`, a thin handler (H-1):
   - the body is limited to `4194304` bytes (H-2); a larger body is `413`;
   - `payreq` malformed: `400`; `payreq` unprocessable (payment to oneself):
     `422`;
   - unknown firm: `422`; insufficient funds: `422`; balance overflow: `422`;
     in all three no row is written and no balance changes (M-I3);
   - success: `201`, body `{"status":"created"}`;
   - any other failure, including retries exhausted: `500` with a generic
     message; the cause is logged, never sent (H-6).
   Every response is `application/json`; errors have the shape
   `{"error":"<message>"}` (H-4). Domain errors are mapped to status codes in
   one place (H-5). Messages for `400` come from `payreq`. The `422` messages
   are `insufficient funds`, `unknown firm: <uuid>` (the lower-cased uuid from
   the request) and a fixed text of your choice for self-payment and balance
   overflow. No message reveals a balance.
4. Tests:
   - handler tests without a database (H-10): `201`, and each rejection:
     `400`, `413`, `422` for self-payment, unknown firm, insufficient funds
     and balance overflow, and `500` with a generic body;
   - integration tests against a real PostgreSQL (`integration` tag): the
     sample request from the brief ends with balances `3674875`, `170075`,
     `1405050` and three payment rows with the right payer, payee, amount and
     description; the same payee in several payments is credited the sum;
     insufficient funds, unknown firm and balance overflow each leave balances
     and the `payments` table unchanged;
   - a concurrency test against a real PostgreSQL (PG-11) that runs many
     requests at once through separate connections, including requests that
     lock overlapping firms in opposite payer/payee roles, and asserts
     invariants, not timing: no balance below zero (M-I1), the sum of all
     balances unchanged (M-I2), each firm's balance equal to its start plus
     the committed payments in the `payments` table, and the number of
     accepted requests no more than the payer could afford.
5. Docs in the same commits: `README.md` (how to send the sample request with
   `curl` and what to expect; under the existing assumptions or a "Known
   behaviour" heading: duplicate JSON keys are accepted and the last one
   wins), `docs/architecture.md` (the flow of a request, the locking order and
   why, the status code table), and the worker-owned sections of
   `conventions`.

Don't touch:

- Rules and Invariants in `.claude/skills/conventions/SKILL.md`.
- `docs/task.md`, `docs/tasks/`, `docs/input/`, `.claude/` other than the
  worker-owned sections of `conventions`.
- `internal/db/schema.sql`: the schema and the seed stay exactly as they are.
  No indexes, no new columns or constraints, no startup check of column
  types.
- The validation rules of `payreq` other than step 1.
- No idempotency keys, no authentication or authorization, no rate limiting,
  no endpoints other than `POST /bulk_payments`.
- The full README (approach, improvements, the two closing answers) is a
  later task.

Done when:

`PSQL "<sql>"` stands for
`docker compose exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "<sql>"'`.
`SAMPLE` is this body:

```json
{"payer_firm_uuid":"3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41","payments":[{"amount":"6250","payee_firm_uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","description":"Quarterly tax filing"},{"amount":"5800.5","payee_firm_uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","description":"Advisory retainer"},{"amount":"1200.75","payee_firm_uuid":"8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10","description":"Bookkeeping cleanup, 3 clients"}]}
```

`POST <body>` stands for
`curl -s -i -X POST http://localhost:8080/bulk_payments -H 'Content-Type: application/json' --data-binary <body>`.
`BAL` stands for `PSQL "SELECT id, balance_cents FROM firms ORDER BY id"`.

1. `make check` exits 0.
2. `docker compose down -v; docker compose up --build -d --wait` exits 0.
3. `POST SAMPLE` returns `201`, `Content-Type: application/json`, body
   `{"status":"created"}`.
4. `BAL` prints `1|3674875`, `2|170075`, `3|1405050`.
   `PSQL "SELECT payer_firm_id, payee_firm_id, amount_cents, description FROM payments ORDER BY id"`
   prints `1|3|625000|Quarterly tax filing`, `1|3|580050|Advisory retainer`,
   `1|2|120075|Bookkeeping cleanup, 3 clients`.
5. `POST SAMPLE` twice more returns `201` both times. `BAL` prints
   `1|1024625`, `2|410225`, `3|3815150`.
6. `POST SAMPLE` a fourth time returns `422`, body
   `{"error":"insufficient funds"}`. `BAL` prints the same three lines as in
   step 5; `PSQL "SELECT count(*) FROM payments"` prints `9`.
7. `SAMPLE` with the first payee replaced by
   `00000000-0000-4000-8000-000000000000` returns `422`, body
   `{"error":"unknown firm: 00000000-0000-4000-8000-000000000000"}`; the
   payment count is still `9`.
8. Each returns the status named, a body of the shape `{"error":"..."}` and
   leaves the payment count at `9`:
   - `SAMPLE` with `"5800.5"` replaced by `"1.234"`: `400`;
   - `{"payer_firm_uuid":"3F1C9A2E-7B4D-4C1E-9A55-2D8E6F0B7C41","payments":[{"amount":"1","payee_firm_uuid":"3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41","description":""}]}`:
     `422`;
   - a body of the single byte `0xff`: `400`;
   - a body of `4194305` bytes: `413`;
   - `curl -s -i http://localhost:8080/bulk_payments` (a `GET`): `405`.
9. Concurrency across the real stack: after
   `docker compose down -v; docker compose up -d --wait`, ten `POST SAMPLE`
   sent in parallel (`xargs -P 10`) give exactly three `201` and seven `422`;
   `BAL` prints `1|1024625`, `2|410225`, `3|3815150`; the payment count is
   `9`.
10. `make test` exits 0.
11. `docker compose down -v` exits 0.
