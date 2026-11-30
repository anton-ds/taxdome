---
name: conventions
description: Stack, commands, layout, coding rules and invariants of this repository, as decided so far. Use when writing, checking or reviewing any code here.
---

# Project conventions

Nobody fills this in by hand. It grows from the conversation:

- The **lead** writes down what the user decides, in the user's terms. Rules
  and Invariants hold only what the user decided or approved, usually by adding
  a rule pack from `.claude/rule-packs/`.
- The **worker** adds what it actually chose while building: libraries,
  commands, layout. Same commit as the code.
- The worker never removes or weakens a line under Rules or Invariants.

An empty section means nothing is decided yet. The worker then makes the
ordinary choice for the stack and records it here.

## Stack

_Languages, databases, images, runtime. Decided by the user, written by the lead._

## Packs in use

_Names of the rule packs added to this project._

## Libraries

_Each dependency with one line on why it is there. Written by the worker._

## Commands

_How to run the fast checks, the full tests, and the project itself. Written
by the worker as soon as they exist._

| Purpose | Command |
|---|---|

## Layout

_Directories and what each is responsible for. Written by the worker._

## Rules

_How code is written here. Decided by the user, written by the lead. Each rule
keeps its id._

## Invariants

_What must stay true after any sequence of operations. Reviewers treat a break
as a BLOCKER. Decided by the user, written by the lead._
