---
type: Architecture Note
title: Coding-policy reconciliation (proposed, not implemented)
description: >-
  A proposed content-level preference policy, with pause-and-escalate for
  unsafe or unenforceable conflicts, for reconciling agent-kit's
  coding-relevant guidance against a repository's own AGENTS.md or
  CLAUDE.md, scoped to coding-only concerns, with no automatic semantic
  conflict detection and an explicitly open question about a separate,
  not-yet-identified "fundamentals" source this layer might eventually
  also check against.
tags: [agent-kit, coding-policy, reconciliation, agents-md, claude-md, proposed]
status: draft
---

# Coding-policy reconciliation (proposed, not implemented)

## What this document proposes, and what it does not

Nothing in agent-kit today compares its own coding-relevant guidance
against a repository's `AGENTS.md` or `CLAUDE.md`. Neither file is named
anywhere in `schemas/README.md`, `internal/kit`, or `cmd/agentsync`, and no
code path reads either one. This document proposes design intent for what
an agent operating under agent-kit guidance should do when a repo's own
instruction file says something different about the same coding ground.
It does not propose, and no part of agent-kit implements, any mechanism
that executes this policy; see "Behavioral guidance versus executable
enforcement" below.

The scope is deliberately narrow, a "coding-relevant overlap
only" boundary: tool-use rules, tier/delegation guidance, and
verification-contract statements — not product process, data governance,
or any other non-coding repo convention.

This document also does not invent a canonical "fundamentals" source. A
**separate, not-yet-identified source**, referred to as "fundamentals,"
is understood to exist as material this coding-policy layer would
eventually also check against or derive from — distinct from the repo's
own `AGENTS.md`/`CLAUDE.md` and distinct from agent-kit's existing
guidance. What that source actually is remains unidentified; see "Open
question: what 'fundamentals' is" below.

Nor does this document invent a universal ordering of instruction
authority (system, developer, user, repo, kit, or otherwise). See
"Authority layers versus content-level preference" below.

## Problem framing: why reconciliation, not a global override

A repository that adopts agent-kit material may already
have its own `AGENTS.md` or `CLAUDE.md`, predating or coexisting with
whatever agent-kit guidance is layered in. Those files can overlap with,
diverge from, or simply not address, the same coding-relevant ground
agent-kit's roles, tier/tool grants, and Make-targets convention cover.

Neither simple global rule is right: "agent-kit always wins" would
silently override applicable repo instructions agent-kit has no actual
conflict with; "the repo file always wins" would discard agent-kit's
coding-only guidance even where the repo file is silent or in agreement,
and would force acceptance of a repo instruction even where doing so is
not actually safe or enforceable (see "Incompatibility" below).

The proposed policy is scoped per point of overlap: at most it bypasses
the one agent-kit rule that actually and safely conflicts, leaves
everything else — on both sides — in force, and pauses rather than
guesses when a conflict cannot be resolved that simply.

## Authority layers versus content-level preference

Two different questions get conflated easily here, and this proposal
keeps them separate.

