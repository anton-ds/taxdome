# Project

- What we are building: `docs/task.md` (the project brief).
- Stack, commands, coding rules and invariants: the `conventions` skill
  (`.claude/skills/conventions/SKILL.md`).

## Language

- Talk to the user in Russian.
- Everything written to the repository is in English: code, comments, UI text,
  commit messages, docs, the brief, task specs and skills. The user speaks
  Russian; translate their decisions, do not copy the Russian text.

## Documentation

- `README.md`: what it is, how to run and verify it. For people.
- `docs/architecture.md` and `docs/<topic>.md`: how the code is built and why.
  Read them when you need to understand a module; do not load them by default.
- The worker updates docs in the same commit as the code. A doc that no longer
  matches the code is a review finding.

## Team

The main session runs as the `lead` agent. The user is the architect and
decides; the lead records decisions, writes task specs into `docs/tasks/`, and
runs `worker`, `reviewer` and `security`. See `TEMPLATE.md`.

## Rules for every agent

- Never push. Only the lead pushes, and only when the user says so.
- Never rewrite history: no amend, rebase, reset or force.
- Small commits with honest messages.
- Do not add a dependency without stating the reason in the commit message.
- `.claude/hooks/guard.py` enforces the write and git limits of each agent. Do
  not work around it; if it blocks something you need, say so.
