---
name: react
description: Source-grounded React/frontend implementation guidance for tasks profiled React/frontend or mixed including React; applies only when this skill is actually granted and loaded for the run.
license: MIT
compatibility: requires a task spec with profile React/frontend or mixed including React, and a host-confirmed grant of this skill for the run
metadata:
  purpose: stack-implementation
  audience: builder (consumer); maestro (granter via the reconciled spec)
---

# React Skill

## When this skill applies

- Applies only when maestro's reconciled task spec assigns the profile
  **React/frontend** or **mixed including React**, **and** the host has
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

- Inspect the package manifest yourself (package.json or equivalent):
  confirm React is actually a dependency and note the installed version.
  Never assume a React version, a meta-framework (Next.js, Remix, or
  any other), a router, a state library, or a styling solution the
  manifest and source do not show.
- Check existing components, tokens, and design-system guidance first:
  follow the conventions verified in the files you own — component
  structure, naming, styling approach, hook usage.
- If applicable design-system guidance exists for this task (a
  host-loaded design-system skill first, then project docs/tokens/
  components), follow it rather than inventing parallel conventions.

## While editing

- Preserve accessibility and semantics: keep existing semantic
  elements, roles, labels, focus behavior, and keyboard interactions;
  never downgrade markup for convenience.
- Account for state and async dependencies: keep state ownership and
  data flow as verified in source; keep effects, subscriptions, and
  data fetching consistent with existing patterns, including their
  loading and error states.
- Make the smallest edits that satisfy the request within maestro's
  exact file ownership. Do not reformat, reorganize, or remove material
  you were not asked to touch.
- If the code you read contradicts the assigned profile (no React
  evidence in the manifest or the owned files): stop and report to
  maestro; a profile change is maestro's decision.

## Verification

- You do not run builds, tests, or lint. Name identified project
  test/build entry points by path (from the manifest or config) for the
  validation owner named by the spec (maestro or the operator) to run —
  never invoke them yourself. If none is identified, say so; do not
  invent one.
- Report file:line evidence for each change, the manifest facts you
  relied on, and what was skipped.
