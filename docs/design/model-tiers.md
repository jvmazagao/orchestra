---
type: Reference
title: Model tiers - maestro, fast, strong
description: >-
  What agent-kit's three canonical model tiers are for, including the
  maestro tier's specific role, grounded in the shipped maestro
  role and the tier/tool mapping.
tags: [agent-kit, model-tiers, maestro]
---

# Model tiers

agent-kit defines exactly three canonical tiers — `maestro`, `fast`,
`strong` — enumerated in `internal/kit.Tiers` and enforced everywhere a
tier appears: a role's `model_tier`, a tool's granted `tiers` list in
`agentsync.yaml`, and a target's per-tier entries. The tier vocabulary is
closed; `agentsync validate` rejects any other value. The top tier was
renamed from `orchestrator` to `maestro` in a breaking schema-vocabulary
change; `orchestrator` is now rejected everywhere a tier is validated.

## What a tier is, and is not

A tier is a **capability and delegation classification**, not a model
identifier. `agentsync.yaml` `model` values under `targets` are opaque
strings that agent-kit never checks against any installed harness's model
catalog (`schemas/README.md`; `internal/kit/validate.go`
`isPlaceholderModel`). Two different tiers could, in principle, map to the
same underlying model in a given harness, or the same tier name could map
to different models across different harnesses — agent-kit's schema does
not prescribe or verify that mapping. What the tier *does* fix is which of
the five canonical tools (`read`, `search`, `shell`, `edit`, `web`) an
agent at that tier is permitted to use, via `agentsync.yaml`'s
`tools.<tool>.tiers` lists.

The shipped `agentsync.yaml` illustrates the intended shape of this split:

- `read`, `search`: granted to all three tiers.
- `shell`, `web`: granted to `maestro` and `strong`, withheld from
  `fast`.
- `edit`: granted to `fast` and `strong`, withheld from `maestro`.

## The maestro tier specifically

`maestro` is not merely "a third tier alongside fast and strong" — it
is structurally distinct in the shipped configuration: it is the only
tier granted `shell` and `web` but *not* `edit`. The shipped
`roles/maestro.md` makes this an explicit behavioral rule, not just a
schema artifact: "Delegate implementation; do not edit files yourself —
your capabilities deliberately exclude `edit`." Its frontmatter
(`capabilities: [read, search, shell, web]`) matches that statement
exactly.

The role's body describes what the maestro tier is *for*: planning
work, breaking a request into tasks sized for a single fast- or
strong-tier agent, delegating implementation rather than performing it,
running no checks itself — after implementation has returned and its
own integration review, delegating the post-implementation validation
assessment once to the validator, whose per-check verdicts it treats
as the source of truth for the fixes it owns — and reviewing delegated
results before reporting completion. Its task flow and delegation guide assign
three concrete `fast`-tier roles to concrete jobs — `ranger` (read-only
discovery, no `edit`), `designer` (UI/UX planning and review, no `edit`),
and `builder` (implementation, `read`/`search`/`edit`) — and reconcile,
before any implementation, the exact file ownership, per-task stack
profile, and skills actually granted to the run (not merely discoverable
or confirmed "available" by the host — availability is not a grant) that
`builder` then works within, role-only with zero stack skills under an
unknown profile even if a stack skill has been granted. Shipped roles
do declare `model_tier: strong` now — `scout` and `validator` (both
maestro children) and the independent, user-invocable `researcher` —
and `agentsync.yaml`'s tool mapping grants the tier `shell` and
`web` alongside `maestro`; routing a task to it is still a judgment
call the maestro role body makes case by case, not something
`agentsync
validate` enforces or could enforce (role bodies are free-form and
unchecked beyond frontmatter).

## Why `fast` and `strong` have different declared tool grants

In the shipped `agentsync.yaml`, `fast` is not granted `shell` or `web`,
while `strong` is granted both. `agentsync validate` checks that the tool
names and tiers in this mapping are canonical. It does **not** compare a
role's declared `capabilities` with the grants for that role's `model_tier`:
`validateRole` checks each capability against the canonical tool names,
but receives no tool-to-tier mapping. Thus a fast-tier role declaring
`capabilities: [shell]` is not rejected for that mismatch in Phase 1.
`mappedTiers` checks only that an enabled target's tier is granted at
least one tool; it does not check role capabilities. Maintaining
role-to-tier consistency is currently the role author's responsibility
([Boundaries and trust](boundaries-and-trust.md)); no runtime permission
enforcement by an installed harness is implied.

## What this bundle does not claim

This document does not assert a target-level mapping (which tier should
use which concrete model in the monorepo, or in any specific harness).
That is exactly the kind of harness- and installation-specific detail
`agentsync.yaml` keeps opaque by design, and asserting one here would
misrepresent an installation choice as a kit-level decision. See [Source
of truth](source-of-truth.md) for where tier and tool enumerations are
authoritatively defined.
