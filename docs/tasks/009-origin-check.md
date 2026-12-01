# 009: Refuse cross-origin `POST /bulk_payments`

Track: full
Basis: `docs/task.md` (Decisions, "API and status codes"); `internal/httpapi`

Task:

1. In the `POST /bulk_payments` handler, before the body is read:
   - no `Origin` header: go on as today;
   - an `Origin` header whose host and port equal the request's `Host`
     header, compared case-insensitively: go on as today. Only host and port
     are compared, not the scheme. An `Origin` without a port equals a `Host`
     without a port; do not add default ports to either side;
   - anything else, including `Origin: null`, an empty value, several
     `Origin` headers, and a value that does not parse as `scheme://host[:port]`
     with nothing after it: `403`, body
     `{"error":"cross-origin request refused"}`, `application/json`. The body
     is not read, the use case is not called, nothing is written.
   The refusal is logged at Warn with the `Origin` and `Host` values, never
   at Error.
2. No `Content-Type` requirement and no `415`: a `curl` request without
   extra headers must work exactly as it does today. No CORS headers, no
   `OPTIONS` handling, no configuration variable or allow-list. `GET`
   endpoints, `/health` and the page are not touched.
3. Tests in `internal/httpapi` (H-10), table-driven: no `Origin` (`201`);
   same host and port (`201`); same host in another letter case (`201`);
   other host (`403`); same host, other port (`403`); `null` (`403`); empty
   value (`403`); garbage such as `http://` and `localhost:8080/x` (`403`);
   two `Origin` headers (`403`). Every `403` case asserts the exact body and
   that the use case was not called.
4. Docs in the same commit: `docs/architecture.md` (the status table gets the
   `403` row; a short paragraph on what the check stops and what it does not:
   it stops a web page on another origin from posting through a visitor's
   browser; it does not stop DNS rebinding or a non-browser client, which
   needs authentication).

Don't touch:

- `README.md`: the user writes it. In your report list the exact lines of
  `README.md` that no longer match the code after this change, and what they
  should say.
- Rules and Invariants in `.claude/skills/conventions/SKILL.md`.
- `docs/task.md`, `docs/tasks/`, `docs/input/`, `.claude/` other than the
  worker-owned sections of `conventions`.
- `internal/payreq` (no streaming count of list items), `internal/bulkpay`,
  `internal/query`, the schema, the page `index.html`.
- Any other open finding.

Done when:

`PSQL`, `SAMPLE` and `BAL` are as in spec 004; `POST <body>` here is
`curl -s -i -X POST http://localhost:8080/bulk_payments --data-binary <body>`
with no other header unless one is named.

1. `make check` exits 0; `make test` exits 0.
2. `docker compose down -v; docker compose up --build -d --wait` exits 0.
3. `POST SAMPLE` (no headers at all) returns `201`; `BAL` prints `1|3674875`,
   `2|170075`, `3|1405050`.
4. `POST SAMPLE` with `-H 'Origin: http://localhost:8080'` returns `201`;
   with `-H 'Origin: http://LOCALHOST:8080'` returns `201`. `BAL` prints
   `1|1024625`, `2|410225`, `3|3815150`.
5. Each of these returns `403`, `Content-Type: application/json`, body
   `{"error":"cross-origin request refused"}`:
   `-H 'Origin: http://evil.example'`, `-H 'Origin: http://localhost:9999'`,
   `-H 'Origin: null'`, `-H 'Origin: http://localhost:8080/x'`. After all
   four, `BAL` is unchanged from step 4 and
   `PSQL "SELECT count(*) FROM payments"` prints `9`.
6. `docker compose logs app` shows the four refusals at a level below error
   and no line at error level for them.
7. `curl -s -i http://localhost:8080/firms -H 'Origin: http://evil.example'`
   still returns `200`.
8. `git diff --stat BASE..HEAD -- README.md internal/payreq internal/bulkpay internal/query internal/db internal/httpapi/index.html`
   prints nothing.
9. `docker compose down -v` exits 0.
10. By hand, in a browser (the user's check): the page at
    `http://localhost:8080/` still sends a payment and gets `201`.
