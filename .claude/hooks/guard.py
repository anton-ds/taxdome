#!/usr/bin/env python3
"""PreToolUse guard. Enforces by mechanism what the agent files say in words.

lead               may write only the brief, task specs and logs, the
                   conventions skill and the rule packs
reviewer, security may not write files or run commands that change the
                   repository
worker             may not push
everyone           may not rewrite git history

Exit 2 blocks the call and shows stderr to the agent. Any other exit lets the
normal permission flow continue. On unreadable input the guard lets the call
through rather than break the session.
"""
import json
import os
import re
import sys

LEAD_WRITABLE_FILES = {
    "docs/task.md",
    ".claude/skills/conventions/SKILL.md",
}
LEAD_WRITABLE_DIRS = ("docs/tasks/", ".claude/rule-packs/")
READ_ONLY_AGENTS = {"reviewer", "security"}

HISTORY_REWRITE = re.compile(
    r"\bgit\s+(push\s+.*(--force|-f\b)|commit\s+.*--amend|rebase\b|reset\s+.*--hard)"
)
GIT_MUTATING = re.compile(
    r"\bgit\s+(add|am|apply|branch\s+-[dDmM]|checkout|cherry-pick|clean|commit|"
    r"merge|mv|pull|push|rebase|reset|restore|revert|rm|stash|switch|tag)\b"
)
FILE_MUTATING = re.compile(r"(^|[;&|]\s*)(rm|mv|cp|tee|truncate|chmod|chown|ln)\s|\bsed\s+(-\w*i|--in-place)")
REDIRECT = re.compile(r">>?\s*([^\s&|;<>]+)")
SAFE_TARGETS = ("/dev/null", "/tmp/", "/dev/stderr", "/dev/stdout")


def deny(message):
    print("Blocked by .claude/hooks/guard.py: " + message, file=sys.stderr)
    sys.exit(2)


def main():
    try:
        data = json.load(sys.stdin)
    except Exception:
        return
    agent = data.get("agent_type") or "lead"
    tool = data.get("tool_name") or ""
    tool_input = data.get("tool_input") or {}
    root = os.path.realpath(os.environ.get("CLAUDE_PROJECT_DIR") or data.get("cwd") or os.getcwd())

    if tool in ("Write", "Edit", "MultiEdit", "NotebookEdit"):
        path = tool_input.get("file_path") or tool_input.get("notebook_path") or ""
        rel = os.path.relpath(os.path.realpath(os.path.join(root, path)), root)
        if agent in READ_ONLY_AGENTS:
            deny(agent + " is read-only and may not write files.")
        if agent == "lead":
            if rel not in LEAD_WRITABLE_FILES and not rel.startswith(LEAD_WRITABLE_DIRS):
                deny(
                    "the lead may write only docs/task.md, docs/tasks/, the conventions "
                    "skill and .claude/rule-packs/. Give this change to the worker."
                )
        return

    if tool == "Bash":
        command = tool_input.get("command") or ""
        if HISTORY_REWRITE.search(command):
            deny("rewriting git history is not allowed (force push, amend, rebase, hard reset).")
        if agent == "worker" and re.search(r"\bgit\s+push\b", command):
            deny("the worker never pushes. Only the lead pushes, on the user's word.")
        if agent in READ_ONLY_AGENTS:
            if GIT_MUTATING.search(command) or FILE_MUTATING.search(command):
                deny(agent + " is read-only: this command changes the repository.")
            for target in REDIRECT.findall(command):
                if not target.startswith(SAFE_TARGETS):
                    deny(agent + " is read-only: redirect output to /tmp/ or /dev/null only.")


if __name__ == "__main__":
    main()
