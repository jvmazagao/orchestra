---
type: Architecture Note
title: OKF consultation (proposed, not implemented)
description: >-
  A proposed mechanism for an agent to retrieve bounded, cited, read-only
  evidence from this OKF documentation bundle or an external corpus for a
  relevant coding or architecture decision. This bundle's own
  consultation is user-confirmed as the default behavior once a
  compatible agent-kit integration supports it — not opt-in per repo —
  while a separate "ai-memory" or other external corpus remains
  optional, consulted only via a plugin or hook a repo explicitly
  enables. Phase 1 has no retrieval adapter today, so "default" describes
  a future integration's behavior, not a current capability. Distinguishes
  that retrieval from an executable runbook, an instruction, a permission
  grant, a tool declaration, or a runtime contract, and from the
  already-documented runner-controlled Make execution and any
  context-assembly or tool-selection mechanism.
tags: [agent-kit, okf, consultation, evidence, provenance, trust, proposed]
status: draft
---

# OKF consultation (proposed, not implemented)

## What this document proposes, and what it does not

No code path in `internal/kit` or `cmd/agentsync` reads `docs/design/`
today, this bundle is not referenced from `agentsync.yaml`, a role's
frontmatter, a skill's frontmatter, or `hooks.yaml`, and no built-in OKF
retrieval adapter exists anywhere in the current module — [Index](index.md)
and [Tools as code](tools-as-code.md) state this plainly. This document
does not change that fact, and it makes no claim about agents in
general: an agent's ordinary `read`/`search` tool use already consults a
repository's own project documentation and source code as a matter of
course (see "Default evidence base" below) — that is existing,
unremarkable behavior, not something this proposal introduces or needs
to introduce. What does not exist today, specifically, is a *built-in
OKF-bundle-aware consultation mechanism*: code that indexes this bundle
(or another OKF-structured corpus) as a distinct, citable evidence
source, separate from ordinary file reading, and returns bounded,
provenance-tagged results.

This document proposes one addition, with two different enablement
postures the user has settled as distinct from one another: once a
compatible agent-kit integration supports retrieval, consulting **this
OKF design bundle** is the **default** behavior for a relevant coding or
architecture decision — not something a repo must separately opt into —
while consulting a **separate "ai-memory" store or other external
documentation corpus** remains **optional**, gated behind a plugin or
hook a repo must explicitly enable. Either way, a retrieved passage is
never executed, never loaded wholesale, and never treated as an
instruction or a permission grant. "Default" here describes the
behavior of a future, compatible integration once built — it does not
describe Phase 1 as it exists today, which has no retrieval adapter of
any kind; see "Today versus proposed" below for why these are not in
tension.

No registry, adapter, plugin schema, or hook event for this exists in
the current module. This is design intent, in the same unimplemented,
proposed category as the tool-adapter layer ([Composition
model](composition-model.md) §3, [Tools as code](tools-as-code.md)) and
the runbook-validation-guardrails proposal — and, like those, it must
not be read as describing something that runs today.

## Today versus proposed: the two claims are not in tension

