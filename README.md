# agent-kit

A neutral, harness-agnostic kit for tiered agent orchestration. The kit
defines roles, skills, hooks, and an explicit tier-to-tool mapping in plain
YAML/markdown, plus a `validate` command that checks all of it, and
opt-in, global-only installers for OpenCode V2 and Claude Code. See
[Limits](#limits), [Installing into OpenCode](#installing-into-opencode-opt-in),
and [Installing into Claude Code](#installing-into-claude-code-opt-in).

## Layout

```
agent-kit/
├── AGENTS.base.md        # neutral base instructions for every agent
├── agentsync.yaml        # tier ↔ tool mapping + target declarations
├── hooks.yaml            # neutral hook list ([]; validation only)
├── LICENSE               # MIT License for the whole repository
├── roles/                # one <name>.md per role (frontmatter + body)
│   ├── maestro.md        # orchestrates work, reconciles ownership/profile, owns verification
│   ├── ranger.md         # read-only discovery; produces the impact tree
│   ├── designer.md       # plans and reviews UI/UX (no edit capability)
│   ├── builder.md        # implements on maestro-confirmed ownership/profile/skills
│   ├── scout.md          # optional read-only research on a named uncertainty (maestro-triggered)
│   ├── validator.md      # one-shot post-implementation verification (maestro-triggered)
│   └── researcher.md     # independent interactive research principal (user-invoked)
├── skills/               # optional skills/<name>/SKILL.md
│   ├── README.md
│   ├── context-task/SKILL.md      # assembles navigational brief at task start
│   ├── commit-pr/SKILL.md         # task-scoped Git branch/commit/PR workflow (kit-authored; maestro-only, spans the task)
│   ├── competitive-brief/SKILL.md      # product-management skill (upstream; maestro-only)
│   ├── metrics-review/SKILL.md         # product-management skill (upstream; maestro-only)
│   ├── product-brainstorming/SKILL.md  # product-management skill (upstream; maestro-only)
│   ├── roadmap-update/SKILL.md         # product-management skill (upstream; maestro-only)
│   ├── sprint-planning/SKILL.md        # product-management skill (upstream; maestro-only)
│   ├── stakeholder-update/SKILL.md     # product-management skill (upstream; maestro-only)
│   ├── synthesize-research/SKILL.md    # product-management skill (upstream; maestro-only)
│   ├── write-spec/SKILL.md             # product-management skill (upstream; maestro-only)
│   ├── web-research/SKILL.md      # live-web investigation method (researcher's)
│   ├── docs-research/SKILL.md     # official-documentation investigation method (researcher's)
│   ├── papers-research/SKILL.md   # academic-literature investigation method (researcher's)
│   ├── react/SKILL.md            # React/frontend implementation guidance
│   ├── python/SKILL.md           # Python/backend implementation guidance
│   ├── go/SKILL.md               # Go/backend implementation guidance
│   ├── project-docs/SKILL.md     # user-supplied OKF docs skill (opt-in, granted to no role)
│   └── no-ai-slop/SKILL.md      # upstream writing skill (builder's per-task opt-in, prose only)
├── schemas/README.md     # full neutral schema reference
├── cmd/agentsync/        # source of the `orchestra` CLI (validate, opt-in OpenCode install/models, opt-in Claude Code install, opt-in plugin install, the anonymous public-only update, version)
├── internal/kit/         # loading + validation logic and tests
├── internal/opencodeinstall/  # OpenCode V2 global installer and model-update logic
├── internal/claudeinstall/    # Claude Code user-level installer
├── internal/orchestraupdate/  # anonymous, public-HTTPS-only `orchestra update` self-updater
├── scripts/              # user-invoked helper scripts (local orchestra packaging; the omo-slim purge runbook) — the release workflow invokes the packaging script only when a GitHub Release with a version tag is published
├── .github/workflows/    # the two GitHub Actions workflows: pr-checker.yml (pull-request CI: make changed + orchestra validate on the PR merge ref) and orchestra-release.yml (packages a published Release; runs no validation)
├── Makefile              # fmt / lint / test / changed
└── go.mod                # Go 1.22+, stdlib + gopkg.in/yaml.v3 only
```

## Quick start

Requirements: Go 1.22+ and `make`.

```sh
make changed                 # full verification: fmt-check + vet + test (default target)
make fmt                     # format Go sources (writes)
make lint                    # go vet ./...
make test                    # go test ./...
```

These targets are the repository's local checks, and you run them
yourself, by hand: the operator boundary in `CLAUDE.md` reserves every
validation run for the user, and no agent ever runs them, or any
wrapper that invokes them. The same checks now also run in CI, on
pull requests only: `.github/workflows/pr-checker.yml` — the one
user-approved CI exception — triggers on every pull request (opened,
pushed to, reopened, or promoted from draft to ready for review),
checks out GitHub's merge ref for that PR with `contents:read` only
and no persisted credentials, then runs exactly `make changed` and
`go run ./cmd/agentsync validate`, nothing else: no merge, no push,
no release, no scripts. That is a machine executor on GitHub
Actions, not an agent permission — agents in every session still
never run validation, and never run that workflow, a Make target, or
any script as a proxy for it.

The CLI is `orchestra` (source: `cmd/agentsync`). Its distribution
is GitHub Releases: a published Release carries the packaged
platform tarballs and their `SHA256SUMS` on the repository's
Releases page — downloadable `orchestra` binaries, never a `go
install` artifact (the module is not qualified for `go install`).
Installing one is opt-in. The bootstrap flow, from a clone of the
public repository (Go 1.22+):

```sh
git clone https://github.com/jvmazagao/orchestra
cd orchestra
go run ./cmd/agentsync update
```

`orchestra update` is the anonymous, public-HTTPS-only
installer/updater: it installs the latest stable (non-draft,
non-prerelease) release of the public repository
`jvmazagao/orchestra` through GitHub's `releases/latest` endpoint —
and the same command later updates an installed `orchestra` itself;
its full contract is documented with the release workflow below.
The flow requires the public repository and a published stable
Release with the four platform bundles and their checksums; older
release binaries without the `update` command do not self-update —
obtain a current binary through this flow or a manual download.
Downloading and extracting a tarball yourself remains the fully
manual alternative.
The **source form**, run from a kit checkout, remains the other
runnable form:

```sh
go run ./cmd/agentsync validate            # validate the kit in the current directory
go run ./cmd/agentsync validate --kit /path/to/kit

go run ./cmd/agentsync install opencode --global   # opt-in: install into OpenCode V2 global config
go run ./cmd/agentsync models opencode --global    # opt-in: change installed agents' models only
go run ./cmd/agentsync install claude --global     # opt-in: install into Claude Code user-level config
go run ./cmd/agentsync plugin install opencode-subagent-sidebar --global   # opt-in: install the experimental OpenCode sidebar plugin
go run ./cmd/agentsync version                     # prints "orchestra dev"; release builds inject the version at build time
```

After a release bundle is installed — by the bootstrap flow above, a
manual download, or by packaging the CLI locally yourself — and the
executable is on your `PATH` (add `~/.local/bin` to your own shell
startup files, and export it in your current session as well if it is
not there yet — no part of this kit edits any rc file or your
`PATH`), the same commands take their **packaged form** and run from
any current directory:

```sh
orchestra validate                              # validates the packaged kit beside the executable
orchestra validate --kit /path/to/kit

orchestra install opencode --global             # opt-in: install into OpenCode V2 global config
orchestra models opencode --global              # opt-in: change installed agents' models only
orchestra install claude --global               # opt-in: install into Claude Code user-level config
orchestra plugin install opencode-subagent-sidebar --global   # opt-in: install the experimental OpenCode sidebar plugin
orchestra update                                # anonymous public-only self-update to the latest stable release — see below
orchestra version                               # prints the injected version, or dev for a local build
```

The packaged form works because the CLI resolves the kit from its own
location: an `orchestra` executable must sit directly beside the
`kit/` directory it serves — a real, non-symlink `kit/` marked by a
regular `kit/agentsync.yaml`. The repository ships a local, opt-in
packaging script, `scripts/package_orchestra.sh`, for assembling that
layout yourself; read the script's own header and `--help` output
before running it. The script alone never publishes, never installs,
and never edits `PATH`. The repository has exactly two GitHub Actions
automations, deliberately distinct: the pull-request CI described
above, `pr-checker.yml` — validation only, which never merges, never
pushes, and never releases — and the release workflow,
`.github/workflows/orchestra-release.yml`, which triggers on the
GitHub **Release published** event — not on a pushed tag — and runs
no validation: packaging and upload only, with the checks behind a
Release belonging to the person publishing it. Publishing a Release
on github.com (Releases → "Draft a new release", where the version
tag can also be created) is the one deliberate human act that starts
the release workflow; pushing a version tag alone (a name like
`v1.2.3` — `v` plus a digit) builds nothing, creates nothing, and
attaches nothing. When you publish that Release, point
its tag at a commit that contains the workflow and the packaging
script — typically the tip of the merged default branch — so publish
it only after the workflow change is merged; a stale tag — one
pointing at a commit from before the workflow and script existed —
makes the run fail closed rather than silently build the wrong code.
The workflow then checks out exactly that tag, runs the same script
in `--release` mode for all four targets (darwin/amd64,
darwin/arm64, linux/amd64, linux/arm64), and uploads the resulting
four tarballs and their `SHA256SUMS` to that same, already-published
Release. The workflow never creates a Release and never overwrites
one: a Release that already holds any asset — including one uploaded
by hand — fails the run instead, and no existing asset is ever
replaced. Every Release is published with its packaged tarballs
and `SHA256SUMS`. Installing a release is opt-in through the
bootstrap flow above — from a clone of the public repository, run
`go run ./cmd/agentsync update`, which installs the latest stable
release and later updates an installed `orchestra` itself — or
through a manual download; nothing installs automatically, and there
is no `curl | sh` bootstrap to run either way.

Downloading a tarball yourself is the fully manual alternative for a
user without Go: take your platform's bundle — darwin/amd64,
darwin/arm64, linux/amd64, or linux/arm64 — and the same Release's
`SHA256SUMS` from the repository's Releases page, verify the
tarball against the strict `<sha256>  <name>` entry (`shasum -a 256
<tarball>` on macOS, `sha256sum <tarball>` on Linux), and extract
it: the tarball root is `orchestra-<tag>-<os>-<arch>/` holding the
`orchestra` binary, its `kit/`, and the bundle's own `SHA256SUMS`.
Keep the executable directly beside the `kit/` directory it serves
— the binary resolves its own real path and requires a real,
non-symlink `kit/` marked by a regular `kit/agentsync.yaml` —
wherever you keep the bundle; `~/opt/orchestra-<tag>-<os>-<arch>/`
is the layout the update command manages, with
`~/.local/bin/orchestra` as its default command path, so
`orchestra validate` runs from any directory. Put the command on
your `PATH` yourself — `orchestra update` never edits any rc file
or your `PATH`; when `~/.local/bin` is not on your `PATH` it
prints the export line for you to add yourself: add `~/.local/bin`
to your own shell startup files so future shells pick it up, and
run the export in your current session as well if it is missing
there:

```sh
export PATH="$HOME/.local/bin:$PATH"
```

Packaging the CLI locally yourself (`scripts/package_orchestra.sh`)
is the local-build alternative: it needs a working Go toolchain and
the module's dependencies available on your machine (a Go build may
fetch those over the network), and it does not depend on a
published Release.

The `orchestra update` command — implemented directly in Go
(`cmd/agentsync` plus `internal/orchestraupdate`), no shell script
involved — installs the latest STABLE release of the public
repository `jvmazagao/orchestra` over anonymous, public HTTPS only:
one GitHub API call (`releases/latest` — draft and prerelease
releases are refused, and the tag must be `v1.2.3`-style), then
exactly the two release assets, the platform tarball and the release
`SHA256SUMS`; no gh, no tokens, no authentication, ever. Every URL
and every redirect hop stays HTTPS on an allowlisted GitHub host,
and every response is size- and time-bounded. The tarball is
verified against its same-release `SHA256SUMS` entry — same-release
integrity, not a signature: a compromised release publisher is not
covered — every extracted file against the bundle's own internal
`SHA256SUMS`, the extracted kit must pass validation, and the
downloaded binary is never executed. It publishes under
`~/opt/orchestra-<tag>-<os>-<arch>/` with an exclusive reserve —
anything already at the path is refused, never overwritten — creates
`~/.local/bin/orchestra` when absent, and switches a recognized
orchestra-managed link to a prior bundle of the same platform with
an atomic rename rechecked immediately before and verified
immediately after — the swap is best-effort, never claimed
race-free; unknown files, unrecognized symlinks, a damaged prior
bundle behind a recognized link (refused before any network call or
write, for every release), and a different `orchestra` earlier on
`PATH` are refused untouched, and the previous bundle is kept,
never deleted: the updater never verifies old bundle contents and
offers no deletion command — once the new link is confirmed
working, inspect the old directory yourself and remove it yourself
if you no longer want it. The command requires the public
repository and a published stable Release carrying the four
platform bundles and their checksums; until one exists it fails
clearly, naming the anonymous-only design. Older release binaries
without the command do not self-update: install a current binary
through the bootstrap flow or a manual download, after which
`orchestra update` is the update path.

`orchestra validate` exit codes: `0` valid, `1` invalid (all problems
listed on stderr), `2` usage error — including when no kit source can
be resolved: an unusable `--kit` path, an invalid packaged kit beside
the executable, or no packaged kit with a current directory that is
not a kit root.

Kit source resolution, shared by every command and failing closed at
every step:

1. An explicit `--kit path` always wins and never falls back: it
   must name an existing directory.
2. Without `--kit`, the packaged kit wins first: a real `kit/`
   directory directly next to the `orchestra` executable's real
   path (symlinks resolved), marked by a regular
   `kit/agentsync.yaml`. A `kit/` that exists but is not a valid
   packaged kit — a symlink, a non-directory, or a missing or
   non-regular marker — fails closed with a repair hint instead of
   silently switching sources.
3. With no adjacent packaged kit, the current directory is used only
   when it is itself a kit root (a regular `agentsync.yaml`) — the
   source form above works exactly this way, run from a kit
   checkout.
4. Anything else is a clear error naming `--kit <path>`; no upward,
   home, or registry search is ever performed.

`orchestra install opencode --global` and `orchestra models opencode
--global` are a separate, opt-in, global-only surface: they compose this
kit's fixed roles and starter skills into OpenCode V2's global
configuration (`~/.config/opencode`), or change only the model of
already-installed agents. Both are interactive (they prompt for a model
choice per agent via `opencode models`), never touch project-level
configuration, and support `--dry-run` — a full interactive preview
that prompts exactly like a real run and writes nothing; run it first.
See [Installing into OpenCode](#installing-into-opencode-opt-in).

`orchestra install claude --global` is the same kind of opt-in,
global-only surface for Claude Code: it composes the fixed roles and
starter skills into Claude Code's user-level configuration
(`~/.claude/agents` and `~/.claude/skills`), never reads or writes
`~/.claude/settings.json`, configures no permission mode and no default
agent, and is non-interactive — every generated agent carries Claude
Code's documented `model: inherit`, and the documented `skills`
frontmatter field preloads actual per-agent grants: `context-task`,
the eight product-management skills (`competitive-brief`,
`metrics-review`, `product-brainstorming`, `roadmap-update`,
`sprint-planning`, `stakeholder-update`, `synthesize-research`,
`write-spec`), and `commit-pr` for maestro, and the three research skills (`web-research`,
`docs-research`, `papers-research`) for the researcher, an
independent research principal invoked directly (for example
`claude --agent researcher`) rather than a maestro child; scout, the
maestro-triggered research subagent, and the researcher are both
generated with no shell tool. The validator — maestro's one-shot
post-implementation verification subagent — is generated with
`Read, Grep, Glob, Bash` and no preloaded skills; its `Bash` is a
coarse availability bound, and the operator rule for this
integration still reserves all validation for the user (in agent-kit
it proposes the exact commands and interprets user-provided results
only).
Against existing user-level state it is best-effort by explicit user
choice: a safe, cleanly identified collision is backed up (an agent
file renamed to a unique non-`.md` sibling; a whole skill tree
renamed to a unique slot under `~/.claude/.agentsync-backups/skills/`,
outside every discovery surface) and replaced, an unsafe or ambiguous
one is skipped and left untouched, and a run with skips reports
PARTIAL / INCOMPLETE while still exiting 0 — while an invalid kit and
any failure during the writes stay hard failures. `--dry-run` prints
the full plan, writes nothing, and announces whether a real run over
that state would be PARTIAL — run it first. See
[Installing into Claude Code](#installing-into-claude-code-opt-in).

`orchestra plugin install opencode-subagent-sidebar --global` is a
separate, opt-in command that installs exactly one file — the kit's
experimental `plugins/opencode-subagent-sidebar/tui.tsx`, an OpenCode TUI
subagent sidebar panel — into the OpenCode global plugins directory. It is
not part of `install opencode`, prompts for no model, never reads or
rewrites the global config file, never touches project configuration,
and supports `--dry-run` (it prints the full plan and writes nothing).
An existing identical file is a true no-op; a different one is replaced
only after a unique timestamped backup. The plugin itself is an
experimental snapshot, not a live status view. See
[docs/opencode-subagent-sidebar.md](docs/opencode-subagent-sidebar.md).

## Validation semantics (exact)

The rules below are the complete set enforced by `orchestra validate`. Full
field-by-field schemas are in [schemas/README.md](schemas/README.md).

That command runs in exactly two places: by you, locally, from a kit
checkout or a packaged bundle; and in the repository's pull-request CI
(`pr-checker.yml`, described in [Quick start](#quick-start)), against
each PR's merge result. No agent ever runs it, and the release
workflow runs nothing like it — the release pipeline packages and
uploads; it does not check.

**Tier vocabulary change (breaking):** the canonical top tier is `maestro`,
renamed from `orchestrator` (the shipped role is now `roles/maestro.md`).
`orchestrator` is rejected everywhere a tier is validated: a role's
`model_tier`, a tool's `tiers` list, and a target's tier keys.

**agentsync.yaml**

- `version` required, must be `1`.
- `tools` mapping required: keys must be a subset of
  `read` / `search` / `shell` / `edit` / `web`; each tool lists a non-empty,
  duplicate-free set of tiers from `maestro` / `fast` / `strong`.
- Targets: names must be kebab-case; tier keys must be canonical tiers. An
  **enabled** target tier requires a non-empty model that is not a
  placeholder, and a tier granted by at least one tool in the mapping.
- Unknown YAML fields are rejected (strict decoding).

**roles/&lt;name&gt;.md**

- Frontmatter required; `name` kebab-case and matching the file name;
  `description` required; `model_tier` from the enumerated tiers;
  `capabilities` non-empty, duplicate-free, subset of the five canonical
  tools; `skills` entries kebab-case and existing under
  `skills/<name>/SKILL.md`.
- A kit needs `AGENTS.base.md` (non-empty) and at least one role. This kit
  ships seven roles: `roles/maestro.md` (orchestration, reconciliation,
  verification), `roles/ranger.md` (read-only discovery), `roles/designer.md`
  (UI/UX planning and review, no `edit`), `roles/builder.md`
  (implementation on maestro-confirmed ownership), `roles/scout.md`
  (optional read-only internal/external research on a named uncertainty,
  triggered by maestro), `roles/validator.md` (one-shot
  post-implementation verification triggered by maestro once
  implementation has returned: it derives the exact check list from the
  task acceptance spec plus the project's declared checks — read-only
  leads, or bounded discovery where none are declared — proposes the
  entire exact list for the user's one approval, runs only the approved
  checks and only where the project's effective rules allow, and reports
  per-check pass/fail/not-checked verdicts with functional traceability
  to maestro, which owns the fixes; no edits, no declaration schema or
  runner — the v1 contract lives in `roles/validator.md`), and
  `roles/researcher.md` (an independent
  interactive research principal invoked directly by the user, carrying
  the three research skills). All seven are authored, validated role
  instructions; none of this is a runtime orchestration mechanism —
  `orchestra validate`
  checks each role's frontmatter only, and nothing in the kit sequences,
  invokes, or hands work between roles at runtime.

**skills/&lt;name&gt;/SKILL.md** (optional)

- Agent Skills standard fields: `name` kebab-case, matching the directory;
  `description` required; optional `license` and `compatibility` as
  non-empty strings when present, and `metadata` as a non-empty mapping
  when present; unknown fields rejected.

**hooks.yaml** (optional)

- When present, a bare YAML list of hooks; an empty hook list is `[]`. Each
  entry needs `on` from `after_edit` / `before_shell` / `before_finish` /
  `session_start`, a `blocking` boolean, and a `run` that is either one of
  exactly `make fmt` / `make lint` / `make test` / `make changed` or a
  relative, `..`-free, existing script path inside the kit — arbitrary
  shell strings are rejected. This restriction is the kit's user contract:
  all agents and hooks only call Make targets (scripts referenced later
  must themselves call the targets). Unknown fields are rejected; the
  document must be a list, not a mapping.

**Path safety**: every configured path (hook `run` script paths, role
`skills` references) goes through a traversal guard that rejects absolute
paths, empty paths, and `..` segments before joining to the kit root. Make
target commands are matched as exact strings and never resolved as paths.
The check is lexical; symlinks are not resolved.

## Limits

- **The kit itself is validate-only.** `roles/`, `skills/`, `agentsync.yaml`,
  and `hooks.yaml` are schema-checked by `orchestra validate`; nothing in
  `internal/kit` generates, syncs, or executes anything. The OpenCode and
  Claude Code installers described below are separate, narrower surfaces:
  each composes this kit's fixed roles and starter skills into one
  harness's own documented user-level configuration — they are not a
  general cross-harness generator, and no other harness is supported
  today.
- **No tool-specific validity is claimed by `orchestra validate` itself.**
  Validation checks kit-internal consistency only. agent-kit does not know
  any installed harness's model IDs or config formats; `agentsync.yaml`
  `model` values are opaque strings. The shipped `example-target` is
  disabled and its model is an explicitly marked illustrative placeholder —
  not an installed tool configuration. (The OpenCode installer is the one
  exception: it runs the installed harness's own `opencode models` command
  to list real available models before prompting — see
  [Installing into OpenCode](#installing-into-opencode-opt-in).)
- **Hooks are inert.** No hook scripts ship with this kit; hook entries are
  schema-validated only and never executed. `blocking` semantics are
  documented, but hook execution remains unimplemented and unscoped.
- **Starter skills.** This kit ships eighteen starter skills — the
  nine original, **commit-pr**, and eight product-management. The nine
  original:
  **context-task** (assembles a bounded navigational brief for tasks
  requiring project-specific guidance — design systems, tooling,
  documentation), **web-research**, **docs-research**, and
  **papers-research** (source-type research methods for the researcher
  principal — none assumes web access, and none invents links), and
  **react**, **python**, and **go** (stack-specific implementation
  guidance, granted only when maestro's reconciled task spec assigns the
  matching profile and the skill is actually granted to the run), plus
  the user-supplied **project-docs** (an OKF documentation skill —
  README, architecture, data model, conventions, ubiquitous language,
  evals, ADRs, specs, decision log). project-docs is validated by
  `orchestra validate` like every other skill but granted to no role and
  never preloaded: both installers copy it — `references/` subdirectory
  included — as an opt-in starter skill the user invokes by
  name in a session, and a kit role that references it fails the
  install loudly. Its own text suggests running project evals and an
  OKF validator; the operator runs those — validation belongs to the
  user, and no composed agent executes evals or validators.
  **no-ai-slop** — an upstream writing skill, not authored with the
  kit — completes the original nine: it edits drafts into sharper, more human prose
  or flags AI-slop patterns without rewriting, and it backs the
  builder alone. The OpenCode builder's skill allowlist grants it for
  the writing tasks a reconciled task spec names — a permission
  grant, not an automatic invocation: the builder reads the SKILL.md
  itself and applies it only when the spec calls the task a writing
  task, and only to prose. Under Claude Code nothing preloads it and
  no frontmatter grants it — the builder's tools line carries the
  skill-invocation tool as an availability bound, bounded
  behaviorally by its generated file to that same task-gated use.
  Every other role grants it not at all, and it is never preloaded
  for anyone. A kit role that references it fails the install —
  under OpenCode every role but the builder, whose reference
  matches its own allowlist and installs cleanly; under Claude
  every role, the builder included — frontmatter grants nothing
  there, and the builder's use runs through the skill-invocation
  tool alone.
  **commit-pr** — authored with the kit, joining the nine original as
  the tenth — is the per-task Git and pull-request workflow skill,
  applied only on the user's explicit request: never speculatively
  and never as a default finishing step, with authorization scoped to
  exactly that one task — never a later task, session, or subagent
  call. Its steps span the task rather than sitting only at its
  end: the branch may be created from an agreed base before
  implementation begins — the one step that may come early — while
  the commit follows review, and push and pull request follow
  completion. It never mounts the brief: context-task remains the
  single initial brief
  skill — commit-pr is never part of it — and, unlike the
  eight product-management skills, whose outputs are drafts that
  never mutate or message external systems, commit-pr routes an
  execution flow (review, stage, commit, push, PR) rather than
  producing a document. It grants nothing technical: the user's
  explicit request is one authorization for that task's whole Git/PR
  operation, so the flow's covered calls are not each re-asked
  conversationally where the runtime permits them without a fresh
  prompt — a persisted "Allow always" approval the host recognizes,
  or a host allowlist — and no stricter effective rule requires
  approval per call; every prompt the runtime does raise is honored,
  and a task's authorization never converts an "ask" rule into
  "allow". The kit's installer surfaces compose ask-gated shells by
  default, so automatic Git/PR calls still need the host configured
  manually, and only where its precedence actually allows the
  allowlist; a conflict is reported to the user, never bypassed. Validation stays the user's everywhere: the flow
  never executes tests, lint, format, or any validation — it
  proposes the exact commands and interprets user-provided results
  only. It is granted to the maestro alone — carried in maestro's
  skill allowlist under OpenCode, preloaded for maestro under Claude
  Code — and a kit role other than maestro that references it fails
  both installs loudly. The operator-facing runbook for this flow is
  [docs/commit-pr-runbook.md](docs/commit-pr-runbook.md) (em
  português).
  The eight product-management skills — **competitive-brief**,
  **metrics-review**, **product-brainstorming**, **roadmap-update**,
  **sprint-planning**, **stakeholder-update**, **synthesize-research**,
  **write-spec** — are adapted from the upstream
  anthropics/knowledge-work-plugins "product-management" plugin,
  v1.2.0, Apache-2.0, pinned at commit
  f25a35d97b8f776bae5361a19172c4d23b7694d6: each directory carries an
  Apache-2.0 notice in its own LICENSE stating the adaptation
  (frontmatter and provenance added, the upstream connectors link
  replaced with an in-file, tool-agnostic note, and the upstream
  slash-command usage replaced with by-name invocation; the body is
  also adapted in three skills — sprint-planning and roadmap-update
  direct action instructions become drafts-only, and stakeholder-update
  bounds executive updates to under 200 words — with the rest of
  each body preserved). They are granted to the maestro alone —
  under OpenCode carried in maestro's skill allowlist, under Claude
  Code preloaded for maestro through the documented `skills` field —
  as per-task working tools, applied only when the user's request
  and the reconciled task call for one, never speculatively and
  never part of the brief itself: context-task remains the single
  initial brief skill. Their outputs are drafts for the user's
  review — never commitments made on the user's behalf — and they
  never mutate or message external systems, even when a tool for an
  external service is connected in the running host: no ticket
  writes, no sends, no postings. They bundle no MCP server and no
  command — this kit pre-configures no MCP servers and ships no
  connectors file, so an external connector present in the running
  host is not connected automatically — and where no tool fills a
  `~~category` placeholder, the user supplies that context.
- **Lexical path checks.** Traversal protection does not resolve symlinks.
- **`make changed` checks the whole module**; it does not yet scope checks
  to changed files.
- **Existing configs elsewhere are untouched.** This kit is self-contained
  and must not be pointed at, or synced onto, other projects'
  configuration. The
  OpenCode installer enforces this at the global-config level: it is
  global-only, never writes project configuration, and never blindly
  overwrites a pre-existing asset — existing assets follow fixed,
  user-confirmed rules instead: each of the seven existing global
  `agents/<id>.md` files is compared against what the installer generates
  (a byte-identical file is a true no-op; a different regular file is
  replaced only after a unique timestamped backup), an installation from
  an older kit layout is migrated automatically for every changed
  legacy file, whoever wrote it (pre-checked, backed up
  per file, and rolled back on any failure), an existing starter
  skill directory is preserved untouched (only a missing skill is
  created), and an existing global config's `default_agent` value is
  replaced with `"maestro"` rather than left untouched, also after a
  unique timestamped backup — see
  [Installing into OpenCode](#installing-into-opencode-opt-in). The
  Claude Code installer is best-effort against existing user-level
  state, by explicit user choice: a safe, cleanly identified collision
  is backed up (an agent file renamed to a unique non-`.md` sibling; a
  whole skill tree renamed to a slot under
  `~/.claude/.agentsync-backups/skills/`, outside every discovery
  surface) and replaced, an unsafe or ambiguous one is skipped and
  left untouched with its reason, and a
  run with skips reports PARTIAL / INCOMPLETE with exit 0 —
  `~/.claude/settings.json` is still never read or modified, no
  default agent is configured, and an invalid kit or any write failure
  still exits 1; see
  [Installing into Claude Code](#installing-into-claude-code-opt-in).

## Installing into OpenCode (opt-in)

`orchestra install opencode --global` composes this kit's seven fixed
roles (`maestro`, `ranger`, `designer`, `builder`, `scout`, `validator`,
`researcher`) and
eighteen fixed starter skills — the ten (`context-task`, `commit-pr`,
`web-research`, `docs-research`, `papers-research`, `react`, `python`,
`go`, `project-docs`, `no-ai-slop`) plus the eight product-management
skills (`competitive-brief`, `metrics-review`,
`product-brainstorming`, `roadmap-update`, `sprint-planning`,
`stakeholder-update`, `synthesize-research`, `write-spec`) — into
OpenCode V2's global configuration
(`~/.config/opencode`). The eight product-management skills are
granted to the maestro alone, in maestro's skill allowlist: per-task
working tools for the product-management tasks a request may name,
whose outputs stay drafts, never mutating or messaging external
systems, bundling no MCP server or command, and never connecting an
external connector automatically. `commit-pr`, the kit-authored
task-scoped Git and pull-request workflow skill, is granted to the
maestro alone the same way — in maestro's skill allowlist: a
per-task flow applied only on the user's explicit request, its steps
spanning the task — the branch may be created from an agreed base
before implementation begins, while the commit follows review and
push and pull request follow completion — never speculatively and
never part of the brief (context-task stays the
single initial brief skill). Unlike the drafts-only
product-management skills it routes an execution flow, and it grants
nothing: each Git/PR shell call runs under the run's effective rules
— the installer's composed agents carry ask-gated shells, so
automatic Git/PR calls need the host configured manually, and only
where its precedence actually allows the allowlist; a conflict is
reported to the user, never bypassed — and validation stays the
user's: the flow proposes the exact commands and interprets
user-provided results only. The operator-facing runbook for this
flow is [docs/commit-pr-runbook.md](docs/commit-pr-runbook.md).
`project-docs`, the user-supplied OKF
documentation skill, is copied for the user's own opt-in use only: no
fixed role grants it, it is never preloaded, a kit role that references
it fails the install loudly, and the user opts in by invoking it by
name in a session. Its suggested eval and validator runs are
superseded by the operator rule that validation belongs to the user —
no composed agent executes them. `no-ai-slop`, the upstream writing
skill, is granted to the builder alone: the
builder's `skill` allowlist carries it beside the stack skills, for
the writing tasks a reconciled task spec names — a permission grant,
not an automatic invocation (the builder applies it only when the
spec calls the task a writing task, and only to prose). Every other
role's allowlist omits it, it is never preloaded for anyone, and a
kit role other than the builder that references it fails the install
loudly. `researcher`
is composed as a **primary** agent — an independent interactive research
principal the user selects explicitly — while `default_agent` remains
`"maestro"` for sessions that have not chosen one. `validator` is
composed as a `subagent` — maestro's one-shot post-implementation
verification child, dispatched only after implementation has returned,
with an approval-gated `shell` and no edit, web, or skills, and included
in maestro's delegation allowlist beside ranger, designer, builder, and
scout (the linked doc summarizes its v1 contract from
`roles/validator.md`; under this integration's operator rule the user
still owns all validation). The install is
opt-in — nothing runs it automatically — and global-only, and it refuses
on any ambiguous or unsafe conflict instead of guessing or blindly
overwriting. Existing assets follow fixed, user-confirmed rules: each of
the seven existing global `agents/<id>.md` files is compared against what
the run generates from the same seven model choices — a byte-identical
file is a true no-op, and a different regular file is REPLACED after a
unique timestamped backup of its original bytes and mode (a symlink,
non-regular, or drifted file still refuses the whole run); an
installation from an older kit layout (for example the earlier
five-agent layout with `researcher` as a subagent) is migrated
automatically for every changed legacy file, whoever wrote it —
pre-checked, backed up per file, and rolled back on any failure; an
existing starter skill directory is preserved untouched — its contents
are never read, compared, or overwritten, and only a missing starter
skill is created; and an existing global config's `default_agent` value
is replaced with `"maestro"` after a unique timestamped backup — see the
linked doc for exactly what that does and does not affect. `orchestra
models opencode --global` later changes only the
`model` line of an already-installed agent, without a full reinstall.
Both commands are interactive: they prompt for an explicit model per
agent, listed from the installed harness's own `opencode models` command.
Each generated agent's `permissions` is an ordered list of `{action,
resource, effect}` entries, matching OpenCode V2's documented schema —
the installer's own tests check the generated file decodes to the
intended ordered entries, but do not run OpenCode itself, so this is
not a claim of observed runtime enforcement.

Full behavior — the exact role/skill/permission mapping, conflict and
warning semantics, the model-selection prompt, the `models` subcommand,
the `default_agent` replacement behavior, and the backup/rollback
safety model — is documented in
[docs/opencode-global-install.md](docs/opencode-global-install.md).

## Installing into Claude Code (opt-in)

`orchestra install claude --global` composes the same seven fixed roles
(`maestro`, `ranger`, `designer`, `builder`, `scout`, `validator`,
`researcher`) and
the same eighteen starter skills as the OpenCode installer — the
ten (`context-task`, `commit-pr`, `web-research`, `docs-research`,
`papers-research`, `react`, `python`, `go`, `project-docs`,
`no-ai-slop`) plus the eight product-management skills
(`competitive-brief`, `metrics-review`, `product-brainstorming`,
`roadmap-update`, `sprint-planning`, `stakeholder-update`,
`synthesize-research`, `write-spec`) — into Claude
Code's user-level configuration (`~/.claude/agents/<id>.md` and
`~/.claude/skills/<id>/`). Under Claude Code the eight
product-management skills and `commit-pr` are preloaded for the
maestro alone, through the documented `skills` field — actual
grants; the product-management outputs stay drafts, never mutating
or messaging external systems, bundling no MCP server or command,
and never connecting an external connector automatically, while
`commit-pr` — the kit-authored, task-scoped Git and pull-request
workflow — is the per-task flow, applied only on the user's explicit
request, its steps spanning the task (the branch may be created from
an agreed base before implementation begins, the commit after
review, push and pull request after completion): never speculative,
never part of the brief
(context-task stays the single initial brief skill), granting
nothing — each Git/PR call runs under the session's effective
permission rules, no bypass is ever written — and validation stays
the user's. The operator-facing runbook for this flow is
[docs/commit-pr-runbook.md](docs/commit-pr-runbook.md).
`project-docs`, the user-supplied OKF
documentation skill, is copied — `references/` subdirectory included —
for the user's own opt-in use only: no fixed role grants it, it is
never preloaded, a kit role that references it fails the install
loudly, and its suggested eval and OKF-validator runs belong to the
user. `no-ai-slop`, the upstream writing skill, arrives with no
preload and no frontmatter grant for anyone: the builder's generated
file carries the skill-invocation tool as an availability bound,
stating honestly that the tool can technically invoke any installed
skill and bounding its use behaviorally to the writing tasks the
task spec names. It is opt-in, global-only, and
non-interactive. Against existing user-level state it is BEST EFFORT,
by explicit user choice, and may be PARTIAL: a safe, cleanly
identified collision is backed up and replaced — an agent file
renamed in place to a unique sibling whose name never ends in `.md`,
a whole existing skill directory renamed to a unique slot under
`~/.claude/.agentsync-backups/skills/` (outside the skills tree, so
skill discovery never reads the backup; extra files included, never
merged, never deleted) — and an unsafe or ambiguous one is skipped
and left untouched with its reason reported. One file can matter to
two agents at once — an existing `agents/<X>.md` whose frontmatter
name is a different mapped name Y — and such a file is backed up
exactly once, by the agent whose target it occupies, with Y still
installing fresh; if X is itself skipped, Y is skipped too, so no
name is ever left defined twice.
Because Claude Code scans user agents recursively and identifies them
by frontmatter `name` (not filename), the installer scans
`~/.claude/agents` recursively too, read-only and never following
symlinks: a same-name definition anywhere in that tree collides with
the flat target exactly, and both are backed up and replaced when
safe. Any `.md` entry whose identity cannot be read safely
(unreadable, malformed, nameless, or a symlink) skips EVERY agent —
which of the seven names it defines is unknowable — while skills may
still install; a mapped name defined at multiple paths skips only
that agent. When `~/.claude` or its parent is itself a symlink or
non-directory, the whole install is skipped without reading anything
below the anchor — the skip reason names only the unsafe anchor, and
nothing behind the symlink is read; a symlinked or non-directory
`agents/` or `skills/` skips that category alone. A run that wrote
and verified everything reports completion; anything else reports
PARTIAL / INCOMPLETE (exit 0, per the same user choice). Only an
invalid kit, a kit that cannot compose the fixed mapping, and
failures during the writes exit 1. Every generated agent has Claude
Code's standard frontmatter: `name`, `description`, `model: inherit`,
an explicit `tools` allowlist for the six non-maestro agents, and
the documented `skills` field preloading actual per-agent grants —
`context-task`, the eight product-management skills
(`competitive-brief`, `metrics-review`, `product-brainstorming`,
`roadmap-update`, `sprint-planning`, `stakeholder-update`,
`synthesize-research`, `write-spec`), and `commit-pr` for maestro
only, and the three research skills
(`web-research`, `docs-research`, `papers-research`) for the
researcher. maestro is generated without a `tools` line,
which per Claude Code's documented frontmatter semantics leaves all
tools available; the researcher is an independent research principal
invoked directly (for example `claude --agent researcher`), never a
maestro child, bounded to `Read, Grep, Glob, WebFetch, WebSearch,
Write` — the scout keeps the plain read+web allowlist; the validator,
maestro's one-shot post-implementation verification child, is bounded
to `Read, Grep, Glob, Bash` with no preloaded skills, and its `Bash`
is a coarse availability bound, never per-command enforcement — the
operator rule below still reserves all validation for the user (in
agent-kit the validator proposes the exact commands and interprets
user-provided results only; `roles/validator.md` carries its v1
contract); the builder is bounded to `Read, Grep, Glob, Edit, Write,
Bash, Skill` — its `Bash` a coarse availability bound behind the role's
approval-gated, filesystem-only shell, never per-command enforcement
and never verification (its appended note below carries the
per-call rule), and its `Skill`, the skill-invocation tool, likewise
a coarse availability bound and never a grant: nothing preloads for
the builder, the tool can technically invoke any installed skill, and
the builder's generated boundaries state that honestly, bounding its
use behaviorally to the skills the task spec grants — the writing
skill `no-ai-slop` only for the writing tasks the spec names; the
researcher's extra `Write` exists for its research-paper workflow's
own file writes (the interim draft kept outside the project and the
final paper at the destination the user chose) and is a coarse
availability bound, not enforcement of that workflow's approval,
destination, or never-overwrite rules — with **no shell tool** for
the scout or the researcher (both role texts' read-only shell promises are unsupported
under this mapping, and each generated file says so in an appended
harness-specific note; the researcher's note says the same for the
paper workflow — see
[docs/claude-code-global-install.md](docs/claude-code-global-install.md));
no
other agent preloads anything, and the stack skills
(`react`, `python`, `go`) are preloaded for no one.

Tool lists are availability bounds, not security isolation:
sub-agents inherit the parent session's permission rules, no
permission mode is ever configured (`bypassPermissions` is never
written), and `~/.claude/settings.json` is never read or modified —
permission handling follows the session's existing settings, so
prompts happen only where those settings permit them and no particular
prompting behavior is guaranteed; pre-existing tool restrictions
(including ones that can bypass prompts) may change what these agents
can do. No default agent is written — Claude Code documents no
`default_agent` equivalent — so every session starts explicitly, e.g.
`claude --agent maestro` (or `claude --agent researcher` for the kit's
independent research principal). Skills: ranger, designer, scout,
and validator cannot invoke installed
skills as skills (no skill-invocation tool; the files stay readable as
plain text), while maestro retains the skill-invocation tool and can
invoke any installed skill — only `context-task`, the eight
product-management skills, and `commit-pr` are actually preloaded
for it, so "grants stay behavioral" is maestro's discipline, not a
technical bound the install enforces; the builder carries the
skill-invocation tool with nothing preloaded — its generated file
states honestly that the tool can invoke any installed skill and
bounds its use behaviorally to the skills the task spec grants, the
writing skill `no-ai-slop` only for the writing tasks the spec names;
the researcher's three research
skills arrive through its documented preload — actual grants for it —
and nothing else is preloaded for anyone. Two neutral-role promises
are deliberately not honored by this mapping, and each affected
generated file says so in an appended, harness-specific note that
supersedes the role text for this harness: the scout's and the
researcher's read-only shell investigation (neither generated agent
has a shell tool). The generated validator carries its own appended
note stating its `Bash` is conditional — a coarse availability bound,
never per-command enforcement, so the check list's one approval never
overrides the session's permission rules — with validation still
belonging to the user all the same. The generated builder carries
its own appended note stating its `Bash` is per-call approval — a
coarse availability bound, never a sandbox: each filesystem command
still needs the user's explicit approval with no carryover, even
where the session's existing settings would not prompt, every
touched path stays inside the ownership maestro confirmed (a
deletion only of a task-named path, with the user's approval), and
scripts, tests, lint, format, network access, Bazel, and every
wrapper remain off-limits — with validation still belonging to the
user all the same. Every role's Make/Bazel verification instructions
are likewise superseded — validation belongs to the user, and no
installed agent executes Bazel, Gazelle, format, lint, tests, or any
wrapper that invokes them. Full production parity with the neutral
kit is not claimed. The installer's own tests check
the generated files decode to the intended frontmatter and bound the
write/rollback behaviors, but do not run Claude Code itself, so this
is not a claim of observed runtime enforcement.

Full behavior — the exact role/skill/tools mapping, the maestro
context-task preload and the researcher research-skill preloads, the
guardrail policy and its limits, the
operator validation rule, precedence cautions, the replace/skip/refuse
taxonomy for conflicts, warnings, and the
O_EXCL/one-level-at-a-time/backup-rename/rollback-and-restore safety
model — is documented in
[docs/claude-code-global-install.md](docs/claude-code-global-install.md).

## Roadmap

A general, cross-harness Phase 2 generator (producing harness-native
config for harnesses other than OpenCode and Claude Code, behind a
documented schema version check) remains unimplemented and unscoped.
Hook execution — including `blocking` semantics and any hooks —
likewise remains unimplemented. A **released `orchestra` CLI** — a
published, versioned binary in place of the `go run ./cmd/agentsync …`
source form — is the release path: GitHub Releases carry
the packaged tarballs and their `SHA256SUMS` on the repository's
Releases page, downloadable and verifiable by anyone once the public
repository has a published stable Release. New
releases come from the Release-published pipeline described in
[Quick start](#quick-start): a person publishes a Release in the
GitHub UI with a version tag, and GitHub Actions builds the four
tarballs and their checksums from exactly the tagged commit and
uploads them to that same Release — never from a bare tag push, and
the workflow never creates or overwrites a Release. That release job
runs no validation itself: the pull-request CI is a separate
workflow, and the checks behind a published Release belong to the
person publishing it. Getting the
executable onto your machine is opt-in through `orchestra update`
(see [Quick start](#quick-start) for the
full contract): the bootstrap flow — clone the public repository
and run `go run ./cmd/agentsync update` — installs under
`~/opt/orchestra-<version>-<os>-<arch>/` and creates the
`~/.local/bin/orchestra` command link; you add `~/.local/bin`
to your `PATH` yourself if it is not there yet;
it performs upgrades itself — a recognized prior-release command
link is swapped atomically, the documented check/rename race
accepted, and the old bundle is always kept for your own
inspection, never auto-deleted. A manual download from a Release —
verify the checksum, keep `orchestra` and `kit/` adjacent, put the
command on your PATH yourself — is the no-Go alternative. Older
release binaries without the `update` command do not self-update:
obtain a current binary through the bootstrap flow or a manual
download. Until you install a packaged `orchestra` yourself, every
command still runs through `go run`. The OpenCode and
Claude Code installers above are narrower, already-implemented
exceptions scoped to those two harnesses specifically; nothing else on
this roadmap is implemented today, and nothing on it is promised for
any date.

**What is implemented today:** validate-only kit tooling, seven roles
(`maestro`, `ranger`, `designer`, `builder`, `scout`, `validator`,
`researcher`),
eighteen skills under `skills/` — the ten (`context-task`,
`commit-pr`, `web-research`, `docs-research`, `papers-research`,
`react`, `python`, `go`, the user-supplied `project-docs` granted to
no role, and the upstream `no-ai-slop` writing skill, the builder's
per-task opt-in for prose) plus the eight product-management skills
(`competitive-brief`, `metrics-review`, `product-brainstorming`,
`roadmap-update`, `sprint-planning`, `stakeholder-update`,
`synthesize-research`, `write-spec` — maestro's per-task working
tools, adapted from the upstream anthropics product-management
plugin v1.2.0, Apache-2.0, pinned at commit
f25a35d97b8f776bae5361a19172c4d23b7694d6),
full neutral
schema documentation, the `orchestra` CLI in source (`cmd/agentsync`:
validate, the opt-in OpenCode install/models commands, the opt-in
Claude Code install, the separate opt-in plugin install, the
anonymous public-HTTPS-only `update` — the latest stable release of
the public repository; older binaries without the command do not
self-update — and
`version`, which reports `dev` until a release build injects the real
version), and the opt-in, global-only OpenCode and Claude Code
installers: both copy all eighteen as starter skills (`project-docs`
ungranted, never preloaded, opt-in only; the eight product-management
skills granted to the maestro alone — the OpenCode maestro's skill
allowlist, the Claude preload — with outputs staying drafts;
`commit-pr`, the kit-authored task-scoped Git/PR workflow skill,
granted to the maestro alone the same way — a per-task flow that
spans the task (branch from an agreed base, possibly before
implementation; commit after review; push/PR after completion),
grants nothing, and is never part of the brief; and
`no-ai-slop` granted to the
builder alone in the OpenCode builder's skill allowlist, and under
Claude carried by the builder's skill-invocation tool alone — no
preload, use bounded behaviorally to the task spec's writing tasks).
So are the repository's two GitHub
Actions workflows: `pr-checker.yml`, the pull-request CI — exactly
`make changed` plus `go run ./cmd/agentsync validate` on each PR's
merge result, the one user-approved CI exception — and
`orchestra-release.yml`, which packages and uploads a published
Release and runs no validation.

Those seven roles encode a brief → discovery → plan (if UI) → optional
research → reconcile → implement → review workflow as **authored
instructions** in each role's body (`roles/maestro.md`'s "Task flow"
section is the fullest statement of it): maestro assembles the initial
brief and reconciles exact file ownership, a per-task stack profile —
React/frontend, Python/backend, Go/backend, mixed (two or more identified
stacks, never a catch-all for an unrecognized single stack), or unknown
(including any identified but unnamed single stack) — and **skills
actually granted to the run** (never a skill that is merely discoverable
or that a host confirms as "available" — host confirmation of existence
is not a grant and implies no automatic injection); ranger performs
read-only discovery and returns an evidenced impact tree, with unlocatable
hypothesis leads recorded explicitly as "not located" rather than given an
invented citation; designer plans and reviews UI/UX work without editing;
scout optionally performs read-only internal/external research on an
uncertainty maestro names, returning cited findings and remaining
uncertainty without deciding anything; builder implements only within
maestro's confirmed ownership. When maestro dispatches the validator —
once, only after implementation has returned — it hands it the task
acceptance spec plus the implementation's reported evidence; the
validator derives the exact check list from those criteria plus the
project's declared checks (read-only leads, or bounded discovery where
none are declared), proposes the entire exact list for the user's one
approval, runs only the approved checks and only where the project's
effective rules allow — list approval is not shell authorization, and
where an operator reserves validation for the user (agent-kit does)
it proposes the exact commands and interprets user-provided results
only — and reports per-check pass/fail/not-checked verdicts with
functional traceability to maestro, which owns the fixes: no edits,
no declaration schema or runner (`roles/validator.md` carries the
v1 contract). Outside that flow, the researcher is a
separate, independent interactive research principal the user invokes
directly: it accepts a broad or specific question, proposes a short
research plan, investigates by source type with its three research
skills (web-research, docs-research, papers-research — none assumes web
access, none invents links), returns verifiable citations with explicit
limits, and iterates with the user — a short investigation ends as
cited findings in the chat, while a substantive one, once the user
closes it, produces a research paper: the destination is asked for
before the research starts (`docs/research/<topic>.md` is the
suggested default), an interim draft — a uniquely named temporary
file outside the project, created before the first research pass
and updated after every pass — is covered by the user's standing
pre-approval of the draft workflow (no additional conversational
per-access question), while the run's own runtime permission
prompts are still obeyed normally, stopping for a report when one
is denied or unavailable, the draft is kept and its path reported,
approval is still asked before the final write, an existing
destination file is never overwritten (the first free
`-v1`, `-v2`, … suffixed name is used instead), and the finished
paper is delivered in full in the chat together with its saved
path. The researcher never edits source, delegates, or runs
validation — its writes are its own research artifacts only, and
`roles/researcher.md` carries the paper workflow's full rules. This
is a validate-only kit, not a runtime
orchestrator: the workflow is prose a composed agent follows, and
`orchestra validate`'s schema checks each role's frontmatter (name, tier,
capabilities, skill references) — it does not sequence roles, hand off a
task between them, or select and attach a skill automatically.
Stack-specific skill routing in particular remains an instruction for
maestro to follow, never an automatic injection: per `roles/builder.md`'s
own stated rule (paraphrased, not a literal quotation), an unknown stack
profile means builder works role-only, with zero definitive stack skills,
even if a stack skill has been granted to the run. See
[Composition model](docs/design/composition-model.md) §1–§2 for the full,
cross-referenced detail.

Design rationale for this roadmap — composition, proposed adapters,
and open decisions — is in [docs/design/](docs/design/index.md).
These are documentation only; `agentsync` does not load or execute them.

## License

MIT — the root [LICENSE](LICENSE) (`Copyright (c) 2026 João Victor
Mazagão`) covers the entire repository as authored here: the
`orchestra` CLI (`cmd/agentsync`, `internal/`), the kit
(`AGENTS.base.md`, `agentsync.yaml`, `hooks.yaml`, `roles/`,
`schemas/`), the skills authored for this kit, the OpenCode plugin,
the scripts, and the documentation.

Third-party exceptions: `skills/no-ai-slop/` is an upstream skill,
not authored here, and keeps its own `skills/no-ai-slop/LICENSE`
(MIT, `Copyright (c) 2026 Peter Yang`) as the separate, authoritative
license for that subtree; the root LICENSE does not replace or
relicense it. The eight product-management skills
(`competitive-brief` through `write-spec`) are likewise derived from
upstream, not authored here: each keeps its own
`skills/<name>/LICENSE` — an Apache-2.0 notice of the modifications
(added frontmatter and provenance, an in-file connectors note, and
by-name usage replacing the upstream slash command) above the
verbatim Apache License 2.0 text — as the separate, authoritative
license for that subtree.

Packaged release bundles carry the license inside the kit, never at
the bundle root: `scripts/package_orchestra.sh` copies the root
`LICENSE` to `kit/LICENSE` beside `kit/agentsync.yaml` (preflight
requires it, and it is checksummed in each `SHA256SUMS` like every
packaged file), the updater's expected-tree check accepts
it there, and each skill subtree's own `LICENSE` —
`skills/no-ai-slop/LICENSE` and every product-management skill's
Apache-2.0 `LICENSE` — rides
along unchanged under `kit/skills/`. MIT governs every copy you
legitimately obtain — source checkout or packaged release bundle
alike.
