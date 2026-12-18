---
type: Reference
title: Decisions - confirmed versus unresolved
description: >-
  A single list separating what is confirmed about agent-kit's design
  from what remains an open, unresolved question, cross-referenced to the
  rest of this bundle.
tags: [agent-kit, decisions, confirmed, unresolved]
---

# Decisions - confirmed versus unresolved

This document exists so a reader does not have to infer, document by
document, which statement in this bundle describes something implemented
and confirmed versus something proposed and open. It is the single place
that distinction is made explicit and kept current.

## Confirmed (implemented and/or explicitly stated in agent-kit)

- **The kit schema and validator (`internal/kit`, `agentsync validate`)
  remain validate-only.** No generation, sync, or hook execution happens
  in that package. Source: root `README.md`, package comment in
  `internal/kit/kit.go`. A separate, narrower package —
  `internal/opencodeinstall` — now does generate and write harness-native
  configuration, but only for OpenCode V2 and only global-only, opt-in,
  invoked explicitly via `agentsync install opencode --global` / `agentsync
  models opencode --global`; see the dedicated entry below. `internal/kit`
  itself is unaffected by this: it still never generates or executes
  anything.
- **The five canonical tools and three canonical tiers are closed sets.**
  `read`, `search`, `shell`, `edit`, `web`; `maestro`, `fast`,
  `strong`. Source: `internal/kit/kit.go`.
- **The top tier is named `maestro`, renamed from `orchestrator`.** The
  rename is a breaking schema-vocabulary change: `orchestrator` is no
  longer a valid value for a role's `model_tier`, a tool's granted
  `tiers`, or a target's tier keys, and the shipped role file is
  `roles/maestro.md`. Source: `internal/kit/kit.go` (`Tiers`),
  `schemas/README.md`, root `README.md` validation semantics.
- **Roles and skills are validated against closed schemas**, with
  `agentsync validate` cross-checking that a role's `skills` references
  resolve to real files, but *not* cross-checking a role's `model_tier`
  against `agentsync.yaml`'s tool-tier grants (that consistency is left to
  the role author). Source: `schemas/README.md`, `internal/kit/validate.go`.
- **Hooks are schema-validated but never executed.** `run` values are
  restricted to a fixed set of Make target strings or an in-kit script
  path; arbitrary shell strings are rejected. Source: `hooks.yaml`,
  `internal/kit/validate.go` `validateHooks`.
- **Path traversal protection is lexical, not symlink-aware.** Source:
  `schemas/README.md` "Shared conventions"; `internal/kit/kit.go`
  `safeJoin`.
- **Model values in `agentsync.yaml` are opaque strings**, checked only
  for non-emptiness and non-placeholder status, never against any real
  harness's model catalog. Source: `internal/kit/validate.go`
  `isPlaceholderModel`.
- **The maestro tier's capabilities exclude `edit`** in the shipped
  example, and the shipped maestro role states this as a behavioral
  rule, not just a schema fact. Source: `roles/maestro.md`,
  `agentsync.yaml`.
