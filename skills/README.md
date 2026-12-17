# Skills

A skill lives in `skills/<name>/SKILL.md` with YAML frontmatter and a body,
following the Agent Skills standard fields:

```markdown
---
name: my-skill
description: One-line description of what the skill does.
license: MIT
compatibility: requires agents with SKILL.md support
metadata:
  author: someone
---

Skill instructions...
```

Frontmatter fields (strictly validated — unknown fields are rejected):

| Field           | Required | Rules                                                |
| --------------- | -------- | ---------------------------------------------------- |
| `name`          | yes      | kebab-case; must equal the skill's directory name    |
| `description`   | yes      | non-empty                                            |
| `license`       | no       | non-empty string when present (e.g. SPDX identifier) |
| `compatibility` | no       | non-empty string when present                        |
| `metadata`      | no       | non-empty mapping when present                       |

Roles reference skills by name in their frontmatter (`skills: [my-skill]`);
`orchestra validate` (the kit CLI; until you package it locally, its
source form is `go run ./cmd/agentsync validate` from a kit checkout)
checks that every referenced skill exists at `skills/<name>/SKILL.md`.

## Starter skills

**context-task** (`skills/context-task/SKILL.md`): Assembles the single, bounded navigational brief (~2000 tokens, file:line/URI evidence) at task start. Maestro assembles it once; ranger, designer, builder, and scout consume it without rebuilding it. Prioritizes ai-memory/external corpus as navigation base when enabled; queries it once with provenance (URI/page), status, evidence; verifies claims against current project source; explicitly records "not enabled" or "unavailable" status. Discovers applicable design-system skill (may be host-installed outside repo); only host-confirmed load is usable (kit role references indicate intent, not runtime grant). Consults applicable host-loaded design-system skill first, else project design docs/tokens/components by file path, else verified source patterns. Records externally applicable project instructions (AGENTS.md, CLAUDE.md) as evidence (authority when confirmed loaded for the run; noted if found but not loaded). Does **not** pretend exact file ownership before discovery: when the request does not name exact files, the brief records ownership as "open — to be resolved by ranger's read-only impact tree and maestro's reconciliation," never an invented path. States non-overwrite boundaries, acceptance criteria, and explicit stop conditions/query budget (one scan per area, not exhaustive). Never executes discovered scripts without explicit authorization.

