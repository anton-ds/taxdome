# 007: Shutdown limit; `GET /firms`, `GET /payments`, the page on `GET /`

Track: full
Basis: `docs/task.md` (Decisions; seed data); `cmd/app/main.go`,
`internal/httpapi`; `.claude/skills/conventions/SKILL.md` (Rules, in
particular H-1, H-4..H-10, P-2, PG-7)

Task:

1. Shutdown limit. In `cmd/app/main.go` the graceful shutdown limit equals
   `writeTimeout` (20 seconds today), taken from that constant and not written
   as its own literal; say why in the comment (a request may legitimately run
   that long). In `docker-compose.yml` give the `app` service
   `stop_grace_period: 25s`, so Docker does not kill the process before the
   limit. Mention both in `docs/architecture.md`.
2. `GET /firms`: `200`, body
   `{"firms":[{"id":1,"name":"...","uuid":"...","balance_cents":5000000}]}`,
   all firms ordered by `id`. `id` and `balance_cents` are JSON numbers.
3. `GET /payments`: `200`, body
   `{"payments":[{"id":9,"payer_firm_id":1,"payee_firm_id":2,"amount_cents":120075,"description":"...","created_at":"2026-12-01T00:15:30Z"}]}`,
   the last `50` payments, newest first (`ORDER BY id DESC LIMIT 50`).
   `created_at` is RFC 3339 in UTC. An empty table gives `{"payments":[]}`,
   never `null`.
4. Both endpoints: thin handlers (H-1) over read queries that live outside
   `httpapi`; parameters only (PG-7); no transaction needed; a database
   failure is `500` with a generic message, the cause logged (H-6);
   `application/json`; any method other than `GET` (and `HEAD` if the router
   gives it for free) is `405` in the error shape. No query parameters, no
   pagination.
5. `GET /`: one static HTML document, embedded in the binary, served as
   `text/html; charset=utf-8` (P-2). Only the exact path `/`; every other
   unknown path stays a JSON `404`. No framework, no build step, no external
   resource of any kind (no CDN, fonts, images or analytics): plain HTML, CSS
   and JavaScript, which may be inline in the document.
   Response headers: `X-Content-Type-Options: nosniff` and a
   `Content-Security-Policy` with `default-src 'none'`, `connect-src 'self'`,
   `base-uri 'none'`, `form-action 'none'`, `frame-ancestors 'none'`, and
   script and style sources that do not use `'unsafe-inline'` for scripts
   (hashes computed from the embedded document, or your equivalent).
6. The page, all text in English:
   - title and top heading `Firm Payments`;
   - two panels side by side, each about half the width: left `Firms`, right
     `Bulk payment`; below them one full-width panel `Recent payments`. On a
     narrow window (under about 800px) the panels stack in that order;
   - `Firms`: a table with the columns `ID`, `Name`, `UUID`, `Balance`. The
     balance is shown in dollars with two decimals and thousands separators,
     for example `$36,748.75`, computed from `balance_cents` with integer
     arithmetic (no division that produces fractions of a cent);
   - `Bulk payment`: a `textarea` (monospace, about 16 rows) prefilled with
     the sample request from the challenge, pretty-printed; take it verbatim
     from `docs/input/TA_Firm_Payments.pdf` (payer Pinecrest
     `3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41`; `6250` and `5800.5` to Nair
     `e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25`, `1200.75` to Lopez
     `8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10`). A button `Send`. Under it a
     block that shows the HTTP status code and the raw response body of the
     last send, for every status, or a line `Request failed` when the request
     did not reach the server;
   - `Send` posts the textarea content unchanged as the body of
     `POST /bulk_payments` with `Content-Type: application/json`. The button
     is disabled while the request is in flight. After every answer, success
     or not, both tables are reloaded;
   - `Recent payments`: a table with the columns `ID`, `Time`, `Payer`,
     `Payee`, `Amount`, `Description`. Payer and payee show the firm's name,
     resolved from the firms list (the id when the name is not known). Amount
     in the same dollar format. An empty list shows the line
     `No payments yet`;
   - both tables load when the page opens. If loading fails the panel shows
     `Could not load` instead of a table;
   - every value that comes from the server (names, uuids, descriptions,
     response bodies, error messages) is put into the page as text
     (`textContent` or text nodes), never as HTML (H-9). The script must not
     use `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`,
     `eval` or `new Function` at all.
