---
name: security-review
description: Checklist, severity levels and output format for the security review of a commit range in a web service. Use when doing a security review.
---

# Security review

Project rules and invariants are in the `conventions` skill. Any input that
breaks an invariant listed there is a BLOCKER.

## What to check

**Integrity of state**
- Can any input break an invariant: negative or zero values, overflow,
  duplicates, an entity acting on itself?
- Is there a gap between a check and the update that a parallel request can use?
- Can a request be partly applied?

**Input**
- Is the body size limited? The number of items? The length of free text?
- Is every identifier validated before it reaches a query?
- Is unexpected input (wrong types, nulls, duplicates, deep nesting) rejected
  safely?

**Injection**
- SQL: is every query parameterized? Any string-built SQL at all?
- HTML: is user-supplied text put into the page with `innerHTML` or similar?
  It must go in as text.
- Commands, paths, templates: does request data reach any of them?

**Information leaks**
- Do error responses expose queries, driver messages, stack traces or internal
  ids?
- Do logs contain secrets or connection strings?

**Availability**
- Server timeouts set? Connection pool bounded?
- Can one request hold locks or a connection for a long time?
- Unbounded reads or result sets?

**Secrets and configuration**
- Credentials in the repository, the image or the Compose file? Development
  defaults are acceptable only when clearly marked as such.
- Are ports published wider than needed?

**Container and dependencies**
- Does the final image run as a non-root user and contain only what it needs?
- Are base images pinned to a version?
- Does the vulnerability scanner report a reachable issue?

**Web**
- CORS wide open? State-changing routes reachable from another origin?

## Known gaps

If the project has no authentication, authorization or idempotency by design,
report that once as a NOTE. It never blocks.

## Severity

- **BLOCKER**: an invariant can be broken; injection; a secret is exposed;
  anyone can crash or hang the service with one request.
- **MAJOR**: a realistic abuse that needs some effort; an internal leak in
  responses; missing limits on input.
- **MINOR**: hardening that would be good to have.
- **NOTE**: known gaps that are out of scope.

Only BLOCKER and MAJOR findings lead to `CHANGES_REQUESTED`.

## Output

The first line is the verdict. Nothing comes before it.

```
VERDICT: APPROVE | CHANGES_REQUESTED
RANGE: <the range you reviewed>
SCANNERS: <name> <clean / findings / not run: why>

FINDINGS:
[S1] BLOCKER path/to/file:42
  Scenario: <who does what, and what happens>
  Fix: <what to change>
[S2] NOTE
  Scenario: ...
  Fix: ...

PREVIOUS FINDINGS: <on a re-review: S1 fixed / S2 not fixed because ...>
```

With no findings, write `FINDINGS: none`.
