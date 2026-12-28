---
type: Reference
title: contributing — developing, checking, packaging, and releasing orchestra
description: >-
  The developer guide for the orchestra repository: running the CLI
  from source, the approval-gated validation suite, the validate-only
  architecture and role-workflow model, the starter-skill catalog,
  local packaging, and the human-published release pipeline.
tags: [orchestra, contributing, development, reference]
---

# Contributing to orchestra

This is the developer guide for the `orchestra` repository: running
the CLI from source, the validation suite, the architecture and
execution model behind the kit, the starter-skill catalog, local
packaging, and the release pipeline. For installing and using a
published `orchestra`, read the [root README](../README.md) — its
quick start needs nothing but a release tarball.

Two standing rules frame everything below:

- **This document is documentation, subordinate to the code.** The
  authoritative CLI is [`cmd/agentsync/main.go`](../cmd/agentsync/main.go),
  the authoritative schemas are
  [schemas/README.md](../schemas/README.md), and where this document
  and the code seem to disagree, the code wins
  ([design/source-of-truth.md](design/source-of-truth.md)). Nothing
  in the repository loads, parses, or auto-syncs this file.
- **Validation is delegated once, to the validator role — and to
  nothing else.** Maestro and the implementation roles (ranger,
  designer, builder, scout) run no checks and never any script or
  workflow as a proxy. The validator derives the exact relevant
  check list from the task's criteria and this repository's declared
  entry points, proposes that entire list for the user's one
  approval, and runs only the approved checks, only where the run's
  effective rules allow. A list approval grants no shell permission
  by itself: every call follows the session's effective approvals —
  nothing in this document, the CI, or a list approval implies one.
  Where the operator or a runtime permission reserves execution to
  the user, the validator hands off the exact commands, reports them
  as not-checked, and interprets user-provided results only.
  Formatter writes are never part of a read-only check run — each
  needs its own explicit approval — and checks stay off the network
  and away from real installs except as explicitly consented,
  separately scoped steps. The commands below are documentation; the
  one declared machine-run place is the pull-request CI, which no
  agent triggers as a proxy.

## Running from source

Requirements: Go 1.25.8+ (pinned by [go.mod](../go.mod)) and `git`.
The checkout root is itself a kit root (a regular `agentsync.yaml`),
so kit-sourced commands need no `--kit`:

```sh
git clone https://github.com/jvmazagao/orchestra
cd orchestra
go run ./cmd/agentsync validate
```

The full source-form command surface:

```sh
go run ./cmd/agentsync validate [--kit path]   # validate a kit's schemas and cross-references
go run ./cmd/agentsync install opencode --global [--dry-run]   # opt-in OpenCode V2 global install
go run ./cmd/agentsync models opencode --global [--dry-run]    # opt-in: change installed OpenCode agents' models only
go run ./cmd/agentsync install claude --global [--dry-run]     # opt-in Claude Code user-level install
go run ./cmd/agentsync plugin install opencode-subagent-sidebar --global [--dry-run]
go run ./cmd/agentsync update                    # self-update: install the latest stable release
go run ./cmd/agentsync version                   # prints "orchestra dev"; release builds inject the version
```

The `interactive` menu and the three `uninstall` commands are the
newest surfaces — implemented in the current source, documented in
[cli/features/interactions/index.md](cli/features/interactions/index.md)
and
[cli/features/uninstall.md](cli/features/uninstall.md):

```sh
go run ./cmd/agentsync                          # bare: the same guided menu, the default with no command (needs a real terminal)
go run ./cmd/agentsync interactive               # guided menu over the same Go handler cores (needs a real terminal)
go run ./cmd/agentsync uninstall opencode --global [--dry-run]
go run ./cmd/agentsync uninstall claude --global [--dry-run]
go run ./cmd/agentsync uninstall cli [--dry-run]
```

Distribution is GitHub Releases tarballs, never a `go install`
artifact (the module is not qualified for `go install`). Bootstrap
without a checkout is the repository-root
[`install.sh`](../install.sh) one-liner, documented in
[docs/install.md](install.md): a POSIX `sh` script needing no Go —
it verifies a downloaded release against its checksum manifest,
extracts only the `orchestra` binary, and invokes that binary's own
`update` handler for every global check and write; the updater
itself stays shell-free, implemented directly in Go. From a clone,
`go run ./cmd/agentsync update` remains the alternative bootstrap:
it installs the latest **stable** release of `jvmazagao/orchestra`
into the managed layout under `$HOME`
(`~/opt/orchestra-<tag>-<os>-<arch>/` plus the
`~/.local/bin/orchestra` command link), after which the packaged
`orchestra …` form replaces the source form for every command. Both
require the public repository and a published stable Release
carrying the four platform bundles and their checksums; until one
exists they fail with that exact explanation, and older release
binaries without the `update` command do not self-update.

