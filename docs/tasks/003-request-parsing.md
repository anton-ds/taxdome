# 003: Bulk payment request parsing and validation

Track: normal
Basis: `docs/task.md` (What we are building, Decisions);
`.claude/skills/conventions/SKILL.md` (Rules M-1..M-4, H-2, H-3, P-1, GO-*)

Task:

Pure logic, no database and no HTTP. Pick the package (under `internal/`), the
names and the signatures yourself and record the package under Layout in
`conventions`.

1. A function that takes the raw JSON body of a bulk payment request and
   returns either a validated request or an error. The body has this shape:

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

   The validated request holds: the payer uuid (lower case), the payments in
   request order, each with the payee uuid (lower case), the amount in cents
   as `int64` and the description unchanged, and the total of all amounts in
   cents as `int64`.
2. Errors fall into exactly two kinds that a caller can tell apart with
   `errors.Is` or `errors.As`: **malformed** (a later task maps it to `400`)
   and **unprocessable** (later `422`). This task does no mapping to status
   codes. Every error message is safe to show to a client, names the field,
   and for a payment names its zero-based index (for example
   `payments[2].amount`). It never echoes the description.
3. Malformed:
   - the body is not a single JSON object: invalid JSON, `null`, an array, or
     anything other than whitespace after the object;
   - `payer_firm_uuid`, `payments`, or a payment's `amount`,
     `payee_firm_uuid` or `description` is missing, `null` or of the wrong
     JSON type. `amount` must be a JSON string; a JSON number is malformed;
   - `payments` is empty, or has more than `1000` items;
   - a uuid that is not exactly 36 characters in the form `8-4-4-4-12` of hex
     digits. Upper and lower case are both accepted and the result is lower
     case (P-1). No braces, no `urn:uuid:` prefix, no hyphen-less form, no
     surrounding spaces;
   - an amount that is not: one or more ASCII digits, optionally followed by a
     dot and one or two ASCII digits. So `"300"`, `"5800.5"`, `"1200.75"`,
     `"0.50"` and `"007"` are well formed; `""`, `"5."`, `".5"`, `"1.234"`,
     `"-1"`, `"+1"`, `"1e3"`, `" 1"`, `"1 "`, `"1,5"` and non-ASCII digits are
     not. Parse it by hand (M-2): no floating point anywhere, no
     `strconv.ParseFloat`, no `math/big` float;
   - an amount of zero (`"0"`, `"0.0"`, `"0.00"`);
   - an amount that does not fit `int64` cents: `"92233720368547758.07"` is
     the largest accepted value, `"92233720368547758.08"` is rejected (M-3);
   - a total that does not fit `int64` cents, for example two payments of
     `"92233720368547758.07"` (M-3);
   - a `description` longer than `500` Unicode code points (count code points,
     not bytes: 500 times `я` is accepted, 501 is rejected), or one that
     contains the character U+0000. An empty description is accepted.
4. Unprocessable: a payment whose payee uuid equals the payer uuid, compared
   after lower-casing. Report it only when the request is not malformed.
5. Accepted without complaint: the same payee in several payments; unknown
   JSON fields (ignored).
6. Table-driven unit tests (GO-8) that need no external service and cover:
   the sample request from the brief (three payments `6250`, `5800.5`,
   `1200.75`; cents `625000`, `580050`, `120075`; total `1325125`), every
   literal named in step 3, an upper-case uuid coming out lower-cased, a list
   of exactly `1000` payments (accepted) and of `1001` (malformed), each
   missing or wrongly typed field, the self-payment in both cases of step 4,
   and for every rejection which of the two kinds it is.
7. Docs in the same commits: Layout in `conventions`, and
   `docs/architecture.md` (what the package does and the two error kinds).

Don't touch:

- Rules and Invariants in `.claude/skills/conventions/SKILL.md`.
- `docs/task.md`, `docs/tasks/`, `docs/input/`, `.claude/` other than the
  worker-owned sections of `conventions`.
- `internal/db/` (schema included), `internal/httpapi/`, `cmd/app/`, the
  Dockerfile and compose file. No endpoint, no handler, no body size limit, no
  database lookup of firms, no balance check: those are later tasks.
- No new dependency: the standard library is enough for this task.

Done when:

`BASE` is the commit recorded in `docs/tasks/003-request-parsing.log.md`.

1. `make check` exits 0.
2. `git diff --stat BASE..HEAD -- go.mod go.sum internal/db internal/httpapi cmd Dockerfile docker-compose.yml`
   prints nothing.
3. `go test ./internal/... -count=1 -cover` prints `ok` for the new package
   with coverage of at least `90%`.
4. `grep -rnE 'ParseFloat|float32|float64|big\.Float|big\.Rat' internal --include='*.go'`
   prints nothing for the new package's non-test files.
5. Each of these literals appears in a `_test.go` file of the new package:
   `92233720368547758.07`, `92233720368547758.08`, `1.234`, `1e3`, `5800.5`,
   `1325125`.
6. `go test ./internal/... -count=1 -v -run 'TestSampleRequest|TestSelfPaymentMixedCase'`
   prints `--- PASS` for both. Name two tests exactly so:
   `TestSampleRequest` feeds the sample request from the brief and asserts the
   three cent values and the total `1325125`; `TestSelfPaymentMixedCase` feeds
   payer `3F1C9A2E-7B4D-4C1E-9A55-2D8E6F0B7C41` with payee
   `3f1c9a2e-7b4d-4c1e-9a55-2d8e6f0b7c41` and asserts an error of the
   unprocessable kind.
