---
name: task-spec
description: Format and rules for writing a task spec that the worker agent implements. Use whenever a user request is turned into work for the worker.
---

# Task spec

A spec is one self-contained file. The worker sees nothing of your conversation
with the user, so whatever is not written in the spec does not exist for it.

## Format

```
# NNN: <short title>

Track: fast | normal | full
Basis: <a section of docs/task.md, an earlier spec, or a repo doc>

Task:
<what to build, numbered. Exact texts, routes, status codes, field names and
numbers in quotes or code.>

Don't touch:
<what must stay as it is>

Done when:
<commands that can be run, each with its expected result>
```

## Rules

- One task, one spec. If the request has independent parts, write several specs
  and run them in order.
- State decisions, not options. If something is undecided, decide it or ask the
  user before writing the spec.
- For UI, name the look explicitly ("two panels side by side, plain HTML, no
  framework"). The worker will not guess.
- Write "Done when" before any code exists, as commands you will run yourself
  at acceptance. "Works correctly" is not a check. "Send this request, get
  status 201 and this body" is.
- Say what is out of scope when the worker might be tempted to add it.
- Keep it short. No background the worker does not need.
