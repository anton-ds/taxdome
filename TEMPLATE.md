# Agent team template

A four-agent setup for Claude Code. The user is the architect and decides;
the agents do the work. Nothing in this folder is specific to one project:
the stack and the task are given to the lead in the first message.

## How it works

```
user -> lead   records decisions, writes a spec, picks a track
          |
          v
        worker    implements, updates docs, commits locally
          |
          v
        reviewer  (normal, full)  sees only the commit range
          |       CHANGES_REQUESTED -> worker, at most 3 rounds
          v
        security  (full)
          |       CHANGES_REQUESTED -> worker -> reviewer -> security, at most 2 rounds
          v
        lead   runs the spec's "Done when" itself, closes the task, reports
```

| Track | Use for | Agents |
|---|---|---|
| `fast` | texts, renames, config, docs | worker |
| `normal` | a new page, endpoint, module | worker, reviewer |
| `full` | money, database writes, concurrency, auth, input parsing, secrets, containers | worker, reviewer, security |

Before a push the security agent checks everything unpushed that did not go
through the `full` track.

The lead escalates to the user when a limit is reached, a finding comes back
twice, agents still disagree after one objection, an agent broke its limits,
or checks cannot run.

## Files

| File | Written by | What it is |
|---|---|---|
| `CLAUDE.md` | template | Shared rules: language, docs, git |
| `.claude/settings.json` | template | Lead as default agent, git permissions, the guard hook |
| `.claude/hooks/guard.py` | template | Blocks writes and commands an agent is not allowed |
| `.claude/agents/lead.md` | template | Decisions, tracks, the loop, limits, escalation |
| `.claude/agents/worker.md` | template | How a spec is implemented, documented and reported |
| `.claude/agents/reviewer.md` | template | Read-only code review |
| `.claude/agents/security.md` | template | Read-only security review |
| `.claude/skills/task-spec/` | template | Spec format |
| `.claude/skills/verify/` | template | How work is checked and evidenced |
| `.claude/skills/code-review/` | template | Review checklist and verdict format |
| `.claude/skills/security-review/` | template | Security checklist and verdict format |
| `.claude/rule-packs/` | template, grows | Reusable sets of rules: `money`, `postgres-concurrency`, `http-api`, `go` |
| `.claude/skills/conventions/` | lead and worker | This project's stack, libraries, commands, layout, rules, invariants |
| `docs/task.md` | lead | Brief: what we build, constraints, decisions, status |
| `docs/tasks/NNN-name.md` | lead | One spec per task |
| `docs/tasks/NNN-name.log.md` | lead | What ran for that task, round by round |
| `README.md`, `docs/architecture.md` | worker | The code, described for people |

## What the hook enforces

- The lead can write only the brief, `docs/tasks/`, `conventions` and the rule
  packs.
- The reviewer and security agents cannot write files or run commands that
  change the repository.
- The worker cannot push.
- Nobody can force-push, amend, rebase or hard-reset.

The hook needs `python3`. It inspects shell commands by pattern, so it is a
guard rail, not a sandbox.

## Starting a new project from this template

1. Copy `.claude/`, `CLAUDE.md`, `TEMPLATE.md`, `.gitignore` and `docs/task.md`
   into an empty folder. Create an empty `docs/tasks/`.
2. Make sure `docs/task.md` and `.claude/skills/conventions/SKILL.md` are the
   empty versions.
3. Run `claude` and tell the lead what you are building, on what stack, and
   attach any input material.

No file is edited by hand. The lead writes the brief and your decisions, offers
the rule packs that fit, and the worker records libraries, commands and layout.

Build and test commands of the stack are not pre-approved. Claude Code asks the
first time each one runs; answering "always allow" saves it to your personal
`.claude/settings.local.json`.

## Working with it

- One message, one task: "let's sketch the UI", "let's add an endpoint that
  does X". Say "no review" or "full" to override the track.
- Decide what you care about; say "decide yourself" for the rest. The brief
  marks each decision `(user)` or `(lead)`.
- Ask for advice whenever you want it. Rules enter `conventions` only after
  your yes.
- All state is in files, so `/clear` every few tasks to keep the lead's context
  small.

## Models

- The lead uses the session model: `/model <name>` in the session, or
  `claude --model <name>`.
- Each other agent has a `model:` line in its file under `.claude/agents/`.
  Current values: worker `sonnet`, reviewer `fable`, security `fable`.
  Use `inherit` to follow the session model.

## What goes into git

Everything above. `.claude/settings.local.json` is personal and is ignored.
Session transcripts are stored outside the repository, under
`~/.claude/projects/`.