## Checks

The Make targets are the canonical verification entry points
([Makefile](../Makefile)):

```sh
make changed                 # full pass: go vet + go test + gofmt check (the default target)
make fmt                     # format every Go source file in the module (writes)
make lint                    # go vet ./...
make test                    # go test ./...
```

`scripts/eval_builder_skills.py` is an opt-in eval, outside `make` and
CI because it runs real Claude Code sessions that cost money: it gives
the builder role a small Go task with the `go` skill granted and grades
each run (`python3 scripts/eval_builder_skills.py`).

`make changed` checks the whole module; it does not yet scope checks
to changed files — scoping it would change the target's contract and
is left for an explicit, separately approved change. The opt-in
`make ast-check` is deliberately **not** part of `changed` or any
CI. The kit's Go comment policy is enforced by Go code, not
ast-grep: `internal/commentpolicy` owns the policy and the scan
(`parser.ParseComments`). Two exemptions: each comment whose own
text starts with the literal immediate `//go:` prefix (prefix
shape only, no directive-name validation), and the file's package
doc group when the whole group is line comments and its first
line's normalized text begins with `Package` (any package) or
`Command` (package main only), followed by a space and a
non-empty remainder. `cmd/commentcheck` scans `cmd/` and
`internal/` — every `.go` file, tests included; roots must stay
inside the working directory, roots reached through symlinks are
rejected as errors, and symlinked entries inside a scanned tree
are skipped — printing one JSONL record per finding (`file`,
`ruleId`, `line`, `message`) plus structured `{"error": ...}`
records for unreadable, unparseable, or out-of-scope roots, so
scan errors stay visible even though `go run` wraps every nonzero
program exit into its own exit 1.
[`scripts/ast_check_summary.py`](../scripts/ast_check_summary.py)
is the runner: it always runs the fixture tests first (`go test
./internal/commentpolicy ./cmd/commentcheck`), then the scan
(`go run ./cmd/commentcheck -roots cmd,internal`), classifying the
scan from its JSONL records, never the exit code alone, and prints
one bounded status line (`go-fixture=<STATUS> go-scan=<STATUS>
findings=<N|unknown> sg-fixture=<STATUS> sg-scan=<STATUS>
overall=<PASS|FAIL>`, plus an explicit `sg-skip` reason when the
ast-grep lane is inactive). Those two Go packages are ordinary
module packages, so their unit tests also run under `make test`
and `make changed`; only the scan itself stays opt-in. A generic
ast-grep lane exists in the same runner and runs only when YAML
rule files exist under `rules/` — none do today, so the lane is
skipped explicitly and the pinned ast-grep CLI (`npm ci`, never
automatic; the dev dependency is kept, not removed) is not needed
for the comment policy, only for possible future YAML rules. The
comment-policy scan still fails on purpose, because existing Go
comments are expected violations; removing them is a separate
cleanup task, and no comment cleanup happened with the migration.
`make ast-check AST_CHECK_REPORT=<path>` additionally opts into a
full-detail report (schema `ast-check-report/3`, one section per
lane, the complete streamed scan JSONL) written to a **new** file
with mode 0600 — never overwriting, never creating directories;
`.context/` (git-ignored) is the recommended destination, and
nothing is written without the variable.

The comment-policy runner carries its own stub-based unit suite,
[`scripts/test_ast_check_summary.py`](../scripts/test_ast_check_summary.py)
— it stubs both lanes and never runs the real `go` or ast-grep
binaries — wired into no Make target; it runs directly, like the
bootstrap suite below:

```sh
python3 scripts/test_ast_check_summary.py
```

The validation boundary is a rule of this repository's role model,
and it lives in the composed instructions, not only in this guide:
[`AGENTS.base.md`](../AGENTS.base.md) — the base every composed agent
carries — lets no role but the validator execute a check, and the
validator only where the project's effective rules allow the run.
Maestro and the implementation roles run none of these targets, no
workflow, and no script as a proxy. The one declared machine-run
place is the pull-request workflow
[`pr-checker.yml`](../.github/workflows/pr-checker.yml): it triggers
on pull requests only (opened, pushed to, reopened, or promoted from
draft to ready), checks out GitHub's merge ref for the PR with
`contents:read` only and no persisted credentials, and runs exactly
`make changed` and `go run ./cmd/agentsync validate`, nothing else —
no merge, no push, no release, no scripts. That is a machine executor
on GitHub Actions, not an agent permission: no agent triggers it, and
nothing this document says about it grants one.

`orchestra validate` therefore runs in exactly two places: locally,
from a checkout or a packaged bundle — typed by you, or run by the
validator only under the approval model above; and in that PR CI,
against each PR's merge result. The release workflow runs nothing
like it — the checks behind a published Release belong to the person
publishing it.

