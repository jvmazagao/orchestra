---
type: Architecture Note
title: Composition model - role, skill, tool adapter, generated output
description: >-
  How a role's frontmatter, its skills, the implemented OpenCode V2
  installer, and a still-proposed general tool-adapter layer relate.
tags: [agent-kit, composition, roles, skills, tool-adapters]
---

# Composition model

agent-kit composes an agent out of four distinct kinds of material. Two of
them — roles and skills — are implemented and validated today. A third —
generated, harness-native output — is now also implemented, but only for
one harness (OpenCode V2) and through a narrower path than originally
proposed: `internal/opencodeinstall` composes a role plus its granted
skills directly into an OpenCode agent file, using a fixed permissions
table keyed on the role's identity (see §4), not a general tool-adapter
abstraction. The fourth layer — a general, cross-harness **tool adapter**
that would take any canonical tool name plus tier from `agentsync.yaml`
and produce a harness-native declaration for any harness — remains
proposed and does not exist in the current module; the OpenCode installer
bypasses it entirely rather than implementing it. Keeping the four layers
conceptually separate is itself a design decision: each has a different
author and a different trust boundary, and the still-proposed tool-adapter
layer in particular has a different lifecycle than the other three.

## 1. Role — neutral intent

A role (`roles/<name>.md`) is the implemented, validated unit of agent
identity. Its frontmatter is a closed schema (`internal/kit/kit.go`,
`RoleFrontmatter`): `name` (kebab-case, matching the file), `description`,
`model_tier` (one of `maestro` / `fast` / `strong`), `capabilities`
(a subset of the five canonical tools: `read`, `search`, `shell`, `edit`,
`web`), and `skills` (kebab-case references that must resolve to an
existing `skills/<name>/SKILL.md`).

A role's body is free-form instructions. This kit ships five concrete
examples, together encoding an authored (not runtime-enforced) task flow:
brief → discovery → plan (if UI/UX) → optional research → reconcile →
implement → review.

- **`roles/maestro.md`**: tier `maestro`, capabilities `read, search, shell,
  web` (deliberately excluding `edit`). Assembles the single initial
  navigational brief (via the `context-task` skill), delegates read-only
  discovery to ranger and — for UI/UX work — planning to designer, then
  **reconciles** the result into a task spec: exact file ownership, a
  per-task **stack profile** — React/frontend, Python/backend, mixed (two
  or more identified stacks, never a catch-all for an unrecognized single
  stack), or unknown (including any identified but unnamed single stack) —
  and skills **actually granted to the run** — never a skill
  that is merely discoverable or that a host confirms as "available";
  availability is not a grant and implies no automatic injection.
  Delegates implementation to builder against that spec, then owns
  the integration review and — running no checks itself — delegates
  the post-implementation validation assessment once to the
  validator.
- **`roles/ranger.md`**: tier `fast`, capabilities `read, search` only (no
  `edit`, no `shell`). Consumes maestro's brief and performs bounded,
  read-only discovery, returning a task-bounded **impact tree** with three
  categories — candidate-to-edit, consult, hypothesis. Entries cite
  file:line where a source exists; not every category is guaranteed one —
  an unlocatable hypothesis lead (a suspected caller, a runtime-only
  behavior) is recorded explicitly as **"not located,"** with the search
  scope/query and the reason no citation is possible, never an invented
  path — plus an explicit coverage and gaps statement. Discovery grants
  no file ownership; that remains maestro's reconciliation.
- **`roles/designer.md`**: tier `fast`, capabilities `read, search` only (no
  `edit`) — narrowed from an earlier, implementation-capable version to
  **planning and review only**. Consumes the brief plus ranger's impact
  tree and returns a UI/UX plan prioritizing a design-system skill actually
  loaded/granted for this run (merely discoverable or "available" does not
  count, and even a granted skill is not automatically injected into
  context — designer reads it itself), then project design docs/tokens/
  components, then verified source patterns. Does not implement; flags
  visual-verification needs and user-facing copy changes to maestro.
