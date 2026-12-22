---
name: commit-pr
description: Task-scoped Git branch, commit, and pull-request workflow on the user's explicit request — the branch may be created from an agreed base before implementation, while commit follows review and push and pull request follow completion; never speculative, never a self-granted permission.
license: MIT
compatibility: requires task-scoped authorization and effective-rule precedence awareness
metadata:
  purpose: task git delivery
  audience: maestro (applier); user (approver)
---

# Commit-PR Skill

This is the **per-task Git and pull-request workflow, applied only
on the user's explicit request**. The flow spans the task rather
than sitting only at its end: the task branch may be created from
an agreed base **before implementation begins** — the one step
that may come early — while the commit follows review, and push
and pull request follow completion. context-task remains the
single initial brief: this skill is never part of the brief, never
a default finishing step, and a task merely completing never
triggers it — only the user's explicit request does.

## Trigger — explicit request only

- Apply this skill only when the user's explicit request names the
  flow for the task at hand — a branch, a commit, a push, or a
  pull request, or an equivalent phrasing. Never infer the wish,
  and never run any Git step speculatively.
- **The branch may come early.** A request for the task's branch —
  including one made before implementation begins — creates it
  from the agreed base and nothing more: a request that named only
  the branch authorizes only the branch. The commit, push, and
  pull request wait for the work's completion and a request that
  names them.
- **Task-scoped authorization — one authorization for the task's
  whole Git/PR operation.** The request covers exactly the one
  task it names — its agreed base, its files, its branch, its
  commit, its pull request — and stands for that operation: once
  given, the flow's covered calls are not each re-asked
  conversationally where the runtime permits them without a fresh
  prompt and no stricter effective rule requires approval per
  call. Never carry it to a later task, a later session, or any
  subagent's calls: a later task needs its own explicit request.

## Authorization — effective rules decide, never this skill

This skill grants nothing. Approval follows the effective rules of
the run:

1. **Current mandatory approvals are always honored.** Where the
   effective project, session, or operator rules for this run
   require prior explicit approval per shell call — each call, no
   carryover — ask exactly as required and never bypass a prompt
   the runtime raises.
2. **Calls the runtime already permits run without a repeated
   conversational ask.** Where the runtime permits a covered call
   without raising a fresh prompt — a persisted "Allow always"
   approval the host recognizes, or an explicit host allowlist —
   and no stricter effective rule forbids it, the authorization
   the task already carries stands for that call: no redundant
   conversational question is added on top. Neither is a grant
   this skill, a role file, or a session makes for itself; both
   are the host's, recognized at runtime.
3. **Everything else: prior explicit approval per call.** All other
   shell calls require explicit approval before execution, each
   call, with no carry-over between approvals. Task authorization
   never converts an "ask" rule into "allow": what the runtime
   prompts for is asked for — no ask is claimed resolvable by the
   task's authorization alone.

Nothing here overrides host permissions, project instructions, or
session settings, and no global instruction is claimed to outrank
them. Some of the kit's installers compose a narrow, static Git/PR
allowlist into the maestro's shell — a convenience only: never
task enforcement, never complete argument validation, and never a
promise the host skips its prompt; a prompt the runtime raises is
honored. No installer surface grants workflow runners — gh run, gh
workflow, and every other unlisted command stay approval-gated —
and the flow stays Git-only; the temporary-output exception
another role may carry is a separate allowance this flow never
touches. Where a desired allowance conflicts with a stricter
effective rule, report the conflict to the user — never resolve it
by improvising, bypassing a prompt, or claiming an override.

## Review and stage before committing

- **Inspect the actual diff first.** Compare it against the task's
  confirmed ownership and acceptance criteria. Stop and report on
  an unexpected diff, an ambiguous repository state, or conflicting
  instructions — never commit past a surprise.
- **Stage deliberately.** Stage only the files the task's confirmed
  ownership names — never dist/, .env, secrets, or unrelated files.
  A staged set that does not match the task is a stop signal, not
  something to fix quietly.
- **Commit after review, preferably after validation.** The commit
  comes after the diff is reviewed — preferably after the
  validator's per-check results are in, and where the operator's
  effective rules reserve execution for the user, after the user's
  results are in. The message states what changed and for which
  task; it never claims verification that was not run — validation
  belongs to the validator everywhere, and this flow never executes
  it.

## Push and pull request

- **A pull-request request includes its push.** Opening the pull
  request through the host's PR mechanism requires pushing the
  task branch; an explicit request to open the PR covers that
  push — proceed with it, never pausing to ask whether push was
  separately named.
- **A commit-only request never implies a push.** Pushing beyond
  the commit happens only when the task request names it — as a
  push, or as a pull request; a request for a commit alone ends
  at the commit.
- **Settled scope is not re-questioned.** The base and scope the
  user already agreed for this task's branch carry through the
  task's later steps — do not re-ask what the task already
  authorized. This is conversational scope only, never a runtime
  grant: where the effective rules require prior approval per
  shell call, each call still asks exactly as the rules require.
- Report the branch name, the commit(s), and the pull-request
  reference back to the user.

## Never

- No force push (with or without `--force-with-lease`), no branch
  deletion, no merge or auto-merge, no rebase of shared history, no
  destructive or history-rewriting operation, no release steps, no
  secret handling.
- No test, lint, format, or validation execution. Validation
  belongs to the validator — delegate the validation assessment to
  it; where the operator's effective rules reserve execution for
  the user, the validator hands the user the exact commands and
  interprets user-provided results only. This skill grants no check.

## What this skill is not

- **Not an approval mechanism.** It routes the flow; the effective
  rules decide what runs and what asks. A skill text never widens a
  permission.
- **Not a carryover.** Its authorization ends with the task it was
  requested for.
- **Not the brief.** context-task stays the single initial brief;
  this skill is applied only on the user's explicit request, at
  whatever point in the task that request names.
