# 006: Write timeout, pinned Go image, "outcome unknown" docs

Track: full
Basis: `docs/task.md` (Decisions); spec 005; `cmd/app/main.go`,
`internal/bulkpay`, `Dockerfile`; `.claude/skills/conventions/SKILL.md`

Task:

1. `WriteTimeout`. The server's write timeout starts when the request headers
   have been read, so it must cover reading the body, the execution deadline
   and the commit. Set it to `ReadTimeout` + the execution deadline +
   `bulkpay`'s commit limit + a margin of `3` seconds, which is `20` seconds
   with today's values (10 + 5 + 2 + 3). Compute it from those values in
   code, not as a separate literal, so that changing one of them cannot break
   the relation. Correct the comments in `cmd/app/main.go` and the text in
   `docs/architecture.md` that claimed the deadline only had to stay below the
   write timeout. Leave `ReadTimeout`, the deadline and the commit limit as
   they are.
2. Pinned build image.
   - Find the latest patch release of Go 1.26 (from the official Go downloads
     or the official Docker image tags, not from memory) and pin the build
     stage of the `Dockerfile` to that exact tag, `golang:1.26.N-alpine`. No
     floating `1.26` tag anywhere in the repository.
   - Bring `go.mod` in line if it names an older 1.26 patch as `go` or
     `toolchain`.
   - Add a make target `vuln` that runs `govulncheck ./...` with exactly that
     toolchain (for example inside the pinned image, with the source mounted
     read-only) and exits non-zero when it reports a vulnerability that the
     code reaches. Record it under Commands in `conventions`, and the exact
     image tag under Libraries.
   - `make vuln` must report no vulnerability that involves
     `http.MaxBytesReader` (the earlier scan on go1.26.1 named
     `GO-2026-6859`). If the latest 1.26 patch still has it, or `make vuln`
     reports any other vulnerability the code reaches, stop and report; do
     not work around it and do not change the Go minor version.
3. "Outcome unknown". In `README.md` and `docs/architecture.md` state, where
   the status codes are described: a `500` that follows a failed or timed-out
   commit means the outcome is unknown, the payment may or may not have been
   applied; a client that retries may pay twice; the cure is an idempotency
   key, which this service does not have. Use the words `outcome unknown`.
   `503` (`request timed out`) keeps meaning "nothing was written".
4. Review leftovers:
   - `docs/architecture.md` and the matching comment in
     `internal/bulkpay/bulkpay.go`: the detached rollback is a real rollback
     only when the context ended between statements. When the deadline hits
     while a statement is waiting (the usual case, a lock wait), the driver
     cancels the query and closes the connection and the server rolls the
     transaction back; each such timeout costs one pool connection. Say that.
   - `internal/bulkpay/bulkpay.go`: the timeout error keeps its cause in the
     chain: wrap with `%w` for both the timeout sentinel and the cause, so
     `errors.Is(err, context.DeadlineExceeded)` holds. Add a test assertion.
     The status mapping must not change: still `503`.
5. Docs in the same commits as the code they describe.

Don't touch:

- Rules and Invariants in `.claude/skills/conventions/SKILL.md`, and the
  Stack section (the lead wrote the pin there).
- `docs/task.md`, `docs/tasks/`, `docs/input/`, `.claude/` other than the
  worker-owned sections of `conventions`.
- `internal/db/schema.sql`, `internal/payreq`, the locking strategy, the
  retry policy, the deadline and commit limit values.
- The runtime image and the `postgres:16.12-alpine3.22` image.
- No idempotency key: it is documented as the cure, not built.

Done when:

`N` is the patch number the worker pinned and reported. `PSQL`, `SAMPLE`,
`POST` and `BAL` are as in spec 004.

1. `make check` exits 0; `make test` exits 0.
2. `grep -rn 'golang:1\.26' --include=Dockerfile --include='*.yml' --include=Makefile --include='*.md' . | grep -v docs/tasks`
   shows only the tag `golang:1.26.N-alpine`.
3. The official source of Go releases lists `go1.26.N` as the newest 1.26
   release (`curl -s 'https://go.dev/dl/?mode=json&include=all'` filtered for
   stable `go1.26.` versions).
4. `make vuln` exits 0 and its output names neither `MaxBytesReader` nor
   `GO-2026-6859`.
5. `docker compose down -v; docker compose build --pull && docker compose up -d --wait`
   exits 0. The application binary copied out of the `app` container
   (`docker compose cp`) reports `go1.26.N` under `go version <file>`.
6. `POST SAMPLE` returns `201`; `BAL` prints `1|3674875`, `2|170075`,
   `3|1405050`.
7. With a `psql` session holding the payer's row for 8 seconds (as in spec
   005 step 6), `POST SAMPLE` returns `503` `{"error":"request timed out"}`
   after about 5 seconds; `BAL` is unchanged afterwards.
8. `grep -n 'WriteTimeout' cmd/app/main.go` shows it computed from the read
   timeout, the deadline and the commit limit; no bare `10 * time.Second`
   remains for it.
9. `grep -il 'outcome unknown' README.md docs/architecture.md` prints both
   files, and both mention an idempotency key next to it.
10. `grep -n '%w: %w' internal/bulkpay/bulkpay.go` shows the timeout wrap.
11. `docker compose down -v` exits 0.