- **`roles/builder.md`**: tier `fast`, capabilities `read, search, edit,
  shell`.
  Implements only within the exact file ownership, stack profile, and
  skills **actually granted to the run** that maestro's reconciled task
  spec fixes. Stops and reports to maestro if ownership is unclear, the
  source contradicts the assigned profile, a granted skill's preconditions
  are unmet, or the spec combines an unknown profile with a granted stack
  skill (an unknown profile means role-only with zero definitive stack
  skills even when a stack skill has been granted to the run — builder does
  not use it). Its `shell` is approval-gated and filesystem-only —
  never verification: post-implementation validation assessment is
  delegated by maestro to the validator, and where the operator's
  effective rules reserve execution, the validator hands the user
  the exact commands and interprets user-provided results only.
- **`roles/researcher.md`**: tier `strong`, capabilities `read, search,
  shell, web`. Optional: maestro triggers it, before or after ranger and
  before or after designer when a plan exists, on a specific, identified
  uncertainty project source alone cannot resolve — never mandatory, never
  a replacement for ranger's discovery. Reads and searches project source
  internally, fetches external sources (upstream docs, standards,
  repositories) for the named uncertainty, and — only with explicit
  per-call user approval, with no carry-over between approvals — runs
  read-only shell inspection (never a build, test, script, or anything
  that executes project code). Returns cited findings (file:line
  internally, URI/page externally), explicit "not located" records where
  no citation is possible, and the uncertainty that remains; findings are
  evidence for maestro's reconciliation, never authority, and grant no
  ownership, profile, or skill. It is the only role whose `agentsync.yaml`
  tool grants include `web` alongside `maestro`.

This workflow is **authored role instruction, not a runtime orchestration
mechanism**: `agentsync validate` checks each role's frontmatter (kebab-case
name, `model_tier`, `capabilities`, `skills` references) and nothing else.
No code in `internal/kit` or `cmd/agentsync` sequences these five roles,
hands a task between them, or confirms a stack profile — that sequencing is
prose in each role's body that a composed agent is expected to follow.
`roles/maestro.md`'s own introduction (preceding its "Task flow" section)
states this limit directly: "the routing below is behavioral guidance for
an agent composed from this kit; `agentsync validate` checks frontmatter
only — nothing in the kit executes, enforces, or verifies this workflow."

Roles say *what* an agent is allowed to do and *how* it should behave.
They say nothing about *how* a specific harness exposes a `shell` or
`edit` tool. That gap is intentional — see §3.

## 2. Skill — reusable capability description

A skill (`skills/<name>/SKILL.md`) follows the Agent Skills standard
fields, validated by `internal/kit/validate.go` `validateSkill`: `name`
(kebab-case, matching the directory), `description` (required), and
optional `license`, `compatibility`, and `metadata`. This kit ships four
starter skills. **context-task** produces bounded navigational briefs
(~2000 tokens, file:line/URI evidence): prioritizes ai-memory/external corpus
when enabled (one query, verifies against current project source); discovers
applicable design-system skill (may be host-installed outside repo), consulting
it only if the host confirms it is actually loaded/granted for this run (a
host confirming the skill merely exists or is "available" is not a load and
implies no automatic injection); records project instructions as evidence
(outrank external memory if confirmed loaded; noted if found but not loaded);
kit role references (`skills: [name]`) indicate intent; only an actual
load/grant for this run is usable; states ownership as either named-by-request
file paths or, when the request does not name exact files, explicitly
open — to be resolved by ranger's read-only impact tree and maestro's
reconciliation, never an invented path; states explicit stop conditions
and a query budget (one scan per area, not exhaustive). **react**,
**python**, and **go** each provide source-grounded implementation
guidance scoped to one stack: each applies only when maestro's reconciled
task spec assigns that profile (or a mixed profile including it) and the
skill is actually granted/loaded for the run — never under an unknown
profile, and never merely because the skill is present, referenced, or
confirmed "available."
The schema is fully enforced so that any additional skills added later are
checked the same way.