### The bootstrap script and its tests

The root [`install.sh`](../install.sh) and
[`scripts/test_install_bootstrap.py`](../scripts/test_install_bootstrap.py)
carry their own standalone checks, deliberately outside the Make
targets — no Makefile change wires them in:

```sh
sh -n install.sh
python3 -m unittest discover -s scripts -p test_install_bootstrap.py
```

The unittest suite is offline and standard-library-only: `curl`,
`uname`, `tar`, the sha256 tool, and the extracted candidate are
fakes on a scratch `PATH`; nothing touches the network or any global
path, so the suite sits inside the ordinary approval-gated model
above. A real bootstrap — network download and writes into the real
`$HOME` — never rides along inside a check list: it is its own step,
run only with explicit consent. The script's tar usage (`-O`, `--`,
per-member listing) targets both GNU tar and bsdtar; that runtime
behavior, like the installer itself, is established only by user
validation.

`install.sh` is not packaged: `scripts/package_orchestra.sh` puts
only the executable and its `kit/` into a bundle, the release
workflow is unchanged, and the script reaches users as the
repository's raw `main` content — the bootstrap a user pipes is
whatever `main` carries at that moment.

## Architecture and execution model

The kit is **validate-only**. `roles/`, `skills/`,
`agentsync.yaml`, and `hooks.yaml` are schema-checked by
`orchestra validate` (implemented in `internal/kit`); nothing in the
repository generates, syncs, or executes kit content, and nothing
sequences, invokes, or hands off work between roles at runtime. The
OpenCode and Claude Code installers are separate, narrower surfaces:
each composes the kit's fixed roles and starter skills into one
harness's own documented user-level configuration. They are not a
general cross-harness generator, and no other harness is supported.

### What validate checks

Full field-by-field schemas are in
[schemas/README.md](../schemas/README.md); the rules below are the
complete set enforced by `orchestra validate`. Exit codes: `0`
valid, `1` invalid (all problems listed on stderr), `2` usage error —
including when no kit source can be resolved.

**Tier vocabulary (breaking change):** the canonical top tier is
`maestro`, renamed from `orchestrator` (the shipped role is
`roles/maestro.md`). `orchestrator` is rejected everywhere a tier is
validated: a role's `model_tier`, a tool's `tiers` list, and a
target's tier keys.

**agentsync.yaml**

- `version` required, must be `1`.
- `tools` mapping required: keys must be a subset of
  `read` / `search` / `shell` / `edit` / `web`; each tool lists a
  non-empty, duplicate-free set of tiers from
  `maestro` / `fast` / `strong`.
- Targets: names must be kebab-case; tier keys must be canonical
  tiers. An **enabled** target tier requires a non-empty model that
  is not a placeholder, and a tier granted by at least one tool in
  the mapping.
- Unknown YAML fields are rejected (strict decoding).

**roles/&lt;name&gt;.md**

- Frontmatter required; `name` kebab-case and matching the file name;
  `description` required; `model_tier` from the enumerated tiers;
  `capabilities` non-empty, duplicate-free, subset of the five
  canonical tools; `skills` entries kebab-case and existing under
  `skills/<name>/SKILL.md`.
- A kit needs `AGENTS.base.md` (non-empty) and at least one role.
  This kit ships eight roles (below).

**skills/&lt;name&gt;/SKILL.md** (optional)

- Agent Skills standard fields: `name` kebab-case, matching the
  directory; `description` required; optional `license` and
  `compatibility` as non-empty strings when present, and `metadata`
  as a non-empty mapping when present; unknown fields rejected.

**hooks.yaml** (optional)

- When present, a bare YAML list of hooks; an empty hook list is
  `[]`. Each entry needs `on` from `after_edit` / `before_shell` /
  `before_finish` / `session_start`, a `blocking` boolean, and a
  `run` that is either one of exactly `make fmt` / `make lint` /
  `make test` / `make changed` or a relative, `..`-free, existing
  script path inside the kit — arbitrary shell strings are rejected.
  This restriction is the kit's user contract: all agents and hooks
  only call Make targets (scripts referenced later must themselves
  call the targets). Unknown fields are rejected; the document must
  be a list, not a mapping.

**Path safety.** Every configured path (hook `run` script paths,
role `skills` references) goes through a traversal guard that rejects
absolute paths, empty paths, and `..` segments before joining to the
kit root. Make target commands are matched as exact strings and
never resolved as paths. The check is lexical; symlinks are not
resolved.

**Hooks are inert.** No hook scripts ship with the kit; hook entries
are schema-validated only and never executed. `blocking` semantics
are documented, but hook execution remains unimplemented and
unscoped.

**Kit source resolution**, shared by every kit-sourced command and
failing closed at every step:

