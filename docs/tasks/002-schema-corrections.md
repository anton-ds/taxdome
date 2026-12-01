# 002: Schema corrections

Track: full
Basis: `docs/task.md` (Decisions); `internal/db/schema.sql`;
`.claude/skills/conventions/SKILL.md` (Rules, Invariants)

Task:

1. In `internal/db/schema.sql` change exactly these three things:
   - `firms.uuid`: type `TEXT` instead of `UUID`. It stays `NOT NULL` and
     `UNIQUE`. No format check in the database: the format is validated in
     code by a later task.
   - `payments.id`: type `BIGINT` instead of `INTEGER`. It stays a
     database-generated identity primary key.
   - `payments.description`: add a check that it is at most `500` characters
     (characters, not bytes). It stays `TEXT NOT NULL`.
2. Everything else in the schema and the seed stays as it is, including
   `payments.created_at` and the `BIGINT` money columns.
3. No in-place migration. A database created by the older schema is dropped
   with `docker compose down -v`; `schema.sql` only has to be correct on a
   fresh database and stay idempotent on a database it created itself.
4. Tests against a real PostgreSQL (behind the `integration` tag), added to or
   adjusted in the existing schema tests:
   - a `description` of 500 characters is accepted, one of 501 is rejected
     with a check violation; use multi-byte characters in at least one case to
     prove the limit counts characters;
   - a second firm with an existing `uuid` is rejected with a unique
     violation;
   - `firms.uuid` is `text` and `payments.id` is `bigint`.
   Fix any existing test or code that relied on the `UUID` column type.
5. Docs in the same commits: update every place in `README.md`,
   `docs/architecture.md` and the worker-owned sections of `conventions` that
   describes these columns. If `README.md` or `docs/architecture.md` says how
   to run the system, state there that a volume created before this change
   must be dropped with `docker compose down -v`.

Don't touch:

- Rules and Invariants in `.claude/skills/conventions/SKILL.md`.
- `docs/task.md`, `docs/tasks/`, `docs/input/`, `.claude/` other than the
  worker-owned sections of `conventions`.
- Any other column, type, name or constraint of the schema. The schema is the
  user's decision; if you think something else should change, say so in your
  report and do not change it.
- No payment endpoint, no request validation, no UUID parsing code: that is a
  later task.

Done when:

Below, `PSQL "<sql>"` stands for
`docker compose exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "<sql>"'`.

1. `make check` exits 0.
2. `docker compose down -v; docker compose up --build -d --wait` exits 0.
3. `PSQL "SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_name IN ('firms','payments') ORDER BY 1, 2"`
   prints exactly:
   ```
   firms|balance_cents|bigint
   firms|id|integer
   firms|name|text
   firms|uuid|text
   payments|amount_cents|bigint
   payments|created_at|timestamp with time zone
   payments|description|text
   payments|id|bigint
   payments|payee_firm_id|integer
   payments|payer_firm_id|integer
   ```
4. `PSQL "SELECT id, name, balance_cents, uuid FROM firms ORDER BY id"` prints
   exactly:
   ```
   1|Pinecrest CPA Group|5000000|3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41
   2|Lopez Bookkeeping|50000|8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10
   3|Nair Tax Services|200000|e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25
   ```
5. `PSQL "INSERT INTO firms (id, name, balance_cents, uuid) VALUES (4, 'Dup', 0, '3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41')"`
   fails with a unique constraint violation.
6. `PSQL "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) VALUES (1, 2, 100, repeat('я', 501))"`
   fails with a check constraint violation; the same statement with
   `repeat('я', 500)` succeeds (`INSERT 0 1`).
7. `docker compose down && docker compose up -d --wait` exits 0 (the schema
   runs again on the existing database), and the query of step 4 still prints
   the same 3 rows.
8. `curl -s -i http://localhost:8080/health` returns `200` and
   `{"status":"ok"}`.
9. `make test` exits 0.
10. `docker compose down -v` exits 0.
