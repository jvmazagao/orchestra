---
type: Architecture Note
title: Tools as code, not as OKF concepts
description: >-
  Why a proposed tool-adapter layer must be code with a documented
  interface rather than a markdown description, and why this OKF bundle
  never executes tools or asserts a future tool-config format.
tags: [agent-kit, tool-adapters, okf, execution-boundary]
---

# Tools as code, not as OKF concepts

## The distinction this document protects

agent-kit's five canonical tool names (`read`, `search`, `shell`, `edit`,
`web`, from `internal/kit.CanonicalTools`) are abstract capability classes.
Turning one of them into something an actual agent can invoke — a real
shell command with a real permission scope, a real file-edit tool bound to
a real harness API — requires code: something that runs, takes typed
input, and produces a typed result or a side effect. A markdown document,
however well-structured, cannot be that thing. This is the reason the
proposed tool-adapter layer (see [Composition
model](composition-model.md), §3) is specified here as **code plus a
documented interface**, not as a schema this OKF bundle or any
`agentsync.yaml`-adjacent file would encode.

OKF itself draws exactly this line for its own, structurally similar
case — the Attested Computation concept type. §10 of the OKF spec is
explicit: "OKF records the computation and the means to check it; it does
not execute anything itself." An Attested Computation concept's
`executor.resource` field *points at* run instructions or code; the
concept document is not that code, and the receipt an execution produces
is explicitly "a runtime artifact, not stored in the bundle" (OKF SPEC.md
§2, §10.2). The same separation applies here: this bundle may describe
*that* a tool adapter exists and *what its boundary is*, but the adapter's
implementation, if and when it is built, lives in code outside this
`docs/design/` bundle entirely — most likely alongside `internal/kit` and
`cmd/agentsync`, following whatever module layout that code's own authors
choose. This document does not propose that layout because doing so here
would be asserting a future tool format prematurely.

## What is fixed versus what is open

**Fixed by what already exists:** the *input* side of any tool adapter is
constrained to agent-kit's already-validated, closed vocabulary — one of
the five canonical tool names, scoped to one of the three canonical tiers
(`maestro`, `fast`, `strong`), both enumerated in
`internal/kit/kit.go` and enforced by `internal/kit/validate.go` today.
Any tool-adapter design has to consume that vocabulary as given; it is not
up for renegotiation without also changing the Phase 1 schema this bundle
documents elsewhere.

**Open, and explicitly not decided by this document:** the *output* side —
what a generated, harness-native tool declaration looks like for any
specific harness, what interface a tool-adapter module would expose in
Go, where such code would live, and what a Phase 2 `generate`/`sync`
subcommand's invocation would look like. Asserting any of this now would
misstate a proposal as a decision. See
[Decisions](decisions.md) for the explicit list of what remains
unresolved, and the root `README.md` roadmap section, which already states
that any future generation must "re-check the documented schema versions
before emitting anything tool-specific" — a constraint this document
treats as binding on whatever tool-adapter code eventually exists.

## Why this OKF bundle never executes tools

Three independent guarantees hold simultaneously, and this document exists
to keep them from drifting apart as agent-kit evolves:

1. **This bundle is documentation, not configuration.** Nothing under
   `docs/design/` is referenced from `agentsync.yaml`, any
   `roles/<name>.md` frontmatter, any `skills/<name>/SKILL.md`
   frontmatter, or `hooks.yaml`. No code path in `internal/kit` or
   `cmd/agentsync` reads this directory. There is consequently no
   mechanism by which anything here could be loaded into an agent's
   context as an executable instruction, a tool declaration, or a hook.
   A separate proposal — [OKF consultation](okf-consultation.md) —
   describes a future tool adapter that could *retrieve cited passages*
   from this bundle as read-only evidence. Consulting this bundle is
   proposed to be the **default** once a compatible agent-kit integration
   supports it (not something a repo opts into), while consulting a
   separate external corpus remains opt-in; "default" describes that
   future integration's behavior, not Phase 1 as it stands today, and
   does not change this guarantee either way. Retrieval is not
   loading-as-configuration: a cited passage returned by that adapter
   remains data an agent reads and may quote, never an executable
   instruction, a tool declaration, or a hook, and no such adapter exists
   today — see [Decisions](decisions.md) for what remains genuinely open
   (what "compatible integration" means, and whether an override of the
   default exists).
2. **Skills remain the Agent Skills standard, untouched.** A skill's
   `SKILL.md` is validated for its own closed schema
   (`name`, `description`, optional `license` / `compatibility` /
   `metadata`) and is otherwise opaque prose to agent-kit. This bundle
   does not redefine, wrap, or supersede that format; a tool adapter, when
   it exists, is a different artifact from a skill and must not be
   confused with one.
3. **Roles remain a neutral schema.** A role's `capabilities` field lists
   canonical tool names, not harness-specific tool bindings
   (`internal/kit.RoleFrontmatter`). Nothing proposed here changes that:
   the role schema stays neutral regardless of what a tool adapter later
   produces, because the adapter's job is to translate a role's neutral
   capability list into something harness-specific — the translation does
   not get written back into the role.

Put together: a reader of this bundle learns *why* a tool-adapter layer is
expected to exist and *what boundary it must respect*, and nothing in this
bundle is a way to make that layer run.
