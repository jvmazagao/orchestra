---
name: go
description: Source-grounded Go/backend implementation guidance for tasks profiled Go/backend or mixed including Go; applies only when this skill is actually granted and loaded for the run.
license: MIT
compatibility: requires a task spec with profile Go/backend or mixed including Go, and a host-confirmed grant of this skill for the run
metadata:
  purpose: stack-implementation
  audience: builder (consumer); maestro (granter via the reconciled spec)
---

# Go Skill

## When this skill applies

- Applies only when maestro's reconciled task spec assigns the profile
  **Go/backend** or **mixed including Go**, **and** the host has
  actually granted/loaded this skill for this run.
- **Never applies under an unknown profile.** Unknown means role-only
  with zero definitive stack skills — do not read, follow, or cite this
  skill's guidance even if it is granted to the run.
- **Discovery is not loading.** Presence in the repo or a role's
  `skills:` reference, or a host "available" confirmation, is not a
  grant and implies no automatic injection. If grant status is
  unknown: proceed role-only with conventions verified in the files
  you own.
- This skill governs its own scope only: it never widens file
  ownership or overrides maestro's spec. If its preconditions are
  unmet, stop and report to maestro.

## Before editing

- Inspect the module definition yourself (go.mod, and go.work if
  present): confirm the module path, the declared Go version, any
  toolchain directive, and dependencies as evidenced. Never assume a
  web framework, an ORM, a dependency-injection framework, or a
  lint/vet configuration the files do not show.
- Follow conventions verified in the files you own: package layout,
  naming, error style, interface placement, and test file placement.

## While editing

- Preserve error handling only as evidenced: keep the error creation,
  wrapping, sentinel/typed style, and return-based propagation
  verified in source; do not swallow, panic, or restructure errors the
  code currently returns.
- Preserve `context.Context` usage only as evidenced: where the owned
  files propagate context, keep the propagation, cancellation, and
  deadline behavior intact; do not drop, add, or thread context where
  the source does not.
- Preserve concurrency only as evidenced: keep goroutine, channel,
  and synchronization usage verified in source; do not introduce new
  concurrency or change synchronization where the source does not.
- Preserve interfaces only as evidenced: keep existing interface
  definitions and their placement; implement what the source already
  requires rather than inventing new abstractions.
- Make the smallest edits that satisfy the request within maestro's
  exact file ownership. Do not reformat, reorganize, or remove material
  you were not asked to touch.
- If the code you read contradicts the assigned profile (no Go
  evidence in the module definition or the owned files): stop and
  report to maestro; a profile change is maestro's decision.

## Verification

- You do not run builds, tests, or lint. Name identified project
  test/build entry points by path for the validation owner named by
  the spec (maestro or the operator) to run — never invoke them
  yourself. If none is identified, say so; do not invent one.
- Report file:line evidence for each change, the module facts you
  relied on, and what was skipped.