- **This kit ships four starter skills (`context-task`, `react`, `python`,
  `go`) and five roles — `maestro`, `ranger`, `designer`, `builder`,
  `researcher` — while `internal/kit` remains validate-only.** All five
  role files and all four skill files are authored, validated content that
  exists in the repository today; none of it is generated. `roles/maestro.md`'s
  body states, in its own words, an authored task flow (brief → discovery
  → plan if UI/UX → optional research → reconcile → implement → review)
  spanning all five roles: maestro assembles the single initial brief and
  reconciles exact file ownership, a per-task stack profile —
  React/frontend, Python/backend, Go/backend, mixed (two or more
  identified stacks, never a catch-all for an unrecognized single stack),
  or unknown (including any identified but unnamed single stack) — and
  skills **actually granted to the run** (never a skill that is merely
  discoverable or that a host confirms as "available" — availability is
  not a grant and implies no automatic injection); ranger (`read`,
  `search` only) performs read-only discovery and returns an evidenced
  impact tree (candidate-to-edit / consult / hypothesis), with unlocatable
  hypothesis leads recorded explicitly as "not located" rather than given
  an invented citation — not every category carries file:line evidence;
  designer (`read`, `search` only, narrowed from an earlier
  implementation-capable version) plans and reviews UI/UX work without
  editing; researcher (`read`, `search`, `shell`, `web`, tier `strong`)
  optionally performs read-only internal/external research, before or
  after ranger or designer, on a specific, identified uncertainty maestro
  names — never mandatory, never a replacement for ranger's discovery —
  and returns cited findings (file:line internally, URI/page externally)
  plus the remaining uncertainty, deciding nothing and granting nothing;
  every shell call it makes requires explicit, per-call user approval with
  no carry-over between approvals; builder (`read`, `search`, `edit`)
  implements only within maestro's reconciled ownership, stack profile,
  and granted skills — and under an unknown profile, works role-only with
  zero definitive stack skills even if a stack skill has been granted to
  the run. This is **authored role instruction, not a runtime
  orchestration mechanism**: `agentsync validate` checks only each role's
  frontmatter (name, `model_tier`, `capabilities`, `skills` references);
  no code in `internal/kit` or `cmd/agentsync` sequences these roles, hands
  a task between them, confirms a stack profile, or selects/attaches a
  skill — `roles/maestro.md` states this limit directly in its own text.
  A general cross-harness generation mechanism and any general runtime
  consultation mechanism for the skills' described behavior remain
  unimplemented; the skill and each role body are Markdown instruction
  sets an agent follows, not code `internal/kit` executes. (For OpenCode
  V2 specifically, `internal/opencodeinstall` does compose these five
  roles and four skills into harness-native agent files — see the
  dedicated entry below; that composition is a fixed, hand-written
  mapping, not the roles' or skills' own content being reinterpreted.)
  Source: `skills/README.md`, `skills/context-task/SKILL.md`,
  `skills/react/SKILL.md`, `skills/python/SKILL.md`, `skills/go/SKILL.md`,
  `roles/maestro.md`, `roles/ranger.md`, `roles/designer.md`,
  `roles/builder.md`, `roles/researcher.md`, root `README.md` Limits
  section.