1. An explicit `--kit path` always wins and never falls back: it
   must name an existing directory.
2. Without `--kit`, the packaged kit wins first: a real `kit/`
   directory directly next to the `orchestra` executable's real path
   (symlinks resolved), marked by a regular `kit/agentsync.yaml`. A
   `kit/` that exists but is not a valid packaged kit — a symlink, a
   non-directory, or a missing or non-regular marker — fails closed
   with a repair hint instead of silently switching sources.
3. With no adjacent packaged kit, the current directory is used only
   when it is itself a kit root (a regular `agentsync.yaml`) — the
   source form above works exactly this way.
4. Anything else is a clear error naming `--kit <path>`; no upward,
   home, or registry search is ever performed.

### The role workflow as authored instructions

The eight roles — `maestro`, `ranger`, `designer`, `builder`,
`scout`, `validator`, `sentinel`, `researcher` — encode a brief → discovery →
plan (if UI) → optional research → reconcile → implement → review
workflow as **authored prose** in each role's body
(`roles/maestro.md`'s "Task flow" section is the fullest statement of
it). Maestro assembles the initial brief and reconciles exact file
ownership, a per-task stack profile — React/frontend, Python/backend,
Go/backend, mixed (two or more identified stacks, never a catch-all
for an unrecognized single stack), or unknown (including any
identified but unnamed single stack) — and **skills actually granted
to the run** (never a skill that is merely discoverable, and never
one a host merely confirms as "available": host confirmation of
existence is not a grant and implies no automatic injection). Ranger
performs read-only discovery and returns an evidenced impact tree,
recording unlocatable hypothesis leads explicitly as "not located"
rather than inventing citations. Designer plans and reviews UI/UX
work without editing. Scout optionally performs read-only
internal/external research on an uncertainty maestro names, returning
cited findings and remaining uncertainty without deciding anything.
Builder implements only within maestro's confirmed ownership; per
`roles/builder.md`'s own stated rule, an unknown stack profile means
the builder works role-only, with zero definitive stack skills, even
if a stack skill has been granted to the run.