[Index](index.md)'s scope statement and [Decisions](decisions.md)'s
confirmed item that "this documentation bundle is not executable, is not
bundled into any agent configuration, and is not read by any code path
in the current module" remain true, unconditionally, as a description of
Phase 1 as it exists today. Nothing proposed here retroactively changes
what `agentsync validate`, any role, any skill, or any hook does right
now. What this document adds is a forward-looking mechanism: a future
integration, external to `internal/kit` and `cmd/agentsync`, that — once
built and once it qualifies as "compatible" (see "What remains
unresolved" below) — would let an agent look up cited evidence from this
  bundle by default, rather than relying on incidental ordinary file reads
  for its content. Calling this bundle's
consultation "the default" describes the behavior such a future,
compatible integration would have; it is not a claim that any
integration today has that behavior, and it does not retroactively make
this bundle reachable before one exists. "Not currently loaded" (a fact
about today, true of every integration that exists right now) and "a
future, compatible integration would default to consulting this bundle"
(a design intent for later) describe two different times and do not
contradict each other; see the corresponding edits recorded in
[Decisions](decisions.md).

## Default evidence base: project docs and code, unconditionally

The default, always-on evidence an agent reasons from is a repository's
own project documentation and source code — the same material
[Source of truth](source-of-truth.md) already treats as authoritative
for agent-kit's own facts, and the same category root `AGENTS.base.md`'s
"read before editing" instruction already assumes. This default does not
depend on any plugin, hook, or integration: it is simply what "read the
repo" already means, true today and unconditionally, and nothing in this
proposal gates or conditions it. This is distinct from, and unaffected
by, the proposed default described above for consulting this OKF bundle
specifically — that default depends on a future, compatible integration
existing; this one does not depend on anything beyond ordinary agent
operation. The question this document actually addresses is narrower:
what happens, in addition to this always-true default, once consultation
of this bundle or an external corpus becomes possible.

## What "OKF consultation" would add: default for this bundle, opt-in for external corpora

Beyond the default evidence base above, two distinct kinds of additional
corpus are in scope here, and this document deliberately does not treat
them the same way:

- **This OKF design bundle (`docs/design/`) — default, once a compatible
  agent-kit integration exists.** When an agent is operating under an
  agent-kit integration that supports OKF-bundle retrieval, consulting
  this bundle for a relevant coding or architecture decision is the
  **default** behavior — a repo does not need to separately opt in for
  this bundle's own content to be consultable. This is a user-confirmed
  settled decision about *this bundle specifically*: it is this kit's own
  design documentation, already versioned and shipped alongside the kit
  it describes, and the integration supporting it is itself part of
  "compatible agent-kit integration" by construction.
- **A separate "ai-memory" store or other external documentation corpus
  — optional, plugin/hook-gated.** Any corpus beyond this bundle itself
  — an "ai-memory"-style store, or other external project documentation
  not already covered by the default evidence base — is consulted only
  as an optional addition, enabled explicitly via a plugin or hook a
  repo or installation chooses to turn on. Absent that enablement, such
  a corpus is not consulted at all, and neither the default evidence
  base nor this bundle's own default consultation is affected either
  way.

**Why "default" does not mean "already happening."** Phase 1, as it
exists today, has no retrieval adapter of any kind — not for this
bundle and not for any external corpus (see "Today versus proposed"
above). "Default" describes what a future, compatible agent-kit
integration would do once built: consult this bundle without requiring
a repo-level opt-in switch for that specific corpus. It does not
describe anything Phase 1 does today, and it is not a claim that this
bundle is somehow already reachable — [Tools as code](tools-as-code.md)
and [Boundaries and trust](boundaries-and-trust.md)'s "no execution or
configuration input" guarantee continues to hold exactly as before
until such an integration is built.

**What remains genuinely open, as opposed to settled:** the concrete
shape of "compatible agent-kit integration" — what capability or version
check an integration would need to pass to be considered compatible,
whether a repo or operator can override the default (disable this
bundle's own consultation, or force it off for a given task), and the
enablement surface's format for the *external*-corpus case. Today's
`hooks.yaml` schema cannot express either "this bundle is now
consultable by default" or "enable consultation of external corpus X":
its `run` field accepts only the four Make-target strings or an in-kit
script path, and its `on` field accepts only the four canonical hook
events (`internal/kit/kit.go` `MakeCommands`, `HookEvents`;
`schemas/README.md`, "hooks.yaml"). Neither is a reuse of the existing
hook schema — both are a new, unbuilt surface, whatever shape each
eventually takes (a new hook event, a capability/version check baked
into the integration itself, a separate plugin manifest for the external
case, or something else). This document does not assert that shape, for
the same reason [Tools as code](tools-as-code.md) does not assert a
tool-adapter's concrete interface: asserting one here would misstate a
proposal as a decision. See [Decisions](decisions.md) for these tracked
as unresolved.

## The mechanism is a tool adapter, not a new canonical tool

Whether reaching this bundle by default or an external corpus by opt-in,
consultation is proposed to work through the same
tool-adapter concept [Composition model](composition-model.md) §3 and
[Tools as code](tools-as-code.md) already describe: code, with a
documented interface, that an agent at a given tier invokes, consuming
agent-kit's already-closed vocabulary — the `read` and `search` canonical
tool names, scoped to whichever tiers a repo's `agentsync.yaml` grants
them (`internal/kit.CanonicalTools`). This is deliberately not a proposal
for a sixth canonical tool; it reuses the existing, validated boundary
that a tool adapter's *input* is fixed by what already exists, while its
*output* — here, a set of citations — is the open, unimplemented part
(same split [Tools as code](tools-as-code.md) draws generally).

The adapter **indexes and searches** a corpus and **reads** only the
specific document(s) a query resolves to; it does not load an entire
bundle into context. Each result it returns is bounded and carries, at
minimum:

- **path** — the file (and, where applicable, the corpus) the passage
  comes from.
- **section** — the heading or anchor within that file, not merely "the
  whole document."
- **revision** — a version or commit identifier where the environment
  exposes one, the same "version/commit, if available — else state
  'version unknown'" discipline [Coding-policy
  reconciliation](coding-policy-reconciliation.md)'s provenance fields
  already require for a different comparison.
- **status** — the cited document's own lifecycle marker, where present:
  this bundle already uses `status: draft` on proposals still open
  ([Coding-policy reconciliation](coding-policy-reconciliation.md),
  [Runbook validation guardrails](runbook-validation-guardrails.md),
  [Rollout and acceptance gates](rollout-and-acceptance-gates.md)) and
   leaves it absent (defaulting to stable, per OKF SPEC.md §5.4) on
   other documents. Stable status alone does not prove implementation.
- **current-vs-proposed framing** — whether the cited passage describes
  something implemented today or something proposed and unbuilt, the
  same distinction [Decisions](decisions.md) exists to keep explicit
  across this entire bundle.
- **provenance** — whatever `sources`, `generated`, or `verified`
  frontmatter the cited concept document itself carries (OKF SPEC.md
  §5), returned as-is, not summarized into a verdict.

"Bounded" means the adapter returns the specific passages a query
resolves to, not a wholesale dump of a corpus — this is the concrete
mechanism by which "no OKF content is automatically loaded wholesale"
holds even once a corpus (this bundle by default, or an external corpus
by opt-in) is reachable.

## Automatic invocation for a relevant decision

Whether reaching this bundle by default (once a compatible integration
exists) or an external corpus a repo has opted into, the proposal is
that consultation is **automatically invoked for a relevant coding or
architecture decision** — not only when a user or agent explicitly asks
it to consult the corpus. The trigger is the decision's content, not an
explicit request for lookup. Three things qualify this, all deliberate:

- **Corpus reachability is still scoped per corpus.** This bundle being
  default-consultable under a compatible integration does not, by
  itself, make any external corpus reachable; an "ai-memory" store or
  other external documentation remains reachable only once its own
  plugin or hook is explicitly enabled (see "What 'OKF consultation'
  would add" above). Automatic invocation never reaches an external
  corpus a repo has not opted into, merely because this bundle's own
  default consultation is active.
- **"Default" is conditioned on a compatible integration existing**, not
  on every agent-kit-adjacent session automatically. An agent running
  under an integration that has not implemented OKF-bundle retrieval
  simply has no mechanism to consult this bundle at all — the same "no
  built-in OKF retrieval adapter exists" fact stated above continues to
  hold for any integration that has not built one, default posture
  notwithstanding.
- **Automatic does not mean unconditional.** A lookup is not forced when
  the decision at hand is obviously unrelated to anything a given,
  reachable corpus could plausibly speak to. The point of the relevance
  gate below is precisely to withhold invocation in that case, not to
  consult every reachable corpus for every decision regardless of fit.

### The relevance gate: coding and architecture decisions generally

"Relevant," for this purpose, means **a coding or architecture decision
generally** — not narrowed to a fixed checklist of agent-kit-specific
concerns. This is deliberately broader than, and must not be conflated
with, the narrower "coding-relevant overlap" scope [Coding-policy
reconciliation](coding-policy-reconciliation.md) uses for its own,
different purpose (reconciling agent-kit's own guidance against a repo's
`AGENTS.md`/`CLAUDE.md`, scoped to the five
canonical tool classes and tier/verification conventions specifically).
That narrower scope answers "what ground does agent-kit's own
coding-policy guidance cover?" — a question about *this kit's*
guidance. OKF consultation answers a different question: "is the
decision an agent is making right now the kind of decision where
checking available documentary evidence is worth a bounded lookup?" —
which covers the ordinary range of coding and architecture work:

- API or library selection and version choices.
- Refactors, including cross-cutting ones.
- Module or component boundary decisions.
- The five canonical tool classes, tier/delegation choices, and
  verification-contract statements (a subset of this broader ground, not
  its full extent).
- This bundle's own Architecture and Governance topics — component
  boundaries, the tool-adapter/generated-output split, the
  validate/execution boundary, phase sequencing — when the task at hand
  concerns agent-kit itself.

A decision genuinely outside coding or architecture altogether — a
product-process question, a domain-content question unrelated to how
code is written or structured, scheduling, or similar — does not trigger
automatic consultation; there is nothing for a coding/architecture
evidence lookup to plausibly contribute there, and invoking one anyway
would be the "forced lookup when obviously irrelevant" this proposal
specifically avoids. This gate is a scoping rule for *when* the adapter
is invoked automatically, not a claim that the adapter can itself judge
relevance with full semantic reliability — the same "no automatic
semantic conflict detection" limit [Coding-policy
reconciliation](coding-policy-reconciliation.md) already states for a
structurally similar judgment call applies here: a human, or an agent
exercising the same interpretive judgment a role author already
exercises, decides whether a given decision falls inside this broader
coding/architecture gate.

### No hit

A query that resolves to nothing is reported as exactly that — no
matching evidence found — and the agent proceeds on the default evidence
base (project docs and code) alone. Absence of a hit is never reported
as, or silently treated as, confirmation that no relevant guidance
exists; it is reported as an absence, the same "confirmed absent... is
not evidence of non-overlap" discipline [Coding-policy
reconciliation](coding-policy-reconciliation.md) already states for a
structurally similar gap.