**Stack-profile-gated skill routing (authored role instruction, not a
runtime mechanism):** `roles/maestro.md` and `roles/builder.md` already
state this policy in prose. Once maestro reconciles a task's stack profile
— React/frontend, Python/backend, Go/backend, mixed (two or more
identified stacks, never a catch-all for an unrecognized single stack), or
unknown (including any identified but unnamed single stack) — from the
brief,
ranger's impact tree, and any designer plan, routing to a stack-specific
skill applies only when (a) project evidence actually supports that profile
and (b) the skill is **actually accessible/granted to the run** — a host
merely confirming the skill exists or is "available" does not satisfy (b);
availability is not a grant and implies no automatic injection. This is the
same rule that governs every `skills:` reference in this kit: kit-declared
intent, not a runtime grant. `roles/builder.md` states the unknown-profile
rule directly (paraphrased, not a literal quotation): **under an
unknown profile, builder works role-only with zero definitive stack
skills even if a stack skill has been granted to the run** — it does not
read, follow, or cite that skill's conventions, relying exclusively on
conventions verified in the files it owns, never inventing
framework-specific conventions the source does not show. If a task spec
ever combines an unknown profile with a granted stack skill, builder stops
and reports to maestro rather than resolving the contradiction itself. This
is an instruction each role's body follows, not an automatic injection
mechanism: no code in `agentsync validate` or `internal/kit` selects,
attaches, or grants a skill to a running agent — a role's `skills:`
frontmatter field is validated only for reference existence, exactly as
before these five roles existed. (`internal/opencodeinstall` is the one
exception, and only for OpenCode: it fixes, per role, exactly which
granted skills' IDs appear in the generated agent's `skill` permission
allowlist — see §4. `agentsync validate` itself still only checks
reference existence.) See [Decisions](decisions.md) for how this sits
relative to the confirmed/unresolved split.

A role references skills by name (`skills: [my-skill]`); `agentsync
validate` confirms the reference resolves to a real file, **nothing more**.
Kit frontmatter validation does not confirm host runtime grant; that is
determined by host configuration. A skill's own content (the body of
`SKILL.md`) is Agent Skills content: it is not reinterpreted, transformed,
or wrapped by agent-kit. **Skill files remain the Agent Skills standard
as-is** — agent-kit's role here is reference validation, not skill authoring
or an alternate skill format.

## 3. Tool adapter — proposed, not implemented

Neither `agentsync.yaml` nor any code in `internal/kit` or `cmd/agentsync`
defines a notion of "tool adapter" today. `agentsync.yaml` maps *tiers* to
the five canonical, abstract tool names (`read`, `search`, `shell`,
`edit`, `web`); it says which tiers may use a capability class, not how
that capability is implemented in any given harness.

The design gap this leaves — and that a future Phase 2 generator would
need to close — is: a canonical tool name like `shell` has to become a
concrete, harness-native tool declaration (a specific command, a specific
permission scope, a specific invocation contract) before any real agent
can run. The proposed answer is a **tool adapter**: code, not
documentation, with a documented interface, that takes a canonical tool
name plus a tier and produces (or validates against) a harness-native tool
declaration. See [Tools as code](tools-as-code.md) for why this has to be
code rather than a markdown description, and why none of it belongs in
this OKF bundle.

This document deliberately does not assert the shape of that interface
(file layout, function signatures, config format) because no such code
exists yet and asserting a shape here would misrepresent a proposal as an
implemented contract. What is fixed, independent of implementation
details, is the *boundary*: a tool adapter's input is a canonical tool
name from the closed set agent-kit already validates
(`internal/kit.CanonicalTools`), and its output is harness-specific and
therefore out of agent-kit's schema entirely.

## 4. Generated output — implemented for OpenCode V2, proposed for any other harness

The root README roadmap originally named "generation/sync of harness-native
configs" as a single, general Phase 2 generator, gated on agent-kit first
checking "docs/version" compatibility before emitting anything
tool-specific. That general, cross-harness generator still does not exist.
What exists instead, narrower and already implemented, is
`internal/opencodeinstall`: an OpenCode-V2-specific installer invoked by
`agentsync install opencode --global` (and, for model changes only,
`agentsync models opencode --global`). It is not the proposed Phase 2
generator — it targets exactly one harness, has no tool-adapter
abstraction in front of it (see §3), and does not perform any
docs/version compatibility check of the kind Phase 2 was originally
gated on. See [docs/opencode-global-install.md](../opencode-global-install.md)
for the full behavior.