When maestro dispatches the validator — once, only after
implementation has returned and maestro's own integration review
(maestro itself runs no checks and plans none ahead: discovering the
applicable checks is the validator's bounded read-only job) — it
hands it the original scope and acceptance criteria, the changed
files, the implementation's reported evidence, and the known
restrictions and policies, the applicable repository coding policies
discovery surfaced to the builder before implementation included.
The validator derives the exact check list from those criteria plus
a bounded read-only discovery of what the repo itself declares —
agent instructions, Makefile targets and task runners, scripts, CI
configuration, rules, and the exceptions those rules state —
read-only leads, never authority to run anything: it assumes no
`make changed`-style umbrella, `make lint`, or `make test` exists or
covers everything, includes the opt-in checks the criteria or
policies reach beyond the default umbrella, separates coverage from
availability (configured, partial, not located, or blocked), and
preserves the repo's mandated entry points wherever they are
effective — an absent or conflicting wrapper is reported for the
user's decision, never bypassed. Where no checks are provisioned it
invents none: the uncovered criteria stay unverified, and
provisioning missing validation is a separately scoped, approved
builder task, never a validator edit. It proposes the entire exact
list for the user's one approval, runs only the approved checks and
only where the project's effective rules allow — list approval is
not shell authorization; each shell call still requires the per-call
approval the runtime or the effective instructions demand — and
reports per-check pass/fail/not-checked verdicts (a check that is a
human judgment: supported, uncertain, or not-tested) with functional
traceability to maestro, which owns the fixes — never a readiness
claim, and a finding is attributed to the change only with evidence,
otherwise undetermined, known debt cutting neither way. It makes no
edits, and there is no declaration schema or runner;
`roles/validator.md` carries the v1 contract. Where an operator
reserves validation for the user, the validator proposes the exact
commands and interprets user-provided results only.

Outside that flow, the researcher is a separate, independent
interactive research principal the user invokes directly (for example
`claude --agent researcher`). It accepts a broad or specific
question, proposes a short research plan, investigates by source
type with its three research skills (none assumes web access, none
invents links), returns verifiable citations with explicit limits,
and iterates with the user. A substantive investigation, once the
user closes it, produces a research paper: the destination is asked
for before research starts (`docs/research/<topic>.md` is the
suggested default), an interim draft — a uniquely named temporary
file outside the project, created before the first research pass
and updated after every pass — is covered by the user's standing
pre-approval of the draft workflow, while the run's own runtime
permission prompts are still obeyed normally; the draft is kept and
its path reported; approval is still asked before the final write;
an existing destination file is never overwritten (the first free
`-v1`, `-v2`, … suffixed name is used instead); and the finished
paper is delivered in full in the chat together with its saved path.
The researcher never edits source, delegates, or runs validation;
`roles/researcher.md` carries the paper workflow's full rules.

None of this is a runtime mechanism: `orchestra validate` checks each
role's frontmatter (name, tier, capabilities, skill references) — it
does not sequence roles, hand off a task between them, or select and
attach a skill automatically. Stack-specific skill routing in
particular remains an instruction for maestro to follow, never an
automatic injection. Design rationale and cross-referenced detail
are in [design/composition-model.md](design/composition-model.md)
§1–§2.

### The installers, bounded honestly

Both installers are opt-in and global-only; each composes the fixed
eight roles and fourteen starter skills into one harness's own
user-level configuration. The exact role/skill/permission mapping,
conflict and warning semantics, prompts, backups, and rollback
safety models are documented in
[opencode-global-install.md](opencode-global-install.md) and
[claude-code-global-install.md](claude-code-global-install.md), with
CLI contract pages under [cli/features/](cli/features/index.md).
The installers' own tests check that generated files decode to the
intended structures and that write/rollback behaviors are bounded;
the tests do not run OpenCode or Claude Code themselves, so neither
installer claims observed runtime enforcement. Under both
integrations validation follows the composed roles' own
instructions: only the validator executes checks, and only where the
run's effective rules allow — no other composed agent executes
Bazel, Gazelle, format, lint, tests, or any wrapper that invokes
them.

## The starter-skill catalog

This kit ships fourteen starter skills. One — context-task — is
mandatory in every install; the rest are selected per installation
by the `--skills` flag or the guided menu's prompt, and the
installers copy only the selection, `references/` subdirectories
included. One fail-closed rule resolves a run: an explicit choice
always wins and is the only thing ever recorded under the harness
root's `.orchestra/skills-selection.json`; without one the saved
selection applies; with neither, the legacy default selects the
whole current catalog. A saved selection never gains a skill the
catalog added after it was recorded — adding one takes an explicit
rerun naming it. The generated agents' skill grants and
preloads narrow to the selection. A saved selection naming a starter
skill retired from the catalog is the same refusal — no automatic
migration exists; the recovery is an install rerun with an explicit
`--skills` value, parsed before the saved state is read. The
user-facing contract is
[cli/features/install.md](cli/features/install.md);
`internal/skillselection` owns the catalog, the state file, and
the role-body composition.

Role bodies may carry whole-line bound markers around prose that
exists only for a selectable skill. The markers are optional: a
body without them composes unchanged, and under a full selection
the composed output is byte-identical to the unmarked body —
anything malformed fails the install instead of being misread
(`internal/skillselection/compose.go` owns the parser). The
marker prose is still being authored into the roles; its details
stay with that work.

The fourteen:

- **context-task** — assembles a bounded navigational brief for
  tasks requiring project-specific guidance; it is the single
  initial brief skill: no other skill is ever part of the brief.
- **commit-pr** — the kit-authored, task-scoped Git and pull-request
  workflow skill, granted to the maestro alone (OpenCode allowlist;
  Claude preload) and applied only on the user's explicit request —
  never speculatively, never as a default finishing step, and with
  authorization scoped to exactly that one task, never a later task,
  session, or subagent call. Its steps span the task: the branch may
  be created from an agreed base before implementation begins, while
  the commit follows review and push and pull request follow
  completion. It routes an execution flow rather than producing a
  document, and grants nothing technical — each Git/PR shell call
  runs under the run's effective rules (under OpenCode the
  installer composes a narrow, static Git/PR allowlist over the
  maestro's ask-based shell — a convenience, never task enforcement
  and never a promise the host skips a prompt; under Claude Code the
  installer writes no permission rule, so calls follow the session's
  existing settings; a conflict is reported, never bypassed).
  Validation is never
  this flow's: it never executes tests, lint, format, or any
  validation — it proposes the exact commands and interprets
  user-provided results only. The operator-facing runbook is
  [commit-pr-runbook.md](commit-pr-runbook.md) (em português).
- **web-research**, **docs-research**, **papers-research** — the
  researcher's three source-type research methods, preloaded for the
  researcher alone under Claude Code and carried in its OpenCode
  allowlist.
- **react**, **python**, **go** — stack-specific implementation
  guidance, granted only when maestro's reconciled task spec assigns
  the matching profile and the skill is actually granted to the run;
  under Claude Code they are preloaded for no one.
- **project-docs** — the user-supplied OKF documentation skill
  (README, architecture, data model, conventions, ubiquitous
  language, evals, ADRs, specs, decision log). It is granted to no
  role and never preloaded: both installers copy it — `references/`
  subdirectory included — as an opt-in starter skill the user
  invokes by name in a session, and a kit role that references it
  fails both installs loudly. Its own text suggests running project
  evals and an OKF validator; those are checks — the validator's
  approval-gated list or the user's own run, never the session that
  invoked the skill.
