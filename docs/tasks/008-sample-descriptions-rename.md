# 008: Sample descriptions from the challenge; rename `internal/ledger`

Track: fast
Basis: `docs/task.md` (Decisions); spec 007

Task:

1. The sample request in the page's textarea (`internal/httpapi/index.html`)
   and every copy of the sample request in `README.md` and
   `docs/architecture.md` use exactly these descriptions, in this order:
   - amount `6250`: `Overflow returns, August 2026`
   - amount `5800.5`: `Amended returns, August 2026`
   - amount `1200.75`: `Bookkeeping cleanup, 3 clients`
   Uuids and amounts stay as they are. The descriptions `Quarterly tax filing`
   and `Advisory retainer` must not remain in the page, `README.md` or
   `docs/architecture.md`. Tests may keep their own test data, except a test
   that asserts the page's sample.
2. Rename the package `internal/ledger` to `internal/query` (directory,
   package name, imports, identifiers and comments that say "ledger"). Use
   `git mv` so history follows. No behaviour change. Update Layout in
   `conventions`, `README.md` and `docs/architecture.md`.

Don't touch:

- Rules and Invariants in `.claude/skills/conventions/SKILL.md`.
- `docs/task.md`, `docs/tasks/`, `docs/input/`, `.claude/` other than the
  worker-owned sections of `conventions`.
- Any behaviour, any open MINOR finding, the schema.

Done when:

1. `make check` exits 0; `make test` exits 0.
2. `grep -rni 'ledger' --include='*.go' --include='*.md' --include='*.html' --include=Makefile . | grep -v -e '^./docs/tasks/' -e '^./docs/task.md'`
   prints nothing; `ls internal/query` lists the package files and
   `internal/ledger` does not exist.
3. `grep -rn -e 'Quarterly tax filing' -e 'Advisory retainer' README.md docs/architecture.md internal/httpapi/index.html`
   prints nothing; `grep -c -e 'Overflow returns, August 2026' -e 'Amended returns, August 2026' README.md internal/httpapi/index.html`
   prints at least `2` for each file.
4. `docker compose down -v; docker compose up --build -d --wait` exits 0. The
   textarea content taken from `curl -s http://localhost:8080/` and posted
   unchanged to `POST /bulk_payments` returns `201`;
   `curl -s http://localhost:8080/payments` lists the three descriptions
   above; `curl -s http://localhost:8080/firms` shows `3674875`, `170075`,
   `1405050`.
5. The `Content-Security-Policy` hashes of `GET /` equal the SHA-256 of the
   page's inline script and style.
6. `docker compose down -v` exits 0.
