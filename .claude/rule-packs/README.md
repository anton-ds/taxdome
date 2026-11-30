# Rule packs

A pack is a set of rules the user approved once and reuses across projects.
A pack does nothing by itself: the lead offers matching packs at the start of a
project and copies the approved ones into the `conventions` skill.

Format of a pack:

```
# Pack: <name>

Use when: <what kind of project needs it>

## Rules
- XX-1. <rule, one or two lines>

## Invariants
- XX-I1. <what must always hold>
```

Rule ids are stable. Reviewers cite them in findings.
