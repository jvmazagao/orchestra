---
type: Architecture Note
title: Why agent-kit is split into Phase 1 (validate) and Phase 2 (proposed)
description: >-
  The rationale for agent-kit's current validate-only scope and the shape
  of the generation phase that has not been built yet.
tags: [agent-kit, phase-1, phase-2, architecture]
---

# Why agent-kit is split into Phase 1 and Phase 2

## What exists today (Phase 1)

agent-kit, as implemented, is a schema and a validator. The repository root
holds:

- `AGENTS.base.md` — neutral base instructions, required and non-empty.
- `agentsync.yaml` — an explicit tier-to-tool mapping (`tools.<tool>.tiers`)
  plus optional, disabled-by-default `targets`.
- `roles/<name>.md` — one role per file, frontmatter plus body.
- `skills/<name>/SKILL.md` — optional, following the Agent Skills standard
  fields; none ship.
- `hooks.yaml` — an optional, schema-validated, never-executed hook list.
- `schemas/README.md` — the full neutral schema reference.
- `cmd/agentsync` and `internal/kit` — the `agentsync validate` CLI and its
  loading/validation logic.

`internal/kit/validate.go` is the authoritative description of what Phase 1
actually checks: frontmatter shape, kebab-case naming, tier and tool
enumerations, skill-reference existence, path traversal safety, and
hook-schema shape. There is no generation code path anywhere in the
module — `cmd/agentsync/main.go` recognizes exactly one subcommand,
`validate`, and the package comment on `internal/kit` states directly that
"the package never generates harness-native configuration and never
executes hooks."

This scope is a deliberate starting point, not an oversight. Three
properties fall out of it:

1. **Nothing agent-kit validates can surprise an installed harness.**
   Because nothing is generated or written outside the kit, a passing
   `agentsync validate` says only that the kit is internally consistent —
   it makes no claim about any external tool's config format
   (`schemas/README.md`, "neutral reference" section).
2. **Model identity stays opaque.** `agentsync.yaml` `model` values are
   validated only for non-emptiness and for not being a placeholder
   string; agent-kit does not know, and does not check, any installed
   harness's actual model IDs (`internal/kit/validate.go`,
   `isPlaceholderModel`).
3. **Hooks are inert by construction.** `hooks.yaml` entries are fully
   schema-checked (event name, `run` restricted to Make targets or
   in-kit scripts, `blocking` boolean) but nothing in the module ever
   executes a `run` value. The kit's user contract — "all agents and
   hooks only call Make targets" — is enforced as a schema restriction
   today, well before there is any executor to enforce it at runtime.

## What Phase 2 is expected to add (not implemented)

The root README's roadmap section names three things for Phase 2:
generation/sync of harness-native configs gated on a documented schema
version check, starter skills, and per-harness documentation. It also
states explicitly that hook execution — including `blocking` semantics and
any starter hooks — is deferred until *after* the generator lands, and is
not part of Phase 2 itself.

None of this is implemented. There is no generator command, no
harness-adapter code, and no schema-version check in the current module.
This document and the rest of the bundle describe the design intent behind
that future phase so that when it is implemented, the shape is already
agreed rather than improvised — see [Composition
model](composition-model.md) for how roles, skills, and a proposed
tool-adapter layer would relate once generation exists, and [Rollout and
acceptance gates](rollout-and-acceptance-gates.md) for the gating
sequence.

## Why the split matters

The validate-only boundary is what lets agent-kit be adopted inside an
existing monorepo without risk: a kit that only reads its own files and
writes nothing cannot overwrite another project's configuration by
construction. Phase 2 generation introduces a new risk surface — writing
harness-native files — so the design places a version/schema check in
front of it and defers hook execution past it, rather than growing both
capabilities at once. See [Boundaries and trust](boundaries-and-trust.md)
for what Phase 1 validation does and does not establish; generation
targeting other repositories remains a proposal rather than a plan
with a date.