**commit-pr** (`skills/commit-pr/SKILL.md`): the per-task Git and pull-request workflow skill, granted to the maestro alone — kit-authored, not one of the eight upstream product-management adaptations. Applied only on the user's explicit request: never speculatively, never as a default finishing step, and never part of the brief — context-task remains the single initial brief skill. Its steps span the task rather than sitting only at its end: the branch may be created from an agreed base before implementation begins — the one step that may come early — while the commit follows review, and push and pull request follow completion. Its authorization is task-scoped: it covers exactly the one task named, never a later task, session, or subagent call. It differs in kind from the drafts-only product-management skills — it routes an execution flow (review, stage, commit, push, PR) instead of producing a document — and it grants nothing: every Git/PR shell call runs under the run's effective rules (approval per call where the effective rules require it; the kit's installer surfaces compose ask-gated shells by default, so automatic Git/PR calls need the host configured manually, and only where its precedence actually allows the allowlist), and validation stays the user's — the flow proposes the exact commands and interprets user-provided results only. Under OpenCode it is granted in maestro's skill allowlist; under Claude Code it is preloaded for maestro through the documented `skills` field; a kit role other than maestro that references it fails both installs loudly. The operator-facing runbook (em português) is [docs/commit-pr-runbook.md](../docs/commit-pr-runbook.md).

**The eight product-management skills** (`skills/competitive-brief/`,
`skills/metrics-review/`, `skills/product-brainstorming/`,
`skills/roadmap-update/`, `skills/sprint-planning/`,
`skills/stakeholder-update/`, `skills/synthesize-research/`,
`skills/write-spec/`): maestro's per-task working tools, adapted from
the upstream anthropics/knowledge-work-plugins "product-management"
plugin (v1.2.0, Apache-2.0, pinned at commit
f25a35d97b8f776bae5361a19172c4d23b7694d6) — not authored with the
kit. Each directory keeps its own LICENSE: an Apache-2.0 notice of
the modifications above the verbatim upstream Apache License 2.0
text. The adaptation, stated in each file's frontmatter and LICENSE:
frontmatter (license, compatibility, metadata provenance) added and
the upstream argument-hint dropped; the upstream CONNECTORS.md
reference replaced with an in-file, tool-agnostic connectors note;
and the upstream slash-command usage block replaced with plain
by-name invocation — kit skills are not slash commands. The body is
also adapted in three skills: sprint-planning and roadmap-update
direct action instructions become drafts-only, and stakeholder-update
bounds executive updates to under 200 words; the rest of each body
is preserved. They are
granted to the maestro alone and to no other role — under OpenCode
through maestro's skill allowlist, under Claude Code as maestro's
documented `skills` preload — and applied only when the user's
request and the reconciled task call for one, never speculatively:
context-task remains the single initial brief skill, and the eight
are never part of the brief itself. Their outputs are drafts for the
user's review — never commitments made on the user's behalf — and
they never mutate or message external systems, even when a tool for
an external service is connected in the running host: no ticket
writes, no sends, no postings. They bundle no MCP server and no
command: this kit pre-configures no MCP servers and ships no
connectors file, so an external connector is never connected
automatically — the `~~category` placeholders are tool-agnostic, and
where no tool fills one the user supplies that context.

**web-research** (`skills/web-research/SKILL.md`): Bounded live-web
investigation method for the researcher principal — one or two
queries per area, source triage (primary before secondary before
tertiary), cross-checking, and verifiable URL citations with
retrieval dates. Explicitly never assumes web access: it checks what
the run actually grants, says so plainly when web tools are absent,
and never invents links — an unlocatable claim is recorded as "not
located" with the query attempted.

**docs-research** (`skills/docs-research/SKILL.md`):
Official-documentation investigation method for the researcher
principal — local and installed docs before online copies, version
pinned to the installed release, quotes with exact location
(path:line or page/section with retrieval date), documentation-vs-
source reconciliation, and honest version-drift limits. Never
invents documentation links or section anchors.

**papers-research** (`skills/papers-research/SKILL.md`):
Academic-literature investigation method for the researcher
principal — bounded searches, preprint vs peer-reviewed distinction,
claims read against their own evidence and limitations, bounded
citation chains, and citations naming only identifiers actually
seen. Never invents papers, identifiers, or links; paywalled or
unreachable material is reported as a limit.

**react** (`skills/react/SKILL.md`), **python** (`skills/python/SKILL.md`),
**go** (`skills/go/SKILL.md`): Source-grounded implementation guidance for
the React/frontend, Python/backend, and Go/backend stack profiles
respectively, or a mixed profile that includes that stack. Each applies
only when maestro's reconciled task spec assigns the matching profile
**and** the host has actually granted/loaded the skill for this run —
never under an unknown profile, and never merely because the skill is
present in the repo, referenced in a role's `skills:` list, or confirmed
"available" by the host (discovery is not a grant and implies no
automatic injection).

**project-docs** (`skills/project-docs/SKILL.md`): a user-supplied
skill, not authored with the kit's seven — it writes and maintains a
project's documentation as an OKF bundle (README, architecture, data
model, conventions, ubiquitous language, evals, ADRs, feature specs,
decision log) and checks code against it. It is validated by
`orchestra validate` like every `skills/` directory, but it backs no
role: no role's frontmatter references it, and both installers copy
it — `references/` subdirectory included — as a starter
skill for the user's own opt-in use: granted to no fixed role, never
preloaded, invoked by name in a session, and refused loudly if a kit
role tries to reference it. Its check mode and checklist suggest
running the project's evals and an OKF validator; the operator runs
those suggestions — validation belongs to the user, and no composed
agent executes evals, validators, builds, or tests.

**no-ai-slop** (`skills/no-ai-slop/SKILL.md`): an upstream writing
skill, not authored with the kit — it ships its own `eval.md` and
`LICENSE`. It edits drafts into sharper, more human prose or flags
AI-slop patterns without rewriting. It backs the builder alone, and
only as an explicit opt-in: maestro's task spec must call the task a
writing task and grant the skill, and the builder applies it only to
prose — never to arbitrary code work, never to bulk reformatting or
"cleanup" nobody asked for. It is not a stack skill, so the unknown
profile's zero-stack-skills rule does not forbid it — a granted
writing task may use it under any profile, unknown included. Both
installers copy it as a starter skill: under OpenCode it is
granted in the builder's skill allowlist (a permission grant, not an
automatic invocation — the builder still reads the SKILL.md itself);
under Claude nothing preloads it and no frontmatter grants it — the
builder's generated file carries the skill-invocation tool as an
availability bound and bounds its use behaviorally to that same
task-gated rule. Every other role grants it not at all. A kit
role that references it fails the install loudly — under
OpenCode every role but the builder, whose reference matches its
own allowlist; under Claude every role, the builder included —
no frontmatter grant exists there, and the builder's use runs
through its skill-invocation tool alone.

## Adding more skills

This kit ships the eighteen starter skills above. Additional skills may be added to `skills/<name>/SKILL.md` following this same schema and structure.

## Role workflow this skill feeds (implemented role content, not a runtime mechanism)