7. Tests:
   - handler tests (H-10) for `GET /firms` and `GET /payments`: `200` with
     the exact JSON shape, the empty payments list as `[]`, `500` with a
     generic body, `405`;
   - a handler test for `GET /`: `200`, the content type, both security
     headers, and the three panel headings in the body; and that
     `GET /nope` is still a JSON `404`;
   - integration tests against a real PostgreSQL: firms come ordered by `id`;
     with `60` payments in the table the endpoint's query returns the `50`
     newest, newest first.
8. Docs in the same commits: `README.md` (the page at
   `http://localhost:8080/`, the two endpoints), `docs/architecture.md`, the
   worker-owned sections of `conventions`.

Don't touch:

- Rules and Invariants in `.claude/skills/conventions/SKILL.md`.
- `docs/task.md`, `docs/tasks/`, `docs/input/`, `.claude/` other than the
  worker-owned sections of `conventions`.
- `internal/db/schema.sql` (no indexes), `internal/payreq`,
  `internal/bulkpay`, the behaviour of `POST /bulk_payments` and `/health`.
- The open MINOR findings of earlier tasks: they are not to be fixed.
- No authentication, no pagination, no filters, no editing of firms, no
  auto-refresh timer, no dark mode or other extras on the page.
- The full README (approach, assumptions, improvements, closing answers) is a
  later task.

Done when:

`PSQL`, `SAMPLE` and `BAL` are as in spec 004.

1. `make check` exits 0; `make test` exits 0; `make vuln` exits 0.
2. `grep -n -i 'shutdown' cmd/app/main.go` shows the limit taken from
   `writeTimeout`; `docker compose config | grep stop_grace_period` prints
   `25s`.
3. `docker compose down -v; docker compose up --build -d --wait` exits 0.
4. `curl -s -i http://localhost:8080/firms` returns `200`,
   `Content-Type: application/json`, body exactly
   `{"firms":[{"id":1,"name":"Pinecrest CPA Group","uuid":"3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41","balance_cents":5000000},{"id":2,"name":"Lopez Bookkeeping","uuid":"8b2e4c71-0d3a-4f6e-b1c9-5a7d2e9f4c10","balance_cents":50000},{"id":3,"name":"Nair Tax Services","uuid":"e5f18b3c-2a9d-4c07-8e6b-1d4a7f9c3b25","balance_cents":200000}]}`
   (a trailing newline is fine).
5. `curl -s http://localhost:8080/payments` prints `{"payments":[]}`.
6. After one `POST SAMPLE` (`201`): `curl -s http://localhost:8080/payments`
   lists three payments with ids `3`, `2`, `1` in that order, amounts
   `120075`, `580050`, `625000`, and a `created_at` ending in `Z`;
   `curl -s http://localhost:8080/firms` shows `3674875`, `170075`,
   `1405050`.
7. After `PSQL "INSERT INTO payments (payer_firm_id, payee_firm_id, amount_cents, description) SELECT 1, 2, 1, 'n' || g FROM generate_series(1, 60) g"`,
   `curl -s http://localhost:8080/payments` holds exactly `50` payments, the
   first with id `63` and the last with id `14`.
8. `curl -s -i http://localhost:8080/` returns `200`,
   `Content-Type: text/html; charset=utf-8`, `X-Content-Type-Options: nosniff`
   and a `Content-Security-Policy` that contains `default-src 'none'` and no
   `'unsafe-inline'` in `script-src`; the body contains `Firms`,
   `Bulk payment`, `Recent payments`, `Send`, `<textarea` and the uuid
   `3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41`, and no `http://` or `https://`
   reference to another host.
9. `curl -s http://localhost:8080/ | grep -cE 'innerHTML|outerHTML|insertAdjacentHTML|document\.write|eval\(|new Function'`
   prints `0`.
10. After `PSQL "UPDATE firms SET name = '<img src=x onerror=alert(1)>' WHERE id = 2"`,
    `curl -s http://localhost:8080/firms` returns the name inside a JSON
    string with `<` and `>` escaped or intact as JSON text, and the response
    is still `application/json` with `nosniff` not required; the page's own
    source (step 8) is unchanged by it.
11. `curl -s -i -X POST http://localhost:8080/firms` and
    `curl -s -i -X DELETE http://localhost:8080/payments` return `405` in the
    error shape; `curl -s -i http://localhost:8080/nope` returns a JSON `404`.
12. `docker compose down -v` exits 0.
13. By hand, in a browser (the lead reports it to the user as the manual
    check): the page shows the three panels, `Send` gives `201` and both
    tables change, and the firm renamed in step 10 shows its name as literal
    text with no alert.