This installer still honors the design intent this section originally
stated as proposed: generated output is the *only* artifact that ever
touches a harness's native configuration surface — it never writes the
kit's own `roles/`, `skills/`, `agentsync.yaml`, or this documentation
bundle. It is produced *directly* from a role plus its fixed set of
granted skill IDs (`internal/opencodeinstall/rolespec.go`'s closed
role → agent, role → granted-skills mapping) and a fixed, hand-written
permission **policy** keyed on role identity
(`internal/opencodeinstall/permissions.go`) — not a general tool-adapter
mapping from canonical tool names, because no such adapter exists (§3).

The generated `permissions` value is an ordered list of `{action,
resource, effect}` objects, matching OpenCode V2's documented schema
(`opencode.ai/docs/agents`, `opencode.ai/docs/permissions`):
`permissions.go`'s `permissionsListNode` emits a broad base rule
first — `ask` for maestro, scout, and researcher, `deny` for every
other role — followed by each role's carve-outs in order, since
OpenCode matches the list in order and the last matching entry
wins. This replaced an
earlier nested-mapping shape that OpenCode's own migration
documentation (`opencode.ai/docs/migrate-v1`) identifies as the
legacy, pre-V2 format. The installer's tests (`permissions_test.go`)
check that the generated file decodes to the intended ordered entries;
they do not run OpenCode itself, so this is verified as correct output
shape and content, not as observed runtime enforcement by OpenCode.

Output is global-only (`~/.config/opencode/agents/<id>.md` and
`~/.config/opencode/skills/<id>/`) and never blindly overwrites
anything — every ambiguous or unsafe conflict with existing global
state (a legacy V1 `agent/<id>.md`, a same-ID agent defined inline in
the global config, the ambiguous dual-config case, or a symlinked or
non-directory path in the write chain) refuses the whole run before
anything is written, which is the OpenCode-specific instance of the
"existing configs elsewhere are untouched" limit the root README
states generally. Existing assets instead follow fixed,
user-confirmed rules: each of the five existing global
`agents/<id>.md` files whose content differs from what the installer
generates is replaced after a unique timestamped backup of its
original bytes and mode (a byte-identical file is a true no-op), an
existing starter skill directory is preserved untouched (only a
missing skill is created), and an existing global config's
`default_agent` value is replaced with `"maestro"` (after a unique
backup) rather than left untouched, per explicit user choices — see
[docs/opencode-global-install.md](../opencode-global-install.md) for the
exact behavior and OpenCode V2's own scoping of what `default_agent`
does and does not affect.

A general, cross-harness generator — one that would read a tool-adapter
mapping (§3) and target harnesses other than OpenCode — remains proposed
and unimplemented, consistent with §3.

## How the four layers compose

```
role (validated)        skill (validated, Agent Skills standard)
   \                        /
    \  skills: [name] ref  /
     \                    /
      resolved role+skills bundle
                 |
                 |-- (OpenCode V2 only) fixed role->agent mapping +
                 |    fixed permissions table, bypassing a tool adapter --> generated OpenCode agent file
                 |    (IMPLEMENTED: internal/opencodeinstall)
                 |
                 |  canonical tool names (read/search/shell/edit/web)
                 v
     tool adapter (PROPOSED — general, cross-harness,
                   code + documented interface; not implemented)
                 |
                 |  harness-native tool declarations
                 v
     generated output for other harnesses (PROPOSED — harness-native
                        config, never overwriting pre-existing configuration)
```

Role and skill (top) are implemented today and fully covered by `agentsync
validate`. The direct OpenCode V2 path is also implemented, but bypasses
the tool-adapter layer entirely rather than depending on it. The general
tool-adapter layer and generation for any harness other than OpenCode
remain proposed design intent recorded here so that a future
implementation has an agreed shape to build against, not a description of
code that exists. See [Decisions](decisions.md) for the explicit
confirmed/unresolved split underlying this split.