- **project-init** — the kit-authored target-repository setup skill:
  it prepares a new or existing repository to work with Orchestra's
  installed agents — confirming the root (inside the checkout), the
  stack, and the harness; discovering the repo's own declared
  commands read-only, distinguishing instruction files found from
  instructions the host actually loaded; and, after a human
  checkpoint approves the exact file plan, writing the minimal
  local instructions (purpose, stack, working paths, declared
  commands, conventions, acceptance criteria, boundaries) while
  preserving existing instruction files and never scaffolding the
  app, running checks, installing anything, or touching git.
  Optional evals and runbooks are proposed only on request — no
  guarantee every repo gets executable tests — and project-docs
  conventions are reused only when that skill is actually
  granted/loaded for the session, else this skill stops to report
  the dependency or proposes an approved minimal role-only
  fallback. Its grant story differs per host: under OpenCode the
  maestro alone is granted it, and only when the skill selection
  includes it — a permission in the generated maestro allowlist,
  never preloaded, applied only on the user's request in a
  session; under Claude Code it is distributed like project-docs,
  with no grant and no preload for any role. On both hosts
  nothing executes it automatically: the user invokes it by name
  in a session, an invocation that works only where the
  session's effective rules actually permit it, and a kit role
  that references it in its frontmatter fails both installs
  loudly.
- **no-ai-slop** — an upstream writing skill, not authored with the
  kit; it edits drafts into sharper, more human prose or flags
  AI-slop patterns without rewriting, and it backs the builder alone,
  for the writing tasks a reconciled task spec names — a permission
  grant, never an automatic invocation. Under OpenCode it sits in the
  builder's skill allowlist beside the stack skills; under Claude
  Code nothing preloads it and no frontmatter grants it — the
  builder's tools line carries the skill-invocation tool as an
  availability bound, bounded behaviorally by its generated file to
  that same task-gated use. Every other role grants it not at all,
  and it is never preloaded for anyone; a kit role other than the
  builder that references it fails the install (under OpenCode the
  builder's reference matches its own allowlist and installs cleanly;
  under Claude Code every role fails, the builder included, because
  frontmatter grants nothing there and its use runs through the
  skill-invocation tool alone).
- **security-api**, **security-web**, **security-mcp** — security
  checks for endpoints, browser code, and MCP servers; not stack
  skills, so they apply under any profile. maestro grants the ones a
  task touches to the builder, and to the sentinel for its read-only
  review before a pull request — under OpenCode in the builder's and
  the sentinel's skill allowlists, under Claude Code with no
  frontmatter grant or preload, invoked by name only where the
  session's own rules actually permit it.

## Implementation status

Implemented today: validate-only kit tooling (`internal/kit`), the
eight roles, the fourteen skills above, full neutral schema
documentation ([schemas/README.md](../schemas/README.md)), and the
`orchestra` CLI in source
([`cmd/agentsync`](../cmd/agentsync/main.go)): `validate`, the
opt-in `install opencode` / `install claude`, the OpenCode-only
`models`, the separate opt-in `plugin install
opencode-subagent-sidebar`, the opt-in `interactive` menu (the same
handler cores behind huh terminal prompts, pinned by go.mod at
`charm.land/huh/v2 v2.0.3`), the opt-in `uninstall opencode` /
`uninstall claude` / `uninstall cli` (manifest-recorded agents and
the managed command link are moved into backups, never deleted), the
anonymous public-HTTPS-only `update`, and `version` (which reports
`dev` until a release build injects the real version). So are the
two opt-in, global-only installers and the repository's two GitHub
Actions workflows: `pr-checker.yml` (the PR CI described above) and
`orchestra-release.yml` (packaging and upload only, described
below). The `interactive` menu and the `uninstall` commands are the
newest surfaces — implemented in the current source, with no claim
that any particular released tarball carries them.

Not implemented, and **proposed design plans only — nothing here is
a commitment, and nothing is promised for any date**: a general,
cross-harness Phase 2 generator (producing harness-native config for
harnesses other than OpenCode and Claude Code, behind a documented
schema version check); hook execution, including `blocking`
semantics and any hooks at all; and scoping `make changed` to
changed files. Design rationale for these proposals — composition,
proposed adapters, and open decisions — is in
[docs/design/](design/index.md); those documents are documentation
only, loaded by nothing.