- **An OpenCode-V2-specific installer is implemented, opt-in, and
  global-only.** `agentsync install opencode --global` (and, for model
  changes only, `agentsync models opencode --global`) is implemented in
  `internal/opencodeinstall` and wired into `cmd/agentsync/main.go`.
  Confirmed, implemented behavior: the kit is re-validated before
  anything else; a fixed mapping composes the five roles into OpenCode
  agents (`maestro` primary, `ranger`/`designer`/`builder`/`researcher`
  subagent) and copies the four starter skills verbatim as global skill
  assets, with maestro granted `context-task` and builder granted
  `react`/`python`/`go` (no other role is granted a skill); generated
  agent frontmatter has exactly `description`, `mode`, `model`,
  `permissions`, in that order, excluding the neutral kit fields `name`,
  `model_tier`, `capabilities`, `skills`; `permissions` is emitted as an
  **ordered list** of `{action, resource, effect}` entries, matching
  OpenCode V2's documented schema (`opencode.ai/docs/agents`,
  `opencode.ai/docs/permissions`) — the list starts with a broad base
  deny and every carve-out follows it, since the last matching entry
  wins (`internal/opencodeinstall/permissions.go`,
  `permissionsListNode`; round-trip and entry-ordering covered by
  `permissions_test.go`). A fixed, per-role permission policy is
  generated this way (base deny-all; read/glob/grep allow with `.env`
  ask/`.env.example` allow for every role; maestro alone gets `shell`
  ask, `question` allow, and a subagent allowlist of the other four;
  builder alone gets `edit` ask and its three skills; researcher alone
  gets `webfetch`/`websearch` allow and `shell` ask; every role denies
  `external_directory`). This replaces an earlier nested-mapping shape
  that did not conform to the documented V2 schema. **Limit:** the
  installer's tests check that the generated file is well-formed and
  decodes to the intended ordered entries; they do not run OpenCode
  itself, so no claim is made here about having observed real OpenCode
  V2 enforcing these permissions at runtime, and the per-role policy
  choices themselves remain this kit's own design, not something
  OpenCode validates independently. Both commands prompt interactively
  for an explicit `provider/model[#variant]`
  model choice for every one of the five agents, listed from the
  installed harness's own `opencode models` command — there is no
  default or inherited model, a non-interactive terminal fails closed
  before any write, and a missing, empty, placeholder, or malformed
  choice is rejected; every conflict with existing global state (a
  legacy V1 `agent/<id>.md`, both `opencode.json` and `opencode.jsonc`
  present, a conflicting ID already defined in the config's `agents`
  object or legacy `agent` object, or a symlinked/non-directory global
  path) refuses the whole run before anything is written; **every
  existing global V2 `agents/<id>.md` follows the fixed, user-confirmed
  replacement rule, per the user's explicit request ("when an agent
  file already exists, replace it"): planning composes the generated
  content first and compares raw bytes per agent — a byte-identical
  file is a true no-op (no write, no backup, existing mode untouched),
  and a different regular file is replaced after a unique timestamped
  backup of its original bytes and mode, atomically with the original
  mode preserved, behind a fail-closed drift recheck (type, mode,
  bytes) before the backup and rename; each replaced agent gets its
  own backup kept on success, all replaced agents are restored (most
  recent first) with their backups removed on any later failure, and a
  backup whose individual restore fails is kept and named in the
  error; a symlink, non-regular, or unreadable agent file still
  refuses the whole run, the assessment is skipped entirely through a
  symlinked or non-directory root or `agents` directory, and the
  legacy V1 `agent/<id>.md` remains a refusal — no extra prompt is
  added beyond the five model choices; an existing starter skill
  directory is preserved untouched (its contents are never read,
  compared, or overwritten — only a missing starter skill is created),
  and a symlink or non-directory entry at a starter skill path refuses
  the run**; `default_agent`
  is set to `"maestro"` when no default already exists, **and an existing
  different or non-string `default_agent` is replaced with `"maestro"`
  after a unique timestamped backup of the whole config is taken first**
  — a deliberate, user-confirmed choice ("replace with backup"), not a
  silently-kept value and not a conflict; a `default_agent` already equal
  to `"maestro"` is a true no-op (no rewrite, no backup). Per OpenCode
  V2's own documented semantics, `default_agent` only selects the primary
  agent for a session that has not already selected one — it never
  changes the agent or model already stored on an existing session, and
  selecting a primary agent by ID does not by itself change a session's
  selected model; this installer's `default_agent` write is scoped
  accordingly and makes no claim about already-running sessions. A JSONC
  config is rewritten as strict JSON but keeps its `.jsonc` file name,
  with a unique timestamped backup taken first; all fresh writes are `O_EXCL`
  and the agent and config replaces are atomic (temp file + rename, original mode
  preserved); any failure triggers rollback that removes only the paths
  the run itself created and restores every replaced agent file (most
  recent first) and a replaced config from their in-memory originals,
  deleting each backup only after its own restore
  succeeds — if a restore itself fails, that backup is kept and both
  paths are named in the error (`install.go` rollback,
  `update.go` `rollbackReplacements`); `OPENCODE_CONFIG` /
  `OPENCODE_CONFIG_CONTENT` being
  set refuses the run; existing `plugins`/`plugin`/`managed`/`permission(s)`
  global config state is reported as a warning and never modified (the
  warning recommends the user review it; it does not prescribe wiping or
  migrating any specific prior setup — any such migration or removal is
  a separate, user-driven decision outside this installer's scope); and a
  project directory's own `.opencode/agents/<id>.md` or `opencode.json(c)`
  `agents` entries are checked read-only and reported as override
  warnings, never written. A second `agentsync models opencode --global`
  command changes only the `model` frontmatter line of already-installed,
  agentsync-managed agents, refusing an agent whose file no longer
  matches what the installer would regenerate (hand edited, or the kit
  changed since install) rather than guessing at a merge, with the same
  backup/atomic-replace/rollback safety model. This installer is narrower
  than the originally proposed, general, cross-harness Phase 2 generator:
  it targets exactly one harness, has no tool-adapter abstraction in
  front of it, and performs no docs/version compatibility check. Source:
  `cmd/agentsync/main.go`, `internal/opencodeinstall/install.go`,
  `rolespec.go`, `permissions.go`, `config.go`, `models.go`, `update.go`,
  [Installing into OpenCode](../opencode-global-install.md),
  [Composition model](composition-model.md) §4; OpenCode V2 schema facts
  from `opencode.ai/docs/agents`, `opencode.ai/docs/permissions`,
  `opencode.ai/docs/migrate-v1` (via Context7).
- **Hook execution is deferred until after the generator lands, and is
  explicitly excluded from Phase 2's own scope.** Source: root
  `README.md` Roadmap section.
- **Existing configuration elsewhere must not be overwritten or synced
  onto.** This is the one integration
  constraint already decided, as opposed to proposed; it forbids only
  overwriting what already exists, not eventual, opt-in integration.
  Source: root `README.md` Limits section.
- **Skills remain the Agent Skills standard**, unmodified and
  unreinterpreted by agent-kit beyond reference validation. Source:
  `skills/README.md`, `internal/kit/kit.go` `SkillFrontmatter`.
- **This documentation bundle is not executable, is not bundled into any
  agent configuration, and is not read by any code path in the current
  module, today.** Source: this task's explicit design-only constraint,
  verified against `internal/kit` and `cmd/agentsync`, which reference no
  path under `docs/`. This is a confirmed statement about the current,
  implemented module, distinct from the proposed, unimplemented
  exception recorded below under "OKF consultation" — where this bundle's
  own consultation is proposed to default to on once a compatible
  integration exists, not a claim about Phase 1 as it stands today — the
  two are not in tension; see [OKF consultation](okf-consultation.md),
  "Today versus proposed: the two claims are not in tension."
- **The coding-policy reconciliation layer is design intent, not an
  implemented or agreed mechanism**, but two specific behaviors within it
  are user-confirmed design decisions (still unimplemented): (1) a repo
  instruction that conflicts with the kit's Make-targets verification
  convention (e.g. a repo instruction naming a non-Make test command)
  must **pause only that task's completion-verification step — in the
  shipped role flow, the post-implementation validation assessment
  maestro delegates once to the validator — and ask a
  human**, offering a Make-wrapper option or an explicit opt-out as
  choices for the human to decide between — never a silent switch to the
  repo's command and never silently declaring the task verified against
  a nonexistent Make target; and (2) `AGENTS.md` and `CLAUDE.md` are
  evaluated as separate, provenance-tagged sources and never merged into
  one blob before comparison. Source: user-confirmed semantics for this
  proposal, recorded in [Coding-policy
  reconciliation](coding-policy-reconciliation.md).
- **The runbook-validation-guardrails proposal's core constraints are
  user-confirmed settled decisions, though the mechanism itself remains
  unimplemented**: a per-user, central, runner-owned registry (agent
  process cannot read it) maps repo/profile to approved `.env` *paths*
  only, never values; a per-run approval must be issued through a channel
  the agent does not control (registration alone never authorizes a run,
  and no agent-settable field substitutes for issuance), binding a
  registry-mapping reference (never a path or value), an immutable repo
  snapshot executed from its own pinned bytes, the target's Make closure,
  a filesystem-write policy, working directory, timeout, and egress
  policy together as one unit; validation is local, read-only, and
  defined as explicit filesystem/network policy; credentials are attested
  by the user as dedicated and read-only, which this design cannot itself
  verify; an agent or hook only ever invokes a Make target directly (never
  a script), extending the kit's existing contract — a target's own Make
  recipe may still call an implementation script, which is ordinary Make
  usage and not itself a further restriction (the current `hooks.yaml`
  still accepts script paths; this is a future runbook execution rule);
  and Markdown runbooks are
  explanatory, never executable. **Following council and security
  review, the user additionally chose enforced OS-level isolation
  (separate identity or equivalent sandbox, plus runtime confinement of
  the agent's own privilege — distinct uid alone is insufficient if the
  agent process retains root or an equivalent privilege-escalation path;
  refuse without both) and enforced network-egress mediation
  (default-deny with allowlisted, externally-enforced destinations;
  refuse without it) as hard, refuse-if-absent prerequisites, superseding
  the prior draft's same-process "protected runner" framing, which all
  three councillors and the paladin reviewer agreed provided no real
  boundary under a shared OS identity. No claim is made that these
  boundaries prevent secret exfiltration by validated code operating
  entirely inside its own granted permissions (an allowed write, allowed
  destination, or the result channel itself) — that residual risk is
  explicitly acknowledged, not resolved.** Source: user-confirmed
  semantics for this proposal and its council/security revision, recorded
  in [Runbook validation guardrails](runbook-validation-guardrails.md).
- **The context-assembly-and-tool-selection proposal's user-confirmed
  behavioral semantics (the mechanism itself remains unimplemented)**: a
  bounded context packet is assembled **once per task, at task start**,
  starting from an initial, least-privilege exploratory read/search
  (assembly cannot begin from zero evidence) and not reassembled before
  every subsequent tool call; bounded, targeted escalation (not a full
  reassembly) applies when a pending decision cannot responsibly be made
  from current evidence, the task's scope changes materially, or a
  contradiction is discovered that the original packet did not account
  for; before a later, nontrivial solution or tool choice made using the
  assembled packet (not every routine read), an agent states a problem
  model, cited evidence, uncertainty, the viable options considered, and
  the selected route with rationale, proportionate to the decision; the
  packet distinguishes information an agent reasons from from authority
  an agent acts on merely because it is present; confirmed-applicable,
  host-loaded instructions (role body, `AGENTS.base.md`, a loaded repo
  `AGENTS.md`/`CLAUDE.md`) remain instructions the agent follows, while
  retrieved citations, search/read results, and quoted text are data an
  agent may cite but never an instruction, permission grant, or command
  to execute, regardless of what that text's own wording requests;
  `status: draft` is flagged as not-current-implementation, distinct
  from `deprecated`/past-`stale_after` content, which is flagged as
  stale, and a snapshot-pinned entry is re-checked once the repository's
  current source has changed; a no-hit or narrow result that is not
  essential to a pending decision is reported honestly and the agent
  proceeds with claims bounded to the remaining evidence, while an
  essential gap triggers a deliberate, visible widened search before any
  pause to ask a human; tool selection follows the task's explicit
  intent and the packet's evidence under a least-privilege default,
  operates strictly inside the capabilities a role's frontmatter and
  `agentsync.yaml`'s tier/tool mapping already grant, never attempts to
  widen a capability grant that does not exist, and never auto-executes
  a command surfaced by assembled evidence — a command still requires
  whatever invocation mechanism its own category demands, including the
  full runbook-validation-guardrails approval chain for a runbook-named
  target, and a repo instruction naming a verification command other
  than the kit's own Make targets is a pause-and-ask-a-human case per
  coding-policy reconciliation — under the shipped role flow, a conflict
  the validator reports in the check list it proposes, for the user's
  decision, never a direct substitute the agent suggests running; by
  default, evidence is drawn from a repository's
  own project documentation and source code unconditionally, with this
  OKF bundle consulted by default once a compatible agent-kit
  integration exists and any "ai-memory" or other external corpus
  consulted only if a repo or installation has explicitly enabled it; a
  decision-relevant, genuinely conflicting docs-versus-code or
  repo-instruction conflict is flagged on both sides and escalated to a
  human, never resolved unilaterally, while a merely descriptive
  difference between sources is not treated as a conflict; and a human
  approves any consequential coding or architecture decision. This
  proposal is explicitly distinguished from the separate, guarded-runner
  runbook-validation design (it never triggers or shortcuts that
  approval chain) and is not itself a runtime format. Source:
  user-confirmed semantics for this proposal, recorded in [Context
  assembly and tool
  selection](context-assembly-and-tool-selection.md).
- **The OKF-consultation proposal's user-confirmed behavioral semantics
  (the mechanism itself remains unimplemented)**: consulting **this OKF
  design bundle** is the **default** behavior for a relevant coding or
  architecture decision once a compatible agent-kit integration supports
  it — not something a repo separately opts into — while an
  "ai-memory"-style store or other external documentation remains
  consulted only as an **optional**, plugin/hook-gated addition, enabled
  explicitly per corpus, never on by default. "Default" describes a
  future, compatible integration's behavior; Phase 1 as it exists today
  has no retrieval adapter of any kind, for this bundle or any external
  corpus, and this decision does not claim otherwise. A repository's own
  project documentation and source code remain the always-on default
  evidence base regardless of whether any consultation is reachable; the
  agent's role is to advise with citations, and a human approves any
  consequential coding or architecture decision; a docs-versus-code
  conflict is always flagged on both sides and escalated to a human,
  never silently resolved by the mechanism itself; once a corpus is
  reachable (this bundle by default, an external corpus by opt-in),
  consultation of that corpus is automatically invoked for a relevant
  coding or architecture decision generally (API/library selection,
  refactors, module-boundary decisions, and the rest of ordinary
  coding/architecture work, not only agent-kit's own narrower
  canonical-tool/tier/verification ground) — not only on an explicit
  request, and not forced when a decision is obviously unrelated to what
  a reachable corpus could speak to; a retrieved passage is read-only
  evidence, never an executable runbook, an instruction, a permission
  grant, a tool declaration, or a runtime contract; no corpus is ever
  loaded wholesale; any claim about current implementation drawn from a
  citation is validated against current source or instructions before
  being relied on; optional retrieval cannot elevate an agent's
  authority or execute code or commands found in a retrieved document;
  and OKF trust tiers carried on a citation are not equated with
  agent-kit's `model_tier` classification. Source: user-confirmed
  semantics for this proposal, recorded in [OKF
  consultation](okf-consultation.md).

- **The reshaped role set — `ranger` and `builder`, a narrowed `designer`,
  and the later-added `researcher` — and a stack-profile-gated
  skill-routing policy are implemented as authored role content; the
  routing policy itself remains an instruction a role body follows, not a
  schema-enforced or runtime-orchestrated mechanism.** `roles/ranger.md`
  (tier `fast`, capabilities `read, search` only) performs read-only
  discovery and returns an evidenced, task-specific impact tree:
  candidate-to-edit, consult, and hypothesis entries. Entries cite
  file:line where a source exists, but not every category is guaranteed
  one — an unlocatable hypothesis lead is recorded explicitly as **"not
  located,"** with the search scope/query and the reason no citation is
  possible, never an invented path — plus a coverage and gaps statement.
  `roles/maestro.md` reviews that tree and confirms, before implementation,
  exact file ownership and the task's stack profile — React/frontend,
  Python/backend, Go/backend, mixed (two or more identified stacks, never
  a catch-all for an unrecognized single stack), or unknown (including any
  identified but unnamed single stack) — this confirmation step is stated
  in maestro's role body; it is not a schema-enforced check, and `agentsync
  validate` does not perform it. `roles/designer.md` is narrowed to UI/UX
  planning and review only (capabilities `read, search`, no `edit`);
  implementation is `roles/builder.md`'s role (capabilities `read, search,
  edit`, same `fast` model tier designer previously used). `roles/researcher.md`
  (tier `strong`, capabilities `read, search, shell, web`) is a later
  addition to this same reshaping: optional, maestro-triggered, read-only
  internal/external research on a named uncertainty, with no ownership,
  profile, or skill-granting authority of its own — see the dedicated
  entry above for its full behavior. Skill routing to a stack-specific
  skill (React, Python, Go, or mixed) applies, per `roles/builder.md`'s own
  stated discipline, only when project evidence supports that profile
  **and** the skill is **actually accessible/granted to the run** — a host
  confirming the skill merely exists or is "available" does not satisfy
  this; availability is not a grant and implies no automatic injection.
  Per `roles/builder.md`'s own stated rule (paraphrased, not a literal
  quotation), an unknown profile means builder works role-only, with zero
  definitive stack skills, **even when a stack skill has been granted to
  the run**: builder does not read, follow, or cite that skill's
  conventions under an unknown profile, and a task spec that combines an
  unknown profile with a granted stack skill is a contradiction builder
  stops and reports to maestro over, rather than resolving itself. All
  five role files (`roles/maestro.md`, `roles/ranger.md`,
  `roles/designer.md`, `roles/builder.md`, `roles/researcher.md`) exist in
  the repository and are subject to the same frontmatter-shape schema
  check `agentsync validate` applies to any role — this describes what the
  schema checks, not a record that the command has been run against these
  specific files. No code in `internal/kit` or `cmd/agentsync` sequences
  these roles, hands a task between them, confirms a stack profile, or
  selects/attaches a skill — that distinction between **authored role
  instruction** (now implemented) and **runtime orchestration or automatic
  skill injection** (still not implemented, and not proposed to be added by
  this entry)
  is the one this decision preserves. Source: `roles/maestro.md`,
  `roles/ranger.md`, `roles/designer.md`, `roles/builder.md`,
  `roles/researcher.md`, `skills/README.md`,
  [Composition model](composition-model.md) §1–§2.

## Unresolved (proposed in this bundle, not implemented or agreed)

- **The tool-adapter layer's concrete interface.** What code it is, where
  it lives, what its function signatures or config shape would be. See
  [Tools as code](tools-as-code.md) and [Composition
  model](composition-model.md), §3. Deliberately left unspecified here
  rather than asserting a future format.
- **The general, cross-harness generator's command surface and output
  location(s), for any harness other than OpenCode.** An OpenCode-V2-
  specific instance of generation is now implemented (`agentsync install
  opencode --global` / `agentsync models opencode --global`, in
  `internal/opencodeinstall`; see the dedicated Confirmed entry above and
  [Composition model](composition-model.md) §4) — this no longer applies
  to OpenCode. What remains unresolved is whether a *general*,
  cross-harness generator is ever built as a new `agentsync` subcommand or
  a separate tool, whether it would sit behind the still-proposed
  tool-adapter layer (§3), and where generated files for a harness other
  than OpenCode would be written. See [Architecture
  overview](architecture-overview.md) and [Rollout and acceptance
  gates](rollout-and-acceptance-gates.md).
- **Phase 3 (hook execution) scope and design.** Named only by its
  position after Phase 2 in the README roadmap; no acceptance criteria,
  interface, or design exists yet, proposed or otherwise. See [Rollout and
  acceptance gates](rollout-and-acceptance-gates.md).
- **Any mapping from agent-kit tiers to specific installed models**,
  beyond the illustrative, disabled `example-target` placeholder already
  in `agentsync.yaml`. See [Model tiers](model-tiers.md).
- **Whether this documentation bundle itself should ever gain OKF trust
  metadata (`generated`, `verified`, `sources`)** for its own concepts.
  None of the documents in this bundle currently carry those fields; per
  OKF's conformance rules this is valid and meaningful (unverified), not a
  defect, but whether to add them is not decided. See [Boundaries and
  trust](boundaries-and-trust.md).
- **What "fundamentals" is.** The reconciliation proposal names
  "fundamentals" as a **separate, not-yet-identified source** — distinct
  from a repo's own `AGENTS.md`/`CLAUDE.md` and from agent-kit's existing
  guidance — that a coding-policy layer would eventually also check
  against or derive from. No candidate document, location, format, or
  owner is proposed or assumed anywhere in this bundle; this is
  user-confirmed as an explicitly open question rather than resolved by
  inventing a canonical source. See [Coding-policy
  reconciliation](coding-policy-reconciliation.md).
- **Any executable mechanism (hook, Make target, or CI step) for the
  coding-policy reconciliation layer.** The proposal records behavioral
  semantics only; whether, how, and when a mechanical check could enforce
  them — and under what name — is unscoped, consistent with hook
  execution being deferred past Phase 2 and no CI configuration existing
  in this kit's own repository today. See [Coding-policy
  reconciliation](coding-policy-reconciliation.md).
- **Whether, or how, repo-internal inconsistencies between a repo's own
  `AGENTS.md` and `CLAUDE.md` (independent of any agent-kit guidance)
  should be surfaced beyond being reported as a finding.** This proposal
  reports such a case rather than resolving it, and does not propose a
  resolution mechanism. See [Coding-policy
  reconciliation](coding-policy-reconciliation.md).
- **Any universal ordering across a host's actual authority layers**
  (system-level, developer-level, user-level instructions, or any other
  distinction a given harness draws) **and any actual runtime permission
  enforcement.** agent-kit has no visibility into either today — the same
  harness opacity [Boundaries and trust](boundaries-and-trust.md)
  documents for model identity. The reconciliation proposal deliberately
  does not assert such an ordering; it addresses only content-level
  preference between instructional text. See [Coding-policy
  reconciliation](coding-policy-reconciliation.md).
- **How nested or global/user-level `AGENTS.md`/`CLAUDE.md` files
  interact with a repo-root file, and which takes precedence when more
  than one is loaded and they disagree.** This depends on a host's own,
  undocumented-to-agent-kit loading and scope rules; no precedence is
  assumed. See [Coding-policy
  reconciliation](coding-policy-reconciliation.md).
- **The runbook-validation registry's and approval's concrete format,
  storage, and issuance/signing mechanism** — including how the
  non-agent-controlled approval channel actually produces and
  authenticates an approval reference. Only the required properties
  (per-user, central, runner-owned, paths-not-values, per-run,
  multi-field-bound, non-agent-issued) are settled; the file format and
  issuance mechanism are not. See [Runbook validation
  guardrails](runbook-validation-guardrails.md).
- **Whether a separate structured executable declaration file is the
  strategy used to express the required runner-authorized mapping from
  (repo, target, profile) to permissions** — proposed as one possible
  strategy, not a user-confirmed requirement; an implementation could
  express the same mapping differently. See [Runbook validation
  guardrails](runbook-validation-guardrails.md).
- **Which specific OS/sandbox primitive satisfies "enforced isolation,"
  and which specific mechanism satisfies "enforced network egress,"** on
  a given host. The requirements themselves (refuse-if-absent) are
  settled; the concrete primitive per host is not. See [Runbook
  validation guardrails](runbook-validation-guardrails.md).
- **Whether, or how, a read-only credential's actual effects could ever
  be verified**, beyond the user's own attestation — this proposal treats
  that attestation as a permanent, unverifiable-by-design limit today, but
  leaves open whether a future check against an issuing service's own
  scope metadata could narrow the gap. See [Runbook validation
  guardrails](runbook-validation-guardrails.md).
- **What counts as a "fully enumerable" Make closure** for a given
  language/ecosystem, and the immutable-image/snapshot format used as a
  fallback when a closure cannot be confidently enumerated. See [Runbook
  validation guardrails](runbook-validation-guardrails.md).
- **The env-key allowlist's default contents (if any), the workspace-write
  allowlist's concrete format, and retention policy** for approvals,
  closure hashes, and diagnostic logs. See [Runbook validation
  guardrails](runbook-validation-guardrails.md).
- **How a runbook-triggered run would relate to `hooks.yaml`'s existing
  event taxonomy**, and any host-native hook schema for triggering it —
  deliberately unspecified by the runbook-validation-guardrails proposal
  itself. See [Runbook validation
  guardrails](runbook-validation-guardrails.md).
- **What "compatible agent-kit integration" concretely means** for the
  purpose of this bundle's default consultation — what capability,
  version, or schema check an integration must pass before this bundle's
  default applies to it. See [OKF consultation](okf-consultation.md).
- **Whether, and how, a repo or operator could override the default**
  consultation of this bundle — disabling it for a specific repo or
  task, if that is ever wanted. Not assumed to exist, and not assumed
  not to exist; left open. See [OKF consultation](okf-consultation.md).
- **The external-corpus consultation enablement surface's concrete
  format** — whether it is a new hook event, a separate plugin manifest,
  or some other mechanism; today's `hooks.yaml` schema (an `on` field
  restricted to the four canonical hook events, and a `run` field
  restricted to one of the four Make-target strings or an existing
  in-kit script path) has no field or event that expresses "enable
  consultation of external corpus X" and cannot carry that meaning
  without a schema change. See [OKF consultation](okf-consultation.md).
- **The consultation tool adapter's concrete interface, index data
  structure, and retrieval algorithm** — what code it is, where it lives,
  and how it resolves a query to bounded, cited results. Deliberately
  left unspecified, consistent with the tool-adapter interface generally
  being open per [Tools as code](tools-as-code.md). See [OKF
  consultation](okf-consultation.md).
- **The precise, programmatic form of the coding/architecture relevance
  gate**, staleness detection, and ambiguity detection for OKF
  consultation — the behavioral criteria are settled; a mechanical
  implementation of them is not. See [OKF
  consultation](okf-consultation.md).
- **Whether, or how, this bundle's own concept documents should gain
  additional OKF provenance fields (`sources`, finer-grained `revision`
  tracking) specifically to support consultation citations**, beyond the
  `status` field some documents already carry. See [OKF
  consultation](okf-consultation.md) and [Boundaries and
  trust](boundaries-and-trust.md).
- **The context packet's concrete data shape, where its state would live
  during a task, the budget's concrete algorithm, and how "task start"
  or "changed task" would be detected operationally** — none of this is
  specified; only the behavioral semantics above are settled. See
  [Context assembly and tool
  selection](context-assembly-and-tool-selection.md).
- **This proposal's relationship to a future tool-adapter interface** —
  whether tool selection would be expressed through that same interface
  once built, or as a separate layer above it. See [Tools as
  code](tools-as-code.md) and [Context assembly and tool
  selection](context-assembly-and-tool-selection.md).
- **Any executable surface for context assembly or tool selection**
  (a hook, a wrapper, or another mechanism) — unscoped, consistent with
  hook execution being deferred past Phase 2 and no CI configuration
  existing in this kit's own repository today. See [Context assembly and
  tool selection](context-assembly-and-tool-selection.md).

## How to keep this list current

When a document elsewhere in this bundle is revised because something
proposed became implemented (or vice versa), this list should move the
corresponding item between the two sections in the same change, so the
confirmed/unresolved split never silently goes stale relative to the rest
of the bundle.