**Actual authority and permission layers** — whatever distinction a given
host or harness draws between system-level, developer-level, and
user-level instructions, and whatever permission or capability boundaries
that host actually enforces at runtime — are host-specific and documented
(if at all) by that host, not by agent-kit. agent-kit has no visibility
into this today, the same harness opacity [Boundaries and
trust](boundaries-and-trust.md) already documents for model identity
("agent-kit does not know any installed harness's model IDs or config
formats"). This document does **not** assert a universal ordering across
those actual authority layers in either direction, because agent-kit
cannot see or control that layer at all.

**Content-level preference** is the narrower question this proposal
addresses: both a repo's `AGENTS.md`/`CLAUDE.md` and agent-kit's own
coding guidance (role bodies, `AGENTS.base.md`) are typically supplied to
an agent as instructional content — prose the agent reads and is expected
to follow — rather than as a host-enforced permission grant. Within that
content layer only, this proposal prefers the repo's instruction at a
specific, safe point of overlap, because it is scoped to the concrete
repo an agent is operating in. This is a stated preference between two
pieces of instructional content, not a claim about which one a host's
actual authority system ranks higher.

**Kit content is not elevated merely for being agent-kit's own.** Nothing
in agent-kit — schema or prose — is a runtime-enforced permission system
today. `agentsync.yaml`'s tool/tier grants are validated, kit-internal
bookkeeping (`internal/kit/validate.go`), not wired to any installed
harness's actual permission enforcement (the proposed tool-adapter and
generated-output layers that would ever bind a canonical tool to a
harness-enforced permission do not exist — see [Composition
model](composition-model.md) §3–4). Role-body prose is free-form and
unvalidated beyond frontmatter ([Model tiers](model-tiers.md)).
Consequently, agent-kit prose or schema is not treated as inherently
non-bypassable simply because it originates from agent-kit; the only
thing genuinely non-bypassable is whatever permission system a host
actually enforces at runtime, outside this proposal's visibility.

