---
okf_version: "0.2"
---

# agent-kit design docs

This bundle is a set of design notes about agent-kit: why it is shaped the
way it is today, how its pieces are meant to compose, and what is proposed
but not yet built. It follows the [Open Knowledge Format v0.2
spec](https://github.com/GoogleCloudPlatform/open-knowledge-format/blob/main/SPEC.md):
each document below is a concept file with a `type` in its frontmatter,
and this file is the bundle's reserved `index.md` (no frontmatter of its
own beyond `okf_version`).

**Scope.** This bundle is documentation only. Today, nothing here is
loaded, parsed, or executed by `agentsync`, by any role, skill, or hook,
or by any harness. It is not bundled into `AGENTS.base.md`, any
`roles/<name>.md`, or any `skills/<name>/SKILL.md`, and it is not
referenced from `agentsync.yaml` or `hooks.yaml`. See
[Tools as code](tools-as-code.md) for why that separation is
deliberate, and [Decisions](decisions.md) for what else is confirmed
versus still open. A separate exception to this is proposed, not
implemented: see [OKF consultation](okf-consultation.md) for a mechanism
under which an agent could retrieve bounded, cited, read-only passages
from this bundle or another corpus as evidence — never loaded wholesale,
never executable, and never a substitute for this scope statement as a
description of Phase 1 today, which still has no retrieval adapter of
any kind. Consulting this bundle specifically is proposed as the
**default** behavior once a compatible agent-kit integration supports
it, not something a repo must separately opt into; consulting a
separate "ai-memory"-style store or other external documentation corpus
remains **optional**, gated behind a plugin or hook a repo must
explicitly enable. "Default" here describes a future, compatible
integration's behavior, not a capability Phase 1 has today.

## Architecture

* [Architecture overview](architecture-overview.md) - why agent-kit is split into a validate-only Phase 1 and a proposed, unimplemented Phase 2
* [Composition model](composition-model.md) - how a role, its skills, a proposed tool-adapter layer, and generated output are meant to relate
* [Boundaries and trust](boundaries-and-trust.md) - what `agentsync validate` actually checks, and how this bundle's OKF trust tiers differ from agent-kit's model tiers
* [Tools as code](tools-as-code.md) - why tool adapters are code with a documented interface, and why this bundle never executes anything
* [OKF consultation (proposed)](okf-consultation.md) - a read-only retrieval mechanism for citing this bundle or an external corpus as evidence for a relevant coding or architecture decision; consulting this bundle defaults to on once a compatible agent-kit integration exists (not a current Phase 1 capability), while external ai-memory/documentation consultation remains opt-in and plugin/hook-gated; distinguished from an executable runbook, an instruction, a tool declaration, or a runtime contract
* [Context assembly and tool selection (proposed)](context-assembly-and-tool-selection.md) - a once-per-task, bounded context packet started from an initial least-privilege exploration step, with targeted (not full) escalation on essential gaps, scope changes, or discovered contradictions, and a least-privilege tool-selection discipline before later nontrivial solution or tool choices; distinguishes confirmed-applicable instructions from quoted/retrieved evidence, fills the context-assembly/tool-selection gap OKF consultation leaves open, and never widens a capability grant or shortcuts runbook-validation approval

## Integration

* [Coding-policy reconciliation (proposed)](coding-policy-reconciliation.md) - a proposed content-level preference, warn-and-suggest, and pause-on-incompatibility policy for reconciling agent-kit's coding-only guidance against a repo's `AGENTS.md` or `CLAUDE.md`, distinguishing that from actual host authority/permission layers, with no automatic semantic conflict detection and no overwriting of existing repo configuration
* [Runbook validation guardrails (proposed)](runbook-validation-guardrails.md) - a proposed design for agent-triggered, Make-target-mediated `.env` validation requiring enforced OS-level isolation and enforced network-egress mediation as refuse-if-absent prerequisites (not optional hardening), after council/security review found same-identity execution and unmediated egress insufficient; documents the residual risks that remain even with those boundaries in place

## Governance

* [Source of truth](source-of-truth.md) - which files are authoritative for which agent-kit facts
* [Model tiers](model-tiers.md) - the maestro/fast/strong tier taxonomy and what each is for
* [Rollout and acceptance gates](rollout-and-acceptance-gates.md) - a proposed phase sequencing and the gates between phases
* [Decisions](decisions.md) - what is confirmed versus still open, in one place
