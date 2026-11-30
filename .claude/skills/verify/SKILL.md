---
name: verify
description: How to check work before committing and before reporting, and how to show the evidence. Use before every commit and when writing a report.
---

# Verifying work

The commands are in the "Commands" table of the `conventions` skill.

## When to run what

- Before every commit: the fast checks.
- When storage, transactions, concurrency or request handling changed: the
  integration tests too.
- When the spec's "Done when" names a command or a request: run exactly that
  and compare with the expected result.

## Reporting

- Paste the command and the last lines of its real output.
- Never report a check as passed if you did not run it in this session.
- If a check cannot run (a tool is missing, a port is taken), say so and say
  what you ran instead.
- A failing check is reported as failing. Do not weaken or delete a test to
  make it pass; if the test is wrong, say why in the report.