The release pipeline itself is implemented and described below; this
document asserts nothing about which tags are published today. The
manual download steps a user without Go follows are in
[docs/install.md](install.md#manual-install-release-tarball); the
README carries only the bootstrap one-liner.

## Packaging a release bundle locally

[`scripts/package_orchestra.sh`](../scripts/package_orchestra.sh)
assembles the release layout — an `orchestra` executable (built
from `./cmd/agentsync`) sitting next to a `kit/` directory, so the
bundle is self-contained. Read the script's own header and `--help`
output before running it: the script is the authoritative statement
of its contract. In outline:

- **Development packaging** — a dirty git tree is allowed (and
  warned about); `--version` defaults to `dev` and `--targets`
  defaults to the host pair:

  ```sh
  bash scripts/package_orchestra.sh --dev
  bash scripts/package_orchestra.sh --dev --version scratch-1 --targets local
  ```

- **Release packaging** — a **clean git tree is required**: any
  modified or untracked file aborts the run *before anything is
  written*; `--version` and `--targets` are required, and release
  binaries are additionally stripped over `-trimpath`:

  ```sh
  bash scripts/package_orchestra.sh --release --version vX.Y.Z --targets all
  ```

  `--targets all` expands to the four cross pairs — darwin/amd64,
  darwin/arm64, linux/amd64, linux/arm64.

- **Outputs**, under `--out` (default `dist/`, which `.gitignore`
  excludes): `dist/staging/orchestra-<version>-<goos>-<goarch>/`
  holding the binary, its `kit/` (`agentsync.yaml`,
  `AGENTS.base.md`, `hooks.yaml`, `LICENSE`, `roles/*.md` at depth 1,
  the whole `skills/` tree, and the plugin file), and the bundle's
  internal `SHA256SUMS` (checksums of every packaged file); plus
  one `orchestra-<version>-<goos>-<goarch>.tar.gz` per target and
  the aggregate `orchestra-<version>-<SHA256SUMS>` of every tarball.

- **The script only assembles.** It never publishes, never
  installs, never edits `PATH`; it contains no `rm` and never
  deletes or overwrites an output — a pre-existing staging
  directory, tarball, or checksum file aborts the run with the
  exact path. It refuses symlinked sources and secret-looking
  filenames under `roles/` or `skills/`, charset-validates
  `--version`, and runs no network command, no `bazel`, no `make`,
  and no formatter/linter/tests. It needs a working Go toolchain,
  and a Go build may fetch the module's dependencies over the
  network.

It runs in exactly two ways: when you type it yourself (local
development), or when the release workflow invokes it in `--release`
mode with `--targets all` after a human publishes a GitHub Release.

## Publishing a release

Publishing is a human act, not a script: the repository has a single
maintainer, João Victor Mazagão (@jvmazagao), and tags and Releases
are that person's manual acts in the GitHub UI.

1. **Publish the Release on github.com** — Releases → "Draft a new
   release", where the version tag can also be created. The tag
   must be a version tag, `v1.2.3`-style: "v" followed by a digit,
   then only letters, digits, `.`, `_`, `-`, `+`, at most 64
   characters. Point the tag at a commit that contains the release
   workflow and the packaging script — typically the tip of the
   merged default branch — and publish the Release only after the
   workflow change is merged. A stale tag — one pointing at a
   commit from before the workflow and script existed — makes the
   run fail closed rather than silently building the wrong code.
2. **The workflow does the rest, and only that.**
   [`orchestra-release.yml`](../.github/workflows/orchestra-release.yml)
   triggers **only** on the GitHub "Release published" event — never
   on a pull request, never on a branch push or schedule, and never
   on a pushed tag: a bare version-tag push builds nothing, creates
   nothing, and attaches nothing. Per published Release it: gates
   the tag charset; checks out exactly that tag (failing closed if
   it does not exist on the remote); verifies HEAD is the tagged
   commit and that the commit contains the packaging script; sets
   up the Go version pinned by go.mod; runs the packaging script
   `--release --version <tag> --targets all`; verifies the five
   files exist; and uploads **exactly** those five — the four
   platform tarballs and `SHA256SUMS` — to that same, already
   published Release (never a glob, never `--clobber`).
3. **Nothing is ever overwritten.** The workflow never creates,
   deletes, or overwrites a Release or an asset: a Release that
   already holds any asset — including one uploaded by hand —
   fails the run instead, and no existing asset is ever replaced.
   The workflow never creates a Release and never pushes a tag.
4. **The release workflow runs no validation** — no vet, no tests,
   no gofmt, no Make target. The checks behind a published Release
   belong to the person publishing it; CI validation is the
   separate `pr-checker.yml`.
5. **Prereleases.** The workflow builds any published Release with
   a version tag, including one marked prerelease. `orchestra
   update` installs **stable** releases only — drafts and
   prereleases are refused, and GitHub's `releases/latest` endpoint
   serves stable releases only — so a prerelease is downloadable
   from the Releases page but not self-updatable. No guarantee is
   made either way about prerelease usage.

## The update command's contract

`orchestra update` is implemented directly in Go
([`cmd/agentsync`](../cmd/agentsync/main.go) plus
`internal/orchestraupdate`), with no shell script involved. It
takes exactly one optional flag, `--verbose` — the quiet default
prints a short summary plus the notes that need attention, and the
flag adds the progress phases and the full detail lines — and still
no version pin, no `--dry-run`, no `--kit`; it never resolves a kit
source, and works from a public checkout via
`go run ./cmd/agentsync update [--verbose]`. Exit codes: `0`
success (including already up to date), `1` any failure or safety
refusal, `2` usage error.

- **Anonymous, public HTTPS only.** One GitHub API call
  (`releases/latest` — draft and prerelease releases are refused,
  and the tag must be `v1.2.3`-style), then exactly two release
  assets: the platform tarball and the release `SHA256SUMS`. No
  `gh`, no tokens, no authentication, ever. Every URL and every
  redirect hop stays HTTPS on an allowlisted GitHub host
  (`api.github.com` for the API; `github.com`,
  `objects.githubusercontent.com`, and
  `release-assets.githubusercontent.com` for assets), and every
  response is size- and time-bounded.
- **Verification.** The tarball is verified against its
  same-release `SHA256SUMS` entry — same-release integrity, not a
  signature: a compromised release publisher is not covered.
  Extraction uses the Go standard library only (symlinks,
  hardlinks, special entries, traversal paths, duplicates, and
  oversize entries are all refused), every extracted file is
  verified against the bundle's own internal `SHA256SUMS`, and the
  extracted kit must pass validation. The downloaded binary is
  never executed.
- **Managed layout.** The bundle is published to
  `~/opt/orchestra-<tag>-<goos>-<goarch>/` with an exclusive
  reserve — anything already at the path is refused, never
  overwritten. The command link `~/.local/bin/orchestra` is
  created when absent (a raced-in occupant is refused), and a
  recognized orchestra-managed link — an absolute target directly
  under `~/opt`, inside an `orchestra-<tag>-<goos>-<goarch>/`
  bundle for the same platform — is switched by an atomic rename
  rechecked immediately before and verified immediately after. The
  swap is best-effort, never claimed race-free. Unknown files,
  unrecognized symlinks, a damaged prior bundle behind a
  recognized link (refused before any network call or write, for
  every release), and a different `orchestra` earlier on `PATH`
  are refused untouched.
- **The previous bundle is kept, never deleted.** The updater never
  verifies old bundle contents and offers no deletion command —
  once the new link is confirmed working, inspect the old directory
  yourself and remove it yourself if you no longer want it. No
  shell configuration file is ever edited; when `~/.local/bin` is
  missing from `PATH` the export line is printed for the user to
  add themselves.
- **Prerequisites.** The command requires the public repository and
  a published stable Release carrying the four platform bundles and
  their checksums; until one exists it fails clearly, naming the
  anonymous-only design (a private repository, a missing release,
  or an auth failure is a clear error suggesting bootstrap or a
  manual download from the Releases page). Older release binaries
  without the command do not self-update.

The user-facing page is
[cli/features/update.md](cli/features/update.md).

## Maintenance model

The repository has one maintainer, João Victor Mazagão
(@jvmazagao): tags, Releases, and the checks behind any published
Release are that person's manual acts. The two GitHub Actions
workflows are the repository's only automations, deliberately
distinct — PR validation (`pr-checker.yml`, which never merges,
pushes, or releases) and release packaging (`orchestra-release.yml`,
which runs no validation).

Documentation is subordinate to code:
[design/source-of-truth.md](design/source-of-truth.md) maps each
fact to its authoritative file, and this guide cites it. The
documentation bundles under [docs/design/](design/index.md),
[docs/cli/](cli/features/index.md), and this file are documentation
only — nothing loads, parses, validates, or auto-syncs them, and no
claim here overrides the source it describes.

## License notes for contributors

The root [LICENSE](../LICENSE) (MIT, Copyright (c) 2026 João Victor
Mazagão) covers the repository's authored material: the CLI
(`cmd/agentsync`, `internal/`), the kit (`AGENTS.base.md`,
`agentsync.yaml`, `hooks.yaml`, `roles/`, `schemas/`), the
kit-authored skills, the plugin, the scripts, and the documentation.
One category is **not** relicensed under it and keeps its own
authoritative LICENSE file:

- `skills/no-ai-slop/` — an upstream skill with its own MIT
  LICENSE (Copyright (c) 2026 Peter Yang).

Packaging preserves this: `scripts/package_orchestra.sh` copies the
root LICENSE to `kit/LICENSE` (preflight requires it, and it is
checksummed like every packaged file), and each skill subtree's own
LICENSE rides along unchanged under `kit/skills/`. Do not add
material to those subtrees under different terms. The user-facing
statement is the
[README license section](../README.md#license).