**A repo instruction cannot widen a capability grant that does not
exist.** If a repo's `AGENTS.md` or `CLAUDE.md` *permits* something the
host/harness does not actually grant (e.g. "agents may run shell commands
freely" with no shell tool available), that text does not create the
capability — it is inapplicable for that session, not a license to
attempt the action. A mere permission beyond actual capability is
reported as moot: nothing to bypass or escalate, since nothing was
actually asked of the agent. Where a repo instruction instead *requires*
an action depending on an unavailable capability, that specific action is
blocked and reported pending a human resolving the authorization gap,
rather than the agent inventing a workaround. See Example 2(b).

**Safety-relevant conflicts pause regardless of the content-level
preference default.** If a disagreement touches a safety concern — not
merely a process, tooling, or style preference — the "prefer the repo
instruction" default does not apply; the action pauses and escalates. See
"Incompatibility" below.

## Applicability and scope of repo instruction files (open)

Which `AGENTS.md` or `CLAUDE.md` file (or files) are even in play for a
given agent run — a repo-root file, a nested per-directory file, a
user- or machine-global file, or some combination — is determined by
whatever a host documents about its own loading, import, and scope
behavior. agent-kit has no visibility into that mechanism and does not
assume one: no precedence is assumed between a nested file and a
repo-root file, or between a global/user-level file and a repo-local one,
in either direction.

**"Applicable," throughout this document, means confirmed loaded for the
current run** — a fact this reconciliation layer consumes as given, not
one it determines, and not the same thing as "present somewhere in the
repository tree." A file found by searching the filesystem but not
confirmed as part of what the host actually loaded into the agent's
context is not yet "applicable" for the purposes of this policy; see
"Rule provenance and diagnostics" below for the evidence this implies.

How nested and global files interact, and which takes precedence when
more than one is loaded and they disagree, is left open; see
[Decisions](decisions.md).

## Core policy

When an applicable `AGENTS.md` or `CLAUDE.md` rule differs from an
agent-kit coding-policy rule covering the same ground:

- **Bypass only the overlapping agent-kit content, and only for a
  Divergence outcome** (see "Comparison outcomes" below) — the specific
  rule that addresses the same ground as the conflicting repo
  instruction, never agent-kit's guidance for that repo as a whole. A
  **Compatible overlap** outcome bypasses nothing by definition, since
  both requirements already hold without conflict.
- **Continue obeying every other applicable repo instruction**, including
  ones agent-kit has no guidance on at all.
- **Do not bypass** where the overlap involves an actual capability
  boundary, the kit's Make-targets verification convention, or a safety
  concern — these pause and escalate instead; see "Incompatibility"
  below.
- **Warn with a precise, attributable reason** naming the specific
  conflicting rule and its exact provenance on each side (see "Rule
  provenance" below) — never a generic "conflict detected" message.
- **Suggest an improvement where one exists, naming which source it
  applies to.** A suggestion may point at the repo file (e.g. aligning it
  with the kit convention, or documenting a deliberate departure) or at
  agent-kit's own guidance (e.g. generalizing a heuristic that turned out
  too narrow) — whichever side the finding indicates would benefit. See
  Example 3.
- **Never overwrite the repo's existing `AGENTS.md` or `CLAUDE.md`.**
  Consistent with the root `README.md` Limits section ("Existing configs
  elsewhere are untouched... must not be pointed at, or synced onto,
  other projects' configuration") and `AGENTS.base.md` ("never overwrite
  unrelated configuration").
- **Block only the specific action whose authorization or required
  verification is unclear**, not the whole task, unless the ambiguity is
  genuinely global to the task at hand.

## AGENTS.md and CLAUDE.md are not equivalent

`AGENTS.md` and `CLAUDE.md` are not treated as interchangeable before
comparison. `AGENTS.md` is a cross-harness file-naming convention that
more than one coding-agent product may read; `CLAUDE.md` is a file-naming
convention originating with, and associated with, Claude Code. Neither
file's actual applicability to a given running agent is something
agent-kit can confirm independently of the host — whether either file is
loaded, and in what scope, is determined entirely by that host's own
loading behavior (see "Applicability" above), not by the file's name or
origin alone. A repo may have one, the other, both with different
content, or neither; a harness other than Claude Code loading a
`CLAUDE.md` (or the reverse) is a fact about that host's own loader, not
something this document assumes or rules out.

This layer evaluates each applicable file as its own provenance-tagged
source, never merging their content into one undifferentiated "repo
instructions" blob before comparison:

1. **They may bind different agents.** agent-kit does not know which
   harness is running (the same model-identity opacity [Boundaries and
   trust](boundaries-and-trust.md) documents); an agent should not be
   bound by instructions authored for a different harness's convention
   that was not actually loaded for it.
2. **They can disagree with each other, independent of agent-kit, when
   both are actually applicable to the same run.** That is a fact about
   the repo's own configuration, reported as its own finding, not
   silently resolved by agent-kit picking a side. See Example 2(c) for
   when this is a live conflict versus merely a latent inconsistency.

## Scope: coding-only policy

The comparison is bounded to a "coding-relevant overlap" line: the five
canonical tool classes (`read`, `search`, `shell`, `edit`, `web`),
tier/delegation guidance, and verification-contract statements. Non-coding
repo conventions — product process, data governance, domain content — are
out of scope.

## Comparison outcomes

A repo instruction confirmed absent, or not applicable per the host's own
loading rules, is **not a finding**: there is nothing to reconcile, and
agent-kit's guidance applies unmodified. This baseline case is distinct
from, and must not be reported as, any of the outcomes below. Beyond that
baseline:

1. **Non-overlap.** Different ground entirely. No bypass, no warning:
   both apply as given.
2. **Compatible overlap.** Same ground, both requirements satisfiable
   simultaneously (e.g. the repo instruction adds a stricter check on top
   of what agent-kit already requires). Reported as a confirmation
   finding; nothing is bypassed. See Example 2(a).
3. **Divergence.** Same ground, different, independently sensible
   requirements, and the repo instruction can safely take precedence at
   the content layer — bypassing only the matching agent-kit rule —
   without touching a capability boundary, the Make-targets convention,
   or a safety concern. The warn-and-suggest case. See Example 3.
4. **Incompatibility.** The repo instruction cannot safely take
   precedence by a simple content-level bypass. Each case pauses and
   escalates to a human rather than resolving automatically:
   - **Verification-contract conflict**: the repo instruction names a
     verification command other than one of the kit's Make targets (e.g.
     "run `npm test`", with no equivalent Make target in this repo).
     `hooks.yaml` states its contract as covering "all agents and hooks,"
     but only the hook `run` field is schema-enforced to this restriction
     (`internal/kit/validate.go` `validateHooks`); nothing technically
     prevents an agent from invoking a different command — the contract
     is a stated behavioral convention, not a runtime permission
     boundary. This pauses only the task's completion-verification step —
     in the shipped role flow, the post-implementation validation
     assessment maestro delegates once to the validator, which reports
     the conflict for a decision rather than bypassing the
     mandated-entry-point convention (work already done is preserved;
     unrelated actions are not blocked) — and asks a human to choose
     between (a) wrapping the repo's actual command in a Make target,
     or (b) an explicit, documented opt-out. See Example 1.
   - **Capability-widening attempt**: the repo instruction *requires* an
     action depending on a capability the running agent does not
     actually have. That action is blocked and reported pending
     authorization; the agent does not invent a substitute. (Contrast
     Example 2(b), where the repo instruction only *permits* an
     unavailable capability — that case is moot, not an incompatibility.)
   - **Safety-relevant conflict**: the disagreement concerns a safety
     property, not a process or tooling preference. Pauses regardless of
     which side would otherwise be preferred.
5. **Unreadable or ambiguous.** An applicable file exists, but its
   content cannot actually be resolved (unreadable, malformed) or its
   wording is too ambiguous to tell whether it covers the same ground as
   the agent-kit rule. Reported as a diagnostic gap, distinct from
   "confirmed absent" — absence of resolvable content is not evidence of
   non-overlap. Only the action depending on the unclear instruction is
   blocked.

### No automatic semantic conflict detection

Reliably sorting arbitrary free-text rules into the outcomes above
requires understanding what a prose instruction *means* well enough to
judge whether it covers "the same ground" as another. Role bodies are
free-form and unvalidated beyond frontmatter ([Model
tiers](model-tiers.md): "role bodies are free-form and unchecked beyond
frontmatter"); the same is true of `AGENTS.md`/`CLAUDE.md` content
generally. This document does not propose, and no part of agent-kit
implements, a semantic classifier for this. What is proposed is a
structural and provenance framework that a human, or an agent exercising
the same interpretive judgment a role author already exercises, can
apply — not an automated conflict detector.

## Rule provenance and diagnostics

A finding is only useful if each side is attributable. Proposed minimal
provenance fields per rule cited in a finding:

- **source** — the agent-kit file (e.g. `roles/maestro.md`) or the
  repo file (`AGENTS.md` or `CLAUDE.md`) the rule comes from.
- **repo-relative path** — distinguishing, for example, a repo-root
  `AGENTS.md` from a nested `services/mle/AGENTS.md`, since these are not
  assumed equivalent (see "Applicability" above).
- **host/harness identity**, if the running session reports one — which
  host is evaluating the instruction matters, since applicability and
  any actual permission enforcement are host-specific.
- **loaded-for-this-run evidence** — confirmation that the cited
  instruction was actually part of what the host loaded for the current
  agent, not merely found by searching the repo tree (see
  "Applicability" above). Where this cannot be confirmed, the finding
  says so explicitly rather than assuming applicability.
- **scope** — what ground the rule covers, in agent-kit's closed
  vocabulary where applicable (a canonical tool, a tier, a verification
  step) or in plain language otherwise.
- **location** — the section or line inside the source file.
- **version/commit** — if the environment or host exposes one. Whether
  this is available depends on whether the relevant files are tracked
  under version control and whether the host surfaces that to the agent;
  this proposal does not assume either way. Where undeterminable, that
  absence is itself reported ("version unknown"), not silently omitted.

## Behavioral guidance versus executable enforcement

Everything above is behavioral guidance — prose an agent reads and is
expected to follow, the same category as role bodies today. Whether, and
how, this policy could ever be checked mechanically — a hook, a Make
target, a CI step — is explicitly future work:

- `hooks.yaml` entries are schema-validated today but never executed
  (`internal/kit/validate.go` `validateHooks`; see [Boundaries and
  trust](boundaries-and-trust.md)).
- Hook execution is deferred until after a Phase 2 generator lands, and
  is explicitly out of Phase 2's own scope ([Architecture
  overview](architecture-overview.md); [Rollout and acceptance
  gates](rollout-and-acceptance-gates.md), Phase 3).