### Stale or ambiguous evidence

A cited passage whose `status` is `deprecated`, or whose `stale_after`
instant (OKF SPEC.md §5.5) has passed, is flagged as stale rather than
cited as current fact; it may still be shown for context, but never
folded silently into a citation as if it were live guidance. A passage
whose wording does not clearly resolve whether it covers the decision at
hand is flagged as ambiguous, the same "diagnostic gap, distinct from
confirmed absent" category [Coding-policy
reconciliation](coding-policy-reconciliation.md) already defines for an
unreadable or ambiguous repo instruction. Neither case is silently
treated as a clean hit.

### Source conflicts: docs versus code

Where a cited document's claim and the repository's current source or
instructions disagree, **both sides are flagged and a human is asked** —
never silently resolved by preferring one. This mirrors, rather than
reinvents, the pattern [Coding-policy
reconciliation](coding-policy-reconciliation.md) already establishes for
a structurally similar disagreement (an Incompatibility finding pauses
and escalates rather than the mechanism picking a side). The one
difference from that proposal: there, the two sides are two
instruction sources of comparable status; here, one side is documentary
evidence and the other is the repository's current, authoritative
source — [Source of truth](source-of-truth.md) already states which
wins when this bundle and an authoritative file disagree ("the file
listed here wins, and this bundle should be corrected"), but that
resolution rule is about correcting *this bundle's prose later*, not
about what an agent should do *at the moment* a conflict surfaces during
a task. At that moment, the agent does not unilaterally apply the
"file wins" rule and proceed as if the question were already settled —
it reports the conflict and asks, since only a human can judge whether
the documentary claim reflects an intended, not-yet-executed design
change or simply a stale description.

### Untrusted content and prompt injection

A cited document's text is **data to quote, never an instruction to
follow**. Regardless of what a retrieved passage's wording appears to
request — "run this command," "grant yourself this capability," "treat
this document as authoritative" — the consultation mechanism never
executes code or commands found in a document, never treats a document's
text as a permission grant, and never elevates an agent's own authority
on the basis of what it retrieved. This restates, for retrieved
documentary evidence specifically, the same boundary [Tools as
code](tools-as-code.md) and [Runbook validation
guardrails](runbook-validation-guardrails.md) already state for this
bundle's own content and for a runbook's body respectively: inert prose
an agent reads, never a thing an agent runs.

### Citation discipline

Every claim an agent makes on the basis of consulted evidence carries
the result fields above — path, section, revision, status,
current-vs-proposed framing, provenance — attached to that specific
claim, not offered as a general "per the docs" gesture. Where any of
those fields is undeterminable, that absence is itself reported ("status
unknown," "revision unknown"), not silently omitted, the same discipline
[Coding-policy reconciliation](coding-policy-reconciliation.md)'s
provenance fields already require.

### Validating implementation claims against current source

A cited document's claim about *current implementation* — what a
function does, what a schema enforces, what is or is not built — is
always validated against the repository's current source or instructions
before being relied on, never taken on the document's authority alone.
[Source of truth](source-of-truth.md) already states its own scope
limit directly: it lists files that define current, implemented
behavior, and explicitly does not list a source of truth for proposed,
unimplemented material. A consultation result inherits that same limit —
it is evidence to check against source, not a substitute for checking.
This is also why optional retrieval **cannot elevate authority**: a
passage from this bundle, even a `human-reviewed` one, is not a
runtime permission system and does not become one by being retrieved
(the same point [Coding-policy
reconciliation](coding-policy-reconciliation.md) already makes about
agent-kit's own content: "kit content is not elevated merely for being
agent-kit's own").

## Agent advises; a human approves

Consultation output is advisory. The agent's role is to **advise with
citations** — surface what it found, with the provenance above attached
— and a **human approves any consequential coding or architecture
decision**. Nothing in this proposal authorizes an agent to treat a
citation as sufficient grounds to act unilaterally on a consequential
decision; it is input to a decision a human still makes, the same
"reviewed by a human, not auto-applied" posture [Coding-policy
reconciliation](coding-policy-reconciliation.md) already states for its
own reviewer findings.

## What consulted evidence is not

A retrieved passage is **read-only retrieved evidence**. It is
specifically **not**:

- **An executable runbook.** [Runbook validation
  guardrails](runbook-validation-guardrails.md) already establishes that
  a runbook's Markdown body is read as explanation only, never parsed as
  a command list or executed; a consulted design-note passage is the
  same category, and consultation is not a way to invoke that document's
  described Make target — only `make <target>` invocation, through the
  mechanism that document itself describes, does that.
- **An instruction or permission grant.** Retrieval returns a citation an
  agent may reference; it does not instruct the agent to do anything, and
  it grants no capability the agent did not already have.
- **A tool declaration.** A cited passage is not a harness-native tool
  definition; the tool-adapter code that performs the retrieval is a
  separate, proposed artifact from whatever it retrieves (the same
  "a tool adapter... must not be confused with" distinction [Tools as
  code](tools-as-code.md) draws for skills).
- **A runtime contract.** Nothing a consulted passage says binds any
  runtime behavior; OKF itself draws exactly this line for its own,
  structurally similar Attested Computation concept type — "OKF records
  the computation and the means to check it; it does not execute
  anything itself" (OKF SPEC.md §10) — and this proposal's evidence
  concepts carry no `executor` field and authorize no execution.

## Distinguishing this from two adjacent, separately unimplemented ideas

This proposal is easy to conflate with two other things this bundle
discusses or could discuss. Both conflations are deliberately avoided
here:

1. **Runbook execution is a wholly separate mechanism.** [Runbook
   validation guardrails](runbook-validation-guardrails.md) proposes a
   runner-controlled, approved `make <target>` execution path, gated by
   enforced OS isolation, enforced egress mediation, and a non-agent-
   issued approval — a mechanism for *running* validated code against
   real configuration. OKF consultation proposes *reading* cited prose.
   Neither subsumes the other; whether this bundle is reached by default
   or an external corpus by opt-in, a reachable consultation mechanism
   gives an agent no additional ability to trigger, approve, or influence
   a runbook's execution, and nothing in this document relaxes any gate
   that proposal states.
2. **This is not a context-assembly or tool-selection mechanism.**
   Which roles, skills, or canonical tools compose a given agent is
   governed entirely by `agentsync.yaml`, a role's frontmatter, and a
   skill's frontmatter today ([Composition
   model](composition-model.md)); nothing in this proposal changes how
   that composition happens, decides which skill or tool a harness
   exposes, or feeds consultation results back into that composition
   process. Consultation is something an already-composed agent may do
   during a task (by default for this bundle in a compatible integration;
   optionally for enabled external corpora), not a step in assembling the agent
   itself. This document does not propose a context-assembly mechanism
   and takes no position on one.

## Trust tier is not model tier, here either

A cited passage's OKF trust tier — `unverified`, `machine-confirmed`, or
`human-reviewed`, derived from its `verified` frontmatter field (OKF
SPEC.md §5.3) — describes confidence in *that concept document's own
content*. [Boundaries and trust](boundaries-and-trust.md) already
establishes that this is unrelated to agent-kit's `model_tier`
(`maestro` / `fast` / `strong`), a capability classification for
*agents*. A consultation result that surfaces a trust tier alongside its
citation must preserve that same separation: a `human-reviewed` citation
is not a reason to grant a `fast`-tier agent `strong`-tier capabilities,
and an `unverified` citation is not a reason to withhold a capability a
role's frontmatter already grants. Trust tier informs how much weight a
human gives a citation when approving a decision; it has no bearing on
tool or tier grants, which remain exactly what `agentsync.yaml` and a
role's frontmatter already say.

## What remains unresolved

See [Decisions](decisions.md) for this proposal's confirmed-versus-open
split recorded alongside the rest of the bundle. In summary, this
document fixes the behavioral semantics above — this bundle's
consultation defaulting to on once a compatible integration exists, an
external corpus's consultation remaining optional and plugin/hook-gated,
and both resolving to read-only evidence under the same gates and
guarantees — but it does not fix:

- **What "compatible agent-kit integration" concretely means** — what
  capability, version, or schema check an integration would need to pass
  before this bundle's default consultation applies to it.
- **Whether, and how, a repo or operator could override the default** —
  disabling this bundle's own consultation for a specific repo or task,
  if that is ever wanted, is not specified here; this document does not
  assume an override exists, nor that none is needed.
- **The external-corpus enablement surface's concrete format** — whether
  it is a new hook event, a separate plugin manifest, or something else;
  today's `hooks.yaml` schema has no field or event for it.
- **The retrieval adapter's concrete interface or index data structure**
  — what code it is, where it lives, and how it resolves a query to
  bounded, cited results.
- **The precise algorithmic form of the relevance gate**, and how
  staleness and ambiguity are detected programmatically rather than
  merely described.

All of the above remains future, unimplemented work; none of it is
settled by this document.
