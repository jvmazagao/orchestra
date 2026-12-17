---
type: Architecture Note
title: Boundaries and trust - what validation establishes, and what it does not
description: >-
  What agentsync validate actually checks, what it deliberately does not
  claim, and how this bundle's OKF trust tiers relate to agent-kit's model
  tiers (two unrelated concepts that share the word "tier").
tags: [agent-kit, validation, trust, okf]
---

# Boundaries and trust

## What `agentsync validate` establishes

`internal/kit.Validate` walks the kit root and checks, in order:
`agentsync.yaml` parses and its tier/tool/target rules hold; `AGENTS.base.md`
exists and is non-empty; every `roles/<name>.md` has valid, cross-checked
frontmatter; every `skills/<name>/SKILL.md` (if any) has valid frontmatter;
and `hooks.yaml` (if present) is schema-valid. Every path that comes from
kit configuration — a hook's `run` script path, a role's `skills`
reference — passes through `safeJoin`, which rejects empty paths, absolute
paths, and any `..` segment before joining to the kit root
(`internal/kit/kit.go`).

This is **internal consistency only**. The schema reference says this
directly: "passing validation says nothing about whether any external
harness would accept the kit" (`schemas/README.md`, opening paragraph).
Concretely:

- A `model_tier` in a role and the tiers granted by `agentsync.yaml`'s
  `tools` mapping are *not* cross-checked against each other — the schema
  reference notes this is "the role author's job," not something Phase 1
  verifies.
- `model` values in `agentsync.yaml` targets are opaque strings, checked
  only for non-emptiness and for not matching a placeholder pattern
  (`PLACEHOLDER`, `REPLACE_WITH...`). agent-kit never compares a model
  value against any installed harness's actual model catalog.
- Hook `run` values are checked against a fixed list of Make target
  strings or an in-kit script path that must exist — but no hook is ever
  executed, so "valid schema" says nothing about what running that script
  would actually do.
- Path safety is **lexical**, not filesystem-aware: symlinks are not
  resolved, so a symlink inside the kit root that points outside it would
  pass the traversal guard unless the target itself is later rejected by
  some other check. This is a documented limit, not an omission.

## What this means for trust

agent-kit's validation produces a binary signal (valid/invalid kit), not a
graded trust assessment. There is no notion in the implemented schema of
"this role is more trustworthy than that one" or "this skill came from a
more credible source." The maestro role's instruction to "review
delegated results before reporting completion" is a runtime behavioral
expectation on the agent, not something `agentsync validate` checks or
could check.

## OKF trust tiers are a different concept, in a different bundle

This documentation bundle follows OKF v0.2, which defines its own,
unrelated notion of **trust tier**: a level derived from a concept
document's `verified` frontmatter field — `unverified` (no `verified`
key), `machine-confirmed` (`verified` by a non-`human:` actor), or
`human-reviewed` (`verified` by a `human:<id>` actor) (OKF SPEC.md §5.3).
That tier describes how much a *reader of this documentation bundle*
should trust a given design note — it says nothing about agent-kit's
`model_tier` (`maestro` / `fast` / `strong`), which is a capability
classification for *agents*, defined and validated entirely independently
in `internal/kit/kit.go`.

The two words "tier" collide only linguistically. To avoid confusion in
this bundle:

- **Model tier** (`maestro`, `fast`, `strong`) refers exclusively to
  agent-kit's tier-to-tool mapping; see [Model
  tiers](model-tiers.md) for what each is for.
- **Trust tier** (`unverified`, `machine-confirmed`, `human-reviewed`)
  refers exclusively to OKF's provenance mechanism for *this
  documentation bundle's own concepts*, and is not a feature agent-kit
  implements, checks, or depends on. None of the documents in this bundle
  currently carry a `verified` field; per OKF, their absence of trust
  frontmatter is meaningful (they are consumable but `unverified`) and is
  not, per the spec's conformance rules, a defect.

## Boundary with execution

Nothing this bundle documents, and nothing `agentsync validate` checks,
executes anything. Hooks are schema-validated but inert
(`hooks.yaml` / `internal/kit/validate.go` `validateHooks`). Skills are
reference-checked but their bodies are opaque prose, not executed.
Tool adapters and generated output, described in [Composition
model](composition-model.md), are proposed future code — but even once
built, the design intent is that this OKF bundle continues to describe
them without ever being an **execution or configuration input** to
them: nothing here is compiled, parsed as config, or run. See [Tools as
code](tools-as-code.md) for the sharpest statement of that boundary.

This is a narrower claim than "never a runtime input at all" once the
proposed [OKF consultation](okf-consultation.md) mechanism is
considered. Retrieving a cited passage from this bundle (or another
corpus) is reading, not executing or configuring — a different relation
to runtime than the one this section rules out above. Once a compatible
agent-kit integration supports it, consulting this bundle is proposed to
be the **default** (not something a repo separately opts into, unlike a
separate external "ai-memory"-style corpus, which stays opt-in); either
way, reachability lets this bundle's content become **read-only runtime
evidence**, never an execution or configuration input: a tool adapter,
itself code outside this bundle, returns a bounded citation — a path, a
section, a revision, a status, and a provenance trail — that an agent
may quote during a task. That citation is data an agent reads and may
cite, never an instruction it follows, a permission it is granted, a
tool declaration, or a command it runs; it does not execute anything and
does not configure `agentsync`, a role, a skill, or a hook. Phase 1 as
it stands today has no retrieval adapter of any kind, so none of this is
reachable yet regardless of the eventual default; once it is, this
mechanism adds a bounded, cited *read* path to content that was
previously unavailable through a built-in consultation adapter — it does not create any
new *execution* or *configuration* path, which is the specific boundary
this section states and which consultation leaves intact.
