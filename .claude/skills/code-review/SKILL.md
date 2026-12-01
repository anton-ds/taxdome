---
name: code-review
description: Checklist, severity levels and output format for reviewing a commit range. Use when reviewing code.
---

# Code review

Project rules, commands and invariants are in the `conventions` skill. A break
of a rule there is MAJOR when it can cause wrong behaviour, lost errors or
data problems, and MINOR otherwise (a missing test for simple code, a style
rule). A break of an invariant is a BLOCKER. Name
the rule id in the finding. If Rules is empty, review by this checklist alone.

## What to check

**Correctness**
- Does each function do what its name and callers expect, including on empty,
  huge and malformed input?
- Are all errors handled? Is any error swallowed, or returned without context?
- Are resources released on every path?

**Concurrency**
- Would this still be correct with several processes running the same code
  against shared state?
- Is any decision made on data read before a lock was taken?
- Can two operations take the same locks in a different order?

**Data integrity**
- Is every multi-step change atomic?
- Any lossy number handling, or unchecked overflow?

**Design**
- Is the change in the right layer?
- Is there code the change does not need: unused abstractions, speculative
  options, dead code?
- Would a new teammate understand it without asking?

**Tests**
- Do tests cover the behaviour that changed, including the failure paths?
- Would the tests fail if the logic were broken? A test that cannot fail is a
  finding.
- Do concurrent tests assert invariants and not timing?
- Did the diff delete a test, skip one, or loosen an assertion? That is a
  BLOCKER unless the tested behaviour itself was removed.
- Run the tests yourself and report the result.

**Docs**
- Do `README.md` and `docs/*.md` still match the code after this change?
  A statement the diff made false is a MAJOR finding.
- Did a new module or a changed responsibility get its lines in
  `docs/architecture.md`? If not, MAJOR.
- Wording and style of docs are MINOR at most.

**Hygiene**
- Format check, static checks and build are clean.
- Commit messages describe the change.
- Did the diff remove or weaken a line under Rules or Invariants in
  `conventions`? BLOCKER.

## Severity

- **BLOCKER**: wrong results, data corruption, a broken invariant, a race, a
  crash, a build or test failure.
- **MAJOR**: a real defect that is not yet a blocker: an unhandled error, a
  missing test for a risky path, a leak, a convention broken in a way that
  will cause bugs.
- **MINOR**: naming, comments, small simplifications. Never blocks.

Only BLOCKER and MAJOR findings lead to `CHANGES_REQUESTED`.

Report everything you find in the first review. A fix round costs a full cycle,
so a MAJOR you could have seen in round one and raise in round two is a
failure of the review.

## What not to do

- No findings about formatting that the formatter decides.
- No requests for new features or for requirements you imagine.
- No "consider rewriting" without a concrete defect behind it.
- No finding without a file, a line, a reason and a specific fix.

## Output

The first line is the verdict. Nothing comes before it.

```
VERDICT: APPROVE | CHANGES_REQUESTED
RANGE: <the range you reviewed>
CHECKS: format <ok/fail>, static <ok/fail>, build <ok/fail>, tests <ok/fail/not run>

FINDINGS:
[R1] BLOCKER path/to/file:42
  Problem: <what is wrong and when it shows>
  Fix: <what to change>
[R2] MINOR path/to/file:10
  Problem: ...
  Fix: ...

PREVIOUS FINDINGS: <on a re-review: R1 fixed / R2 not fixed because ...>
```

With no findings, write `FINDINGS: none`.