- No CI configuration exists in this kit's own repository today.

Any future executable surface for this policy would additionally need to
respect the kit's existing contract that hooks (and, per `hooks.yaml`'s
own wording, agents) only call Make targets — though today only the hook
`run` field is schema-enforced to that restriction; agent behavior itself
is unenforced. Building that executor is out of scope for this document.
It also could never live in this `docs/design/` bundle itself: per [Tools
as code](tools-as-code.md), anything that executes is code with a
documented interface outside this bundle.

## Reviewer findings and report output

Proposed shape, not implemented:

- **Interim warnings versus a final report.** A warning or pause message
  surfaced at the point a conflict is encountered during a task (like the
  illustrative messages in the examples below) is interim — tied to that
  moment in the task. A **final report** aggregates every finding from
  the comparison pass, regardless of when each was surfaced, into one
  reviewable artifact.
- **One report per comparison pass**, listing each finding with: its
  outcome classification; the full provenance of each side (see "Rule
  provenance" above); for a Divergence finding, the suggested text and
  which source it applies to; for an Incompatibility finding, an explicit
  "escalate" marker and which action is blocked, never an applied
  verdict.
- **Evidence** — what was actually inspected (e.g. "agent-kit role file X
  was read," "repo `AGENTS.md` at path Y was confirmed loaded"),
  following `AGENTS.base.md`'s existing reporting discipline: "state what
  changed, what was verified, and anything skipped or uncertain."
- **Verification status is reported honestly.** Where a check could not
  actually run — paused pending a human decision, deferred to CI, or
  blocked on a capability gap — the report says so and why. It never
  claims a check passed that did not run, and never overstates a paused
  case as an unresolvable impossibility when the real status is "not yet
  decided" or "deferred."
- **The report is reviewed by a human, not auto-applied.** Nothing here
  authorizes automatically editing a repo's `AGENTS.md` or `CLAUDE.md`.

## Open question: what "fundamentals" is

A separate source, referred to as "fundamentals," is understood to be
material this coding-policy layer would eventually also check against or
derive from — distinct from both the repo's `AGENTS.md`/`CLAUDE.md` and
agent-kit's own existing guidance. No candidate document, location,
format, or owner is proposed or assumed here. Until it is identified,
every reference to "agent-kit coding-policy guidance" in this document
means the guidance that already exists today — role bodies and
`AGENTS.base.md` (free-form prose, checked only for frontmatter shape and
non-emptiness, not content-validated) and the Make-targets convention
stated in `hooks.yaml` — not a not-yet-defined "fundamentals" document.
See [Decisions](decisions.md).

## Proposed acceptance criteria

If this layer is ever built:

- `AGENTS.md` and `CLAUDE.md` are evaluated and reported as separate
  sources, never merged before comparison.
- Every actual point of overlap produces a finding classified into
  exactly one of: Non-overlap, Compatible overlap, Divergence,
  Incompatibility, or Unreadable-or-ambiguous. A confirmed-absent or
  not-applicable instruction is never reported as a finding.
- A bypass of agent-kit's own guidance happens only for a Divergence
  finding; Compatible overlap bypasses nothing, and Incompatibility and
  Unreadable-or-ambiguous findings never silently collapse into an
  auto-approved bypass.
- A verification-contract conflict always pauses and asks a human,
  offering a Make-wrapper option and an explicit opt-out option, and
  blocks only completion verification for the affected task — not the
  whole task's other actions, and not by claiming the repo's command is
  runtime-forbidden.
- A capability-widening permission (not required) is reported as moot; a
  capability-widening requirement blocks only the dependent action
  pending authorization.
- A safety-relevant conflict pauses regardless of the content-preference
  default.
- Every Divergence bypass carries a precise reason naming both sides'
  full provenance (including host identity, repo-relative path, and
  loaded-for-this-run evidence), a suggestion attributed to whichever
  source it improves, and a warning surfaced to whoever reviews the
  agent's work.
- No repo `AGENTS.md` or `CLAUDE.md` file is ever edited or overwritten
  by the reconciliation process itself.
- No universal authority ordering across host-level authority layers is
  asserted; the mechanism operates only at the content-preference layer.
- No report claims semantic-conflict-detection reliability beyond what is
  structurally derived; an undeterminable comparison is reported as
  Unreadable-or-ambiguous, not guessed.
- Execution of this check (hook, Make target, or CI) remains
  unimplemented until this design is agreed and the generator/
  hook-execution gates in [Architecture
  overview](architecture-overview.md) and [Rollout and acceptance
  gates](rollout-and-acceptance-gates.md) are reached.

## Examples (illustrative, not implemented)

### Example 1: verification-contract conflict — pause completion verification only

Premise: a repo's `AGENTS.md` states "Run `npm test` before completing
any task," and this repo defines no Make target equivalent to `npm
test`. `hooks.yaml`'s stated contract — "all agents and hooks only call
Make targets" — is agent-kit's existing convention; `AGENTS.base.md`'s
verification section now carries that convention in delegated form —
no role but the validator executes a check, post-implementation
validation is delegated once to it, and execution follows the
project's mandated entry points — and is cited here only as the
convention a coding-policy layer would carry into an adopting repo,
not as a requirement that repo is already bound by independent of
adoption. Both address the same
ground — what counts as this task's verification — with genuinely
different commands. Nothing technically prevents an agent from invoking
`npm test` directly: only the hook `run` field is schema-enforced to
Make targets (`internal/kit/validate.go` `validateHooks`); this is a
stated convention in tension, not a runtime restriction.

**Outcome: incompatibility (verification-contract conflict) — pause
completion verification only.** Work already done stands; only the step
of treating the task as verified and reporting completion is blocked
pending a human decision. The agent neither silently runs `npm test`
(departing from the kit's convention without a decision) nor silently
declares the task verified against a nonexistent Make target.

Illustrative interim pause message (surfaced when completion is about to
be reported, ahead of any final report): *"Verification-contract
conflict: repo AGENTS.md ('Verification' section) specifies `npm test`;
this repo defines no equivalent Make target, and agent-kit's convention
(`hooks.yaml`) is that agent-kit-composed agents use Make targets for
verification. Completion verification is paused, not failed — work done
so far is preserved. A human should choose: (a) add a Make target (e.g.
`make test`) wrapping `npm test`, or (b) record an explicit, documented
opt-out for this repo."*

If the eventual decision is to defer verification to CI entirely, the
final report states "verification skipped — deferred to CI per repo
decision," never that verification passed, and never that verification is
architecturally impossible — the accurate status is "not available
locally, deferred by decision."

### Example 2: compatible overlap, a permission that cannot widen capability, and a genuine repo-internal contradiction

A repo component has both an `AGENTS.md` and a `CLAUDE.md`.

**(a) Compatible overlap.** `AGENTS.md`: "Treat any `make lint` failure as
blocking before marking a task complete." agent-kit's guidance already
routes post-implementation validation through the repo's mandated
entry points — Make targets such as `make lint` in this kit: maestro
runs no checks itself, and the validator it dispatches after its
integration review proposes those entry points and reports their
results (`roles/maestro.md`, `roles/validator.md`). Fully consistent —
nothing is bypassed. Reported as a compatible-overlap confirmation, no
warning needed.

**(b) A permission that cannot widen capability.** `AGENTS.md`: "Agents
may run shell commands freely for build and test purposes." Suppose the
running agent's session has no shell tool available at all — a fact
about the host's runtime grant, not about `agentsync.yaml` (schema-
internal bookkeeping, not runtime enforcement; see "Authority layers
versus content-level preference" above). This permissive text cannot
create a capability the host has not granted. Since it is a permission,
not a requirement, this is reported as moot: nothing to bypass or
escalate, since nothing was actually asked of the agent. Had `AGENTS.md`
instead *required* a shell-dependent action, that action would be blocked
and reported pending authorization.

**(c) A genuine repo-internal contradiction.** `AGENTS.md` states an
obligation: "For builds, agents MUST invoke the build tool via direct
shell commands, never through a wrapper script." `CLAUDE.md` states the
opposite obligation: "Claude must not invoke shell commands directly for
builds; use the designated build-script wrapper only." Both are
requirements, not permissions, on the same ground — how a build must be
invoked — and no single build action can satisfy both: a genuine
contradiction, unlike the permission-versus-narrowing-prohibition pair in
2(b).

This is a live conflict for a given agent only if both files are
confirmed applicable to that agent's run per the host's own loading rules
(see "Applicability" above) — there is no presumption that `AGENTS.md`
and `CLAUDE.md` bind the same running agent at the same authority merely
because both exist in the repo tree. Where a host confirms both are
loaded for the current run, this is reported as a repo-internal
inconsistency finding, citing both files' exact sections and full
provenance, left for the repo's maintainers to resolve — not resolved by
agent-kit choosing a side. Where only one is confirmed loaded, the other
instruction is reported as not applicable to this run rather than treated
as part of a live conflict, though the inconsistency itself is still
worth surfacing to maintainers.

### Example 3: a safe divergence — bypassing only advisory guidance

`roles/maestro.md`'s delegation guide is purely advisory: "fast:
mechanical edits... strong: deep refactors..." — prose judgment, no
capability grant, no verification contract, no safety implication. A
repo's `AGENTS.md` states a project-specific refinement: "Route any
change touching the billing module to the strong tier regardless of size,
due to past incidents." Same ground — which tier handles a given change —
different specifics, and following the repo's narrower rule leaves
nothing else unsatisfiable, touches no capability boundary, and raises no
safety concern.

**Outcome: divergence.** The repo's rule is preferred for billing-module
changes; only agent-kit's generic heuristic is bypassed for that specific
case, with every other part of the delegation guide remaining in force.

Illustrative warning: *"Bypassing agent-kit's generic delegation
heuristic (`roles/maestro.md`, 'Delegation guide') for
billing-module changes: repo AGENTS.md ('Delegation' section) requires
routing these to the strong tier regardless of size, citing past
incidents. Suggestion: either agent-kit's delegation guide could be
generalized to account for domain-sensitive modules generally (a
suggestion for agent-kit's own guidance), or this repo's AGENTS.md could
document the specific incidents that motivated the exception (a
suggestion for the repo's own file)."*

## Relationship to the rest of this bundle

- The coding-only scope keeps the "coding-relevant overlap only"
  boundary, specialized rather than widened.
- The non-overwrite rule is consistent with the constraint already
  confirmed in [Decisions](decisions.md) and the root `README.md` Limits
  section.
- "No automatic semantic conflict detection" and "role bodies are
  unvalidated" restate positions [Model tiers](model-tiers.md) and
  [Boundaries and trust](boundaries-and-trust.md) already take; this
  document does not propose Phase 1 gain that capability.
- "Kit content is not elevated merely for being agent-kit's own" restates
  the harness-opacity and validate-only boundaries in [Boundaries and
  trust](boundaries-and-trust.md) and [Composition model](composition-model.md)
  §3–4, applied to the reconciliation question.
- The executable-enforcement question stays bounded by [Tools as
  code](tools-as-code.md)'s code-not-OKF-concept boundary and the
  existing hook-execution deferral; this document, being in
  `docs/design/`, could never itself be that executor.

See [Decisions](decisions.md) for this layer tracked as unresolved,
alongside the open "fundamentals" source, authority-layer, and
nested/global-file-precedence questions specifically.
