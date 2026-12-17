---
name: project-docs
description: Write and maintain a project's documentation as an OKF (Open Knowledge Format) bundle — README, architecture, data model, conventions such as DI, ubiquitous language, evals, ADRs grouped by topic, feature specs and the decision log — and check code against it. Use for any design doc, ADR, spec, glossary, decision log or architecture-conformance task.
---

# Project Docs

The documentation is the **premise of the project**: what it is, the rules the code must follow now and keep following, the features it must deliver, and every decision behind them. A project can be a service, a library, a CLI, a worker, a monorepo package or a set of markdown documents; the same structure applies to all of them, and documents that do not apply are left out.

Every agent that touches the project reads the docs first, every rule and requirement is backed by an eval, and every decision is recorded in the decision log.

This file holds the rules shared by every document. Each document type has its own reference file with its location, template, rules and checklist. **Read this file, then read only the reference file of the type you are writing.**

All documentation follows the **Open Knowledge Format (OKF) v0.3** and is written in English.
- Spec and reference skills: https://github.com/open-knowledge-format/open-knowledge-format
- v0.3 changes: https://cloud.google.com/blog/products/data-analytics/introducing-okf-v0-3
- v0.2 (trust and provenance): https://cloud.google.com/blog/products/data-analytics/okf-v0-2-adds-trust-signals

## Document types

OKF leaves `type` free-form and requires consumers to accept unknown types. This is the project's own vocabulary. Use exactly these names.

| Type | Location | Reference | Log words |
|---|---|---|---|
| `Project` | `/README.md` | [references/readme.md](references/readme.md) | Creation, Update |
| `Architecture` | `/docs/design/architecture.md` | [references/architecture.md](references/architecture.md) | Update |
| `Data Model` | `/docs/design/data-model.md` | [references/data-model.md](references/data-model.md) | Update |
| `Convention` | `/docs/design/<name>.md` (e.g. `dependency-injection.md`) | [references/convention.md](references/convention.md) | Update |
| `Glossary` | `/docs/design/ubiquitous-language.md` | [references/glossary.md](references/glossary.md) | Update |
| `Playbook` | `/docs/design/evals.md` | [references/evals.md](references/evals.md) | Update |
| `ADR` | `/docs/adr/<topic>/NNN-<slug>.md` | [references/adr.md](references/adr.md) | Proposal, Decision, Rejection, Supersession |
| `Spec` | `/docs/specs/<feature>/NNN-<slug>.md` | [references/spec.md](references/spec.md) | Spec, Shipped, Dropped |

### Adding a type
Add a type only when none fits:
1. Write `references/<type>.md` following the structure of the existing references: *Location*, *Frontmatter*, *Template*, *Rules*, *Checklist*.
2. Add a row to the table above.
3. Add its folder to the layout and its index to the root `index.md`.
4. Record a log **Update** entry in every project that starts using it.

## Layout

The **repository root is the OKF bundle root**. One repo = one bundle.

```text
index.md                     # Bundle root index: okf_version, description, license + top-level sections
README.md                    # type: Project
AGENTS.md, CLAUDE.md, CONTRIBUTING.md, CHANGELOG.md   # no `type` → skipped by OKF consumers
docs/
  index.md                   # Folder index (no frontmatter)
  log.md                     # Decision log
  design/                    # The premise: Architecture, Data Model, Conventions, Glossary, Evals
  adr/
    index.md                 # ADR topics
    <topic>/
      index.md               # Topic history
      NNN-<slug>.md
  specs/
    index.md                 # Features and their state
    <feature>/
      index.md               # Feature history
      NNN-<slug>.md
```

If the repo already uses other paths, keep them and state the mapping in the root `index.md`.

Only markdown files with a non-empty `type` are concepts. Never add `type` to files that are not project knowledge (changelogs, contributing guides, agent instructions), and never to files under `vendor/`, `node_modules/`, `third_party/` or generated folders.

## Collaboration model

The human has final say on everything. The orchestrator (whichever one runs this skill) and this skill propose; the human decides. **Stop and wait for the human** at these checkpoints, returning the payload described under *Output to the orchestrator*:

1. **Before writing**: confirm the type, mode, files and open questions.
2. **After the draft**: the human reviews. Only after explicit human approval may a document move to `status: stable` and receive a `human:` verification.
3. **Before implementing**: no code change that depends on a document, ADR or spec until it is approved.
4. **When code violates the docs**: report the violation. Never silently change the code *or* the docs to make them agree.

If the skill runs without an orchestrator, address the checkpoints to the human directly.

## Modes

| Mode | When | Output |
|---|---|---|
| `init` | Project has no docs | Root `index.md`, `README.md`, `docs/index.md`, `docs/log.md`, `docs/adr/index.md`, `docs/specs/index.md`, and the design documents that apply, all as `draft` |
| `write` | Create or change one document of a type | The document as `draft`, index and log entries |
| `fold` | An ADR or spec was approved and changes the premise | Affected design documents updated; see the ADR and Spec references |
| `check` | Verify code conforms to the docs | Violation report, no edits |

If unclear, ask at checkpoint 1.

## Frontmatter (all types)

```yaml
---
type: Architecture                  # REQUIRED. A type from the table above.
title: Webhook Delivery Architecture
description: One sentence saying what this concept covers and when to read it.
resource: /internal/webhook         # the asset it describes, if any
tags: [webhook-delivery, architecture]
status: draft                       # draft | stable | deprecated (absent = stable)
superseded_by: /docs/...            # only when deprecated and replaced
generated:
  by: <agent>/<version>             # the agent that wrote it, e.g. claude-code/claude-opus-5-5
  at: 2026-12-11T10:00:00-03:00     # RFC 3339 with offset; last meaningful content change
verified:                           # ONLY after explicit human approval
  - by: human:<id>
    at: 2026-12-11T15:00:00-03:00
sources:
  - id: dispatcher
    resource: /internal/webhook/dispatcher.go
    title: Dispatcher implementation
---
```

Type references add their own fields on top of these.

- **Actors**: `<producer>/<version>` for agents and tools, `human:<id>` for people, `team:<id>` for teams, `process:<id>` for automation. Only `human:` makes a document human-reviewed. Use the real name of whichever agent wrote the content.
- **Trust after edits**: a verification counts only if `verified.at >= generated.at`. Any meaningful edit bumps `generated.at`, so the document drops back to unverified until the human re-confirms. Keep old verifications as history; never delete them and never write one without approval.
- **Paths**: always bundle-relative with a leading `/`, resolved from the repository root (`/internal/webhook/dispatcher.go`). They stay valid when a document moves. Use `https:` URLs only for things outside the repo.
- **Extensions**: fields OKF does not define use the `x-designdoc-<name>` prefix. Preserve every key you do not understand when editing.
- **Per-claim provenance**: cite facts about the current code with markdown footnotes whose label matches a `sources[].id`: `Deliveries are retried with exponential backoff.[^dispatcher]`. A claim you could not verify in code is marked `[unverified]` and listed under *Open questions*.

## Reserved files

### Root `index.md`
The only `index.md` with frontmatter. One bullet per top-level concept or folder, reusing each concept's `description`:

```markdown
---
okf_version: "0.3"
description: Knowledge bundle of <project> — what it is, its design premise, its features and its decisions.
license: <license or "Internal — <company> only">
---

# Project
* [<Project name>](/README.md) - <description from README frontmatter>

# Design
* [Design docs](/docs/index.md) - Architecture, data model, conventions, ubiquitous language and evals.

# Features
* [Specs](/docs/specs/index.md) - Feature specifications and their state.

# Decisions
* [Decision log](/docs/log.md) - Every decision, summarized, newest first.
* [ADRs](/docs/adr/index.md) - Architecture decision records grouped by topic.
```

### Folder `index.md`
No frontmatter. Headed sections with one bullet per concept: `* [Title](/path.md) - description`. Each type reference shows the format of its own folder index.

`docs/index.md`:
```markdown
# Design
* [Architecture](/docs/design/architecture.md) - <description>
* [Data Model](/docs/design/data-model.md) - <description>
* [Dependency Injection](/docs/design/dependency-injection.md) - <description>
* [Ubiquitous Language](/docs/design/ubiquitous-language.md) - <description>
* [Evals](/docs/design/evals.md) - <description>
```

### `docs/log.md`
The decision log. No frontmatter. ISO date headings, newest first, one bullet per event with a leading bold word from the type table:

```markdown
# Decision Log

## 2026-12-11
* **Supersession** — [consumer-usage/002](/docs/adr/consumer-usage/002-sqs-sns-consumers.md) replaces [consumer-usage/001](/docs/adr/consumer-usage/001-kafka-consumers.md): events are consumed from SNS → SQS instead of Kafka, removing the self-managed cluster. Approved by human:<id>.
* **Spec** — [webhook-retries/001](/docs/specs/webhook-retries/001-backoff.md): failed deliveries are retried with exponential backoff for up to 24h. Approved by human:<id>.

## 2026-12-02
* **Creation** — Initial docs for the project.
```

Plus **Deprecation** for any retired document. Refer to ADRs and specs as `<topic-or-feature>/<NNN>`. Each bullet must be readable without opening the linked document.

## Workflow

1. **Read before writing.** Read the root `index.md`, `README.md`, `docs/log.md`, the design documents, and the indexes and documents of any ADR topic or feature the work touches. Never contradict an accepted decision without an ADR that supersedes it. Then explore the code the work concerns: entry points, modules, layer boundaries, composition root, persistence, external dependencies, existing tests and checks (for a library, also the public API).
2. **Read the type reference** for the document you will write.
3. **Checkpoint 1.** Return the type, mode, files and open questions. Wait.
4. **Write** using the type template. Examples use the repo's real language, package names, error style and libraries, and are plausible to compile. Short, focused snippets.
5. **Self-check.** Run the common checklist, the type checklist and the OKF validator if available. Save as `draft`, update indexes, add the log entry.
6. **Checkpoint 2.** Return for review. Wait.
7. **After approval.** Set `status: stable`, add the `human:` verification with the approval time, apply the type's approval steps, and update indexes and the log.

## Check mode

1. Run every eval in the coverage matrix of `/docs/design/evals.md` and report results.
2. For rules and requirements marked `manual` or `missing`, inspect the code and report suspected violations with file references.
3. Report ubiquitous-language terms used inconsistently in code.
4. Report documents whose trust dropped (edited after the last human verification).
5. Report code that still follows a superseded ADR, and shipped specs whose acceptance evals fail.
6. **Do not fix anything.** Return the report at checkpoint 4.

## Writing rules

- Plain, direct English. Define acronyms on first use. No emojis.
- Every rule, invariant and requirement has a stable ID (`ARCH-`, `DATA-`, `DI-`, `LANG-`, `REQ-`) and a row in the coverage matrix. One without an eval is marked `missing`, never hidden.
- Facts about the current code cite a source footnote; claims about the future need a justification.
- Mermaid for all diagrams.
- Never invent metrics, incidents or people.
- One concept per file. If a document passes ~1,500 words, split it into linked concepts.

## Common checklist

- [ ] Read the root index, README, log and every document the work touches before writing.
- [ ] Read the type reference and ran its checklist.
- [ ] Every document has frontmatter with a `type` from the table; no other file gained a `type`.
- [ ] Root `index.md` has `okf_version: "0.3"`, `description` and `license`; it is the only `index.md` with frontmatter; every concept is listed in some index.
- [ ] `docs/log.md` has a bullet for this change under today's date, newest first.
- [ ] All paths and links are bundle-relative with a leading `/`.
- [ ] Timestamps are RFC 3339 with offset; `generated.at` was bumped on every meaningful edit.
- [ ] No `human:` verification was added without explicit human approval.
- [ ] Current-state claims cite a `sources` footnote or are marked `[unverified]`.
- [ ] No emojis.
- [ ] OKF validator passes on the repo root, if available (`skills/okf-generate/scripts/validate.py` in the OKF repo), excluding `vendor/`, `node_modules/`, `third_party/` and generated folders.

## Output to the orchestrator

At every checkpoint, return only:

```yaml
checkpoint: before-writing | after-draft | before-implementing | violation
type: <document type>
mode: init | write | fold | check
files: [<paths written or to be written>]
summary: <3 lines max>
recommendation: go | no-go | go-with-conditions | n/a
log_entry: <the bullet added or proposed for docs/log.md>
violations: [<ID: file:line — description>]   # check mode
open_questions: [<questions that need the human>]
next_step_if_approved: <what the orchestrator does after the human approves>
```

The orchestrator relays this to the human and waits for an explicit decision before moving on.