Seven roles now exist in `roles/`, together consuming these skills as an
authored (not runtime-enforced) workflow: **maestro** assembles the brief
above and, after discovery, any planning, and any optional research,
reconciles exact file ownership, a per-task stack profile — React/frontend,
Python/backend, Go/backend, mixed (two or more identified stacks, never a
catch-all for an unrecognized single stack), or unknown (including any
identified but unnamed single stack) — and skills **actually granted to the
run** (not merely discovered, and not merely confirmed "available" by the
host — host confirmation of availability is not a grant and implies no
automatic injection); **ranger** (`read`, `search` only) consumes the brief
and returns a read-only, evidenced impact tree with three categories —
candidate-to-edit, consult, hypothesis — though not every entry carries
file:line evidence: an unlocatable hypothesis lead is recorded as "not
located" with the search scope and reason, never an invented citation;
**designer** (`read`, `search` only, no `edit`) consumes the brief plus
ranger's tree and plans or reviews UI/UX work without implementing;
**scout** (`read`, `search`, `shell`, `web`) optionally performs
read-only internal/external research on an uncertainty maestro names,
before or after ranger or designer, returning cited findings and the
uncertainty that remains — it decides nothing and grants nothing, and
every shell call it makes requires explicit per-call user approval;
**builder** (`read`, `search`, `edit`, `shell`) implements only within
maestro's reconciled spec — its approval-gated, filesystem-only
shell runs each call under the user's explicit approval, only
inside maestro-confirmed ownership (a deletion only of a
task-named path, with the user's approval), never scripts, tests,
lint, format, network access, Bazel, or any wrapper, and never
verification; **validator** (`read`, `search`, `shell`) is
maestro's one-shot post-implementation verification child — dispatched
only after implementation has returned, never a primary — which
derives the exact check list from the task acceptance spec plus the
project's declared checks (read-only leads, or bounded discovery where
none are declared), proposes the entire exact list for the user's one
approval, runs only the approved checks and only where the project's
effective rules allow (list approval is not shell authorization; in
agent-kit the user owns all validation, so there it proposes the exact
commands and interprets user-provided results only), never edits, and
reports per-check pass/fail/not-checked verdicts with functional
traceability to maestro, which owns the fixes — no declaration schema
or runner (`roles/validator.md` carries the v1 contract); and
**researcher** (`read`, `search`, `shell`, `web`,
`edit`) is a separate, independent interactive research principal the
user invokes directly — never a maestro child — which accepts a broad or
specific question, proposes a short research plan, investigates by
source type with its three research skills (web-research,
docs-research, papers-research — none assumes web access, and none
invents links), returns verifiable citations with explicit limits, and
iterates with the user while never editing source, delegating, or
running validation: its `edit` writes only its own research artifacts —
the interim draft (uniquely named, outside the project, created
before the first research pass and updated after every pass, kept
with its path reported, pre-approved by the user's standing
instruction — no additional conversational per-access question —
while the run's own runtime permission prompts are still obeyed
normally, stopping for a report when one is denied or
unavailable), and, once the user closes a substantive
investigation, the final paper at the destination the user chose
before the research started, written only after approval
(`docs/research/<topic>.md` suggested; an existing file is never
overwritten — the first free `-v1`-style suffixed name instead —
and the finished paper is delivered in full with its saved path).
`roles/researcher.md` carries the paper workflow's full rules.
Stack-specific skill routing (React, Python, Go, mixed)
applies only when project evidence supports that profile **and** a skill
is actually granted to the run — availability alone never suffices. An
**unknown profile means builder proceeds role-only with zero definitive
stack skills even when a stack skill has been granted to the run**: builder
does not read, follow, or cite a granted stack skill's guidance under an
unknown profile. This workflow is authored instruction in each role's body
(`roles/maestro.md`, `roles/ranger.md`, `roles/designer.md`,
`roles/builder.md`, `roles/scout.md`, `roles/validator.md`,
`roles/researcher.md`), not a
runtime orchestration mechanism: `orchestra validate`'s schema checks
each role's frontmatter only — it does not sequence roles, hand off a
task between them, or select and attach a skill. See [Composition
model](../docs/design/composition-model.md)
§§1–2 and [Decisions](../docs/design/decisions.md) for the fuller,
cross-referenced detail. Separately, the eighteen starter skills here
(`context-task`, `commit-pr`, the eight product-management skills
(`competitive-brief` through `write-spec`), `web-research`,
`docs-research`, `papers-research`, `react`, `python`, `go`,
`project-docs`, `no-ai-slop`) are also
copied as global
OpenCode skill assets by the opt-in installer documented in
[docs/opencode-global-install.md](../docs/opencode-global-install.md); that
installer copies these files verbatim and does not alter their
content, `project-docs` is copied without any role grant — the user
opts in by invoking it by name in a session — the eight
product-management skills and `commit-pr` are granted to the maestro
alone, in maestro's skill allowlist, and `no-ai-slop` is
granted to the builder alone, in the builder's skill allowlist for
the writing tasks a task spec names. The Claude Code installer
([docs/claude-code-global-install.md](../docs/claude-code-global-install.md))
copies the same eighteen skills, `project-docs` included — there
the eight product-management skills and `commit-pr` are preloaded for
the maestro alone through the documented `skills` field, while `project-docs`
and `no-ai-slop` arrive without any role grant or preload — and the
builder's use of `no-ai-slop` there
is behavioral, through its skill-invocation tool, never a frontmatter
grant.

See ../schemas/README.md for the full schema reference.
