---
name: python
description: Source-grounded Python/backend implementation guidance for tasks profiled Python/backend or mixed including Python; applies only when this skill is actually granted and loaded for the run.
license: MIT
compatibility: requires a task spec with profile Python/backend or mixed including Python, and a host-confirmed grant of this skill for the run
metadata:
  purpose: stack-implementation
  audience: builder (consumer); maestro (granter via the reconciled spec)
---

# Python Skill

## When this skill applies

- Applies only when maestro's reconciled task spec assigns the profile
  **Python/backend** or **mixed including Python**, **and** the host has
  actually granted/loaded this skill for this run.
- **Never applies under an unknown profile.** Unknown means role-only
  with zero definitive stack skills — do not read, follow, or cite this
  skill's guidance even if it is granted to the run.
- **Discovery is not loading.** Presence in the repo or a role's
  `skills:` reference, or a host "available" confirmation, is not a
  grant and implies no automatic injection. If grant status is unknown:
  proceed role-only with conventions verified in the files you own.
- This skill governs its own scope only: it never widens file ownership
  or overrides maestro's spec. If its preconditions are unmet, stop and
  report to maestro.

## Before editing

- Inspect the project's declared environment yourself (pyproject.toml,
  requirements files, or equivalent): confirm Python is actually used
  and note the declared version and dependencies as evidenced. Never
  assume a framework (Django, FastAPI, Flask, or any other), a
  formatter/linter, or a package manager the files do not show.
- Follow conventions verified in the files you own: project layout,
  import style, module organization, naming, and test placement.

## While editing

- Preserve typing: keep existing annotations at their current
  strictness; do not strip, weaken, or rewrite typing conventions, and
  do not introduce annotations where the owned files consistently omit
  them.
- Preserve error handling: keep the exception types, granularity, and
  propagation style verified in source; do not swallow or broaden errors
  the code currently surfaces.
- Preserve async behavior: keep sync/async boundaries as verified; do
  not convert sync code to async or vice versa, change concurrency
  primitives, or block event loops where the source does not.
- Make the smallest edits that satisfy the request within maestro's
  exact file ownership. Do not reformat, reorganize, or remove material
  you were not asked to touch.
- If the code you read contradicts the assigned profile (no Python
  evidence in the manifest or the owned files): stop and report to
  maestro; a profile change is maestro's decision.

## Verification

- You do not run builds, tests, or lint. Use only the project's tests
  as actually identified in the spec or brief: name them by path for
  the validation owner named by the spec (maestro or the operator) to
  run — never invoke them yourself. If no test entry point is
  identified, say so; do not invent one.
- Report file:line evidence for each change, the environment facts you
  relied on, and what was skipped.
