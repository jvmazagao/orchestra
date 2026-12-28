---
name: project-init
description: Prepare a new or existing target repository to work with Orchestra's installed agent roles — confirm the root, stack, and harness, discover the real declared commands read-only, and, after a human-approved checkpoint, write the minimal local instructions (AGENTS.md/CLAUDE.md). Use when the user asks to set up, onboard, or initialize a project repository for Orchestra; not for initializing the Orchestra kit itself.
---

# Project Init

This skill prepares a **target repository** — new or existing — so
Orchestra's installed agent roles can work on it with accurate, minimal
local context. It is a preparation flow, not a generator: it writes
small instruction files and records facts; it never scaffolds an
application, never implements the project's product (a Pomodoro app is
the canonical example of what stays out of scope), and never invents
scripts or tooling.

It never initializes the Orchestra kit itself: kit validation and the
harness installers own that, and this skill never runs them.

## Standing facts about the environment

- The installed agent roles (maestro, ranger, designer, builder, scout,
  validator, researcher) are **global** harness agents. Repo-level files
  never redefine them: an AGENTS.md or CLAUDE.md generated in the target
  repository adds project context only — it redefines no role (maestro
  included), grants no permissions, and loads no skill.
- **Distribution is not a grant.** Before using project-docs — or any
  other skill — inside this flow, verify the host actually granted and
  loaded it for this session. A skill that is installed, copied, or
  merely present on disk is not access.
- If project-docs is not actually granted: **stop and report the
  dependency**, or propose an approved minimal role-only fallback —
  writing only the minimal local instruction facts below. Never
  silently claim access to a skill, and never make any skill's
  invocation a mandatory automatic step of this flow.
- When project-docs **is** actually granted, reuse its conventions
  through that granted skill instead of re-authoring parallel
  documentation rules here.

## Scope: minimal setup, not a documentation tree

The default deliverable is the **simplest minimal repo setup**: the
smallest instruction file set that makes the repository workable by the
agents — plus, only when missing and separately approved, the smallest
set of supporting local facts. A full OKF documentation tree
(README, architecture, data model, ADRs, specs, decision log) is
opt-in through the project-docs skill, never this skill's default.

## Root and path safety

- Confirm the repository root, and confirm it lies **within the current
  working directory** (the checkout). Everything written uses relative,
  portable paths.
- Stop and ask when the root is ambiguous (an unclear monorepo root,
  several candidate roots) or when any target path falls outside the
  checkout.
- Never write outside the project; never touch global or user-level
  configuration.

## Discovery — read-only and bounded

Read only what the setup needs:

1. Stack and build files (for example `go.mod`, `package.json`,
   `pyproject.toml`, `Makefile`, CI configuration).
2. Existing local instruction files (`AGENTS.md`, `CLAUDE.md`,
   `CONTRIBUTING.md`) and any project docs they point to.
3. The **real** commands those files declare. Never invent a tool,
   command, or check the repository does not itself declare.

Distinguish **found versus loaded**: an instruction file that exists in
the repo but that the host has not loaded for this session is recorded
as evidence, not treated as authority. Preserve existing content:
never overwrite an existing file without an explicit create-vs-edit
approval, and never create duplicative AGENTS.md/CLAUDE.md mirrors —
when both exist, edit each according to the harness's actual support
rather than blindly copying one into the other.

## Harness confirmation

Confirm which harness or harnesses the user actually runs (OpenCode V2,
Claude Code, both, or another). Generate `AGENTS.md` and/or
`CLAUDE.md` only per **actual host support**: do not assume automatic
cross-loading between the two files, unsupported import or include
mechanisms, or any behavior the host does not document. When support is
unclear, say so and ask.

## Checkpoint before any write

Present the plan and **wait for explicit human approval**:

- the exact target repository and its confirmed root;
- the stack and the harness;
- the exact files to write, create-vs-edit for each;
- the project choices (scope of the minimal setup, instruction
  language);
- missing information and open questions;
- dependencies — project-docs actually granted or not;
- evals available versus missing;
- acceptance criteria and stop signals for the setup itself.

## What the minimal local instructions contain

Keep the local instructions minimal and factual — no invented content:

- the project's **actual purpose**, in the user's or the repo's own
  terms;
- the **stack**, as discovered;
- **working paths** — where the code, tests, and docs live;
- the **declared commands** — only commands the repo itself declares;
- the **effective coding conventions** — only those observable in the
  repo or stated by the user;
- **acceptance criteria** for the project's work;
- **boundaries** — what the agents must not touch.

## Evals

Evals are never a default of the minimal setup. When the project's
approved rules or requirements call for them:

- propose only stack-appropriate structural or behavioral checks for
  **approved real rules and requirements** using the **existing
  toolchain**;
- no placeholder evals that pass trivially, no new dependencies, and no
  claim that an eval runs without validating it;
- unknowns stay explicitly `missing` or `manual`;
- keep automated, manual, and missing coverage distinct, and keep
  implemented versus executed results distinct;
- the OKF evals playbook (`docs/design/evals.md`) belongs to the
  project-docs layout — reference it only if that skill's structure is
  actually in use.

## Optional runbook

On request, propose a runbook with objective, prerequisites, steps,
approvals, acceptance, and stop signals. No automatic executor is ever
created for it.

## Hard boundaries

- No CLI changes, no `orchestra.yaml`, no templates, no external
  network access.
- No automatic installations, no scripts, no checks, no git commits,
  no writes to global configuration.
- Never read or modify secrets or `.env` files; `.env.example` is safe
  to read.
- No comment additions or comment removals in existing code unless the
  user explicitly authorizes it.

## Existing projects and resumability

For an existing repository, produce a **resumable, idempotent plan**:
no duplicate files, and each step re-runnable without creating second
copies. Preserve existing content rather than rewriting it — and never
claim byte-level idempotence for reruns.

## Workflow model

Maestro coordinates this flow: the original context-task brief happens
once; ranger performs the read-only discovery; maestro reconciles exact
file ownership; the builder implements within that bounded ownership.
This skill never duplicates the brief and never authorizes direct
writes by maestro.

## Handoff at the end

Return:

- the changed and the proposed files;
- the pending human decisions;
- the statement that the validator's assessment happens once, after
  review, under the applicable permissions — checks are not authorized
  by this init.

## Example invocation

> Use project-init to set up my React/TypeScript Pomodoro app
> repository at `./pomodoro` for Orchestra: confirm the root, discover
> the stack from `package.json`, and after my approval write a minimal
> `CLAUDE.md` with the purpose, stack, working paths, declared
> commands, conventions, acceptance criteria, and boundaries — no
> scaffolding and no app code.

The example names an invocation, nothing more: this skill never
implements the Pomodoro app and never invents scripts for it.
