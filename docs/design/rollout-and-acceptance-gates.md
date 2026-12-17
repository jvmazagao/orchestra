---
type: Architecture Note
title: Rollout and acceptance gates (proposed)
description: >-
  A proposed phase sequencing for agent-kit beyond Phase 1, and the
  acceptance gate each phase would need to pass before the next begins.
tags: [agent-kit, rollout, phase-2, proposed]
status: draft
---

# Rollout and acceptance gates (proposed)

## What is confirmed about sequencing today

The root `README.md` establishes one ordering constraint as settled, not
proposed: hook execution — "including `blocking` semantics and any
hooks" — is deferred until *after* the generator lands, and is explicitly
"not part of Phase 2." Phase 2 itself is named but not built: no
generator and no per-harness documentation exist in the current module.
Phase 1 already ships one neutral starter skill (`context-task`) and four
roles (`maestro`, `ranger`, `designer`, `builder`) while remaining
validate-only; generation, harness integration, and runtime consultation of
any kind remain unimplemented.
Beyond that one ordering fact and the existing Phase 1 implementation, no
rollout plan, timeline, or gate is committed anywhere in the repository
today.

Everything below proposes a sequencing for the work the README already
names, plus the tool-adapter proposals elsewhere
in this bundle, structured as gates — conditions a phase should satisfy
before the next phase begins. None of these gates are implemented or
agreed as commitments; they are a proposed shape for discussion.

## Proposed phase sequence

### Phase 1 — validate-only (implemented)

Status: done. `agentsync validate` checks kit-internal consistency across
`agentsync.yaml`, `AGENTS.base.md`, `roles/`, `skills/`, and `hooks.yaml`.
Nothing is generated or executed. This is the baseline every later phase
builds on and must not regress.

**Gate out of Phase 1 (proposed):** before any Phase 2 work begins, the
schema and validation behavior described in `schemas/README.md` should be
treated as stable enough that a generator can target it without the
target shifting under it mid-design — i.e., schema changes and generator
design should not proceed in parallel without explicit coordination.

### Phase 2 — generation/sync (proposed, not implemented)

Scope, per the existing roadmap: generation/sync of harness-native
configs, behind a documented schema-version check, and per-harness
documentation. The README already states the precondition explicitly:
"Any future generation (Phase 2+) must re-check the documented schema
versions before emitting anything tool-specific." The README's Phase 2
roadmap text does not itself mention starter skills; the gate below
addresses starter skills only in case any are added as part of or
alongside Phase 2 work, not as a claim that the roadmap commits to
shipping more of them.

**Proposed acceptance gate for Phase 2:**

- A documented schema-version check exists and is exercised before any
  generation step runs, per the README's own stated precondition.
- Generated output is demonstrably confined to locations the generator
  itself controls and never overwrites a kit's own source files
  (`agentsync.yaml`, `roles/`, `skills/`, `hooks.yaml`) or any
  configuration outside the kit.
- The tool-adapter boundary described in [Tools as
  code](tools-as-code.md) holds: generation logic is code with a
  documented interface, and no part of it is expressed as, or dependent
  on, content in this `docs/design/` bundle.
- Starter skills, if shipped, pass the same `validateSkill` schema that
  Phase 1 already enforces for user-authored skills — no special-cased
  validation path for starter content.

This gate is proposed, not agreed; it exists so that "Phase 2 is done" has
a checkable definition rather than being declared by fiat.

### Phase 3 — hook execution (named, not scoped)

The README names this phase only by exclusion: it comes after the
generator, and is explicitly out of Phase 2's scope. No design for it
exists in this bundle or elsewhere in the repository. Proposing its gate
now would be asserting a shape for work that has not been scoped even at
the proposal level the other phases have reached, so this document
deliberately stops at naming its position in the sequence rather than
inventing acceptance criteria for it.

### Role-set evolution: ranger and builder (implemented role content, within Phase 1)

The reshaped role set is implemented, not proposed: `roles/ranger.md`
(read/search only, producing an evidenced impact tree), `roles/maestro.md`
(confirming file ownership and stack profile from that tree and any
designer plan), `roles/designer.md` (narrowed to UI/UX planning and review,
no `edit`), and `roles/builder.md` (implementing against maestro's
reconciled spec) all exist in the repository today (see [Composition
model](composition-model.md) §1 and [Decisions](decisions.md)). This did
not depend on Phase 2 generation — it is new role
files and role-body instructions, the same kind of artifact Phase 1 already
validates, not a new validated mechanism. No new acceptance gate was needed
for it beyond the existing Phase 1 schema: `agentsync validate`'s schema
applies to all four role files exactly as it applies to any role —
kebab-case naming, tier and capability enumerations, and skill-reference
resolution — without requiring any schema change for the four-role split;
this describes the check's unchanged scope, not a record that the command
has been run against these specific files. The stack-profile-gated
skill-routing policy described in each role's body remains a behavioral
instruction, not a schema-enforced rule: `agentsync validate` does not
select, attach, or verify skill routing at validation time, confirm a stack
profile, or distinguish a granted skill from one merely confirmed
"available" by the host — host-confirmed availability is not a grant and
implies no automatic injection, and an unknown profile means role-only with
zero definitive stack skills even when a stack skill has been granted to
the run. No runtime orchestration mechanism sequences these roles or hands
a task between them — that distinction (authored role content versus
runtime orchestration) is unaffected by these roles now existing.

## What this document does not do

It does not commit to dates, owners, or a decision to build any of Phase
2 or Phase 3. It proposes gate *conditions*, not a
schedule. See [Decisions](decisions.md) for the confirmed/unresolved
split this sequencing rests on.
