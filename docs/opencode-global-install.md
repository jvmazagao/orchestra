# Installing agent-kit into OpenCode (global, opt-in)

This is a how-to for `orchestra install opencode` and `orchestra models
opencode`: the two commands that compose this kit's fixed roles and
starter skills into an [OpenCode V2](https://opencode.ai/docs/agents)
global configuration. Both are implemented in
`internal/opencodeinstall` and wired into `cmd/agentsync/main.go`.
Two invocation forms: the packaged form `orchestra install opencode
--global` / `orchestra models opencode --global`, once you have
packaged the CLI locally and put its directory on `PATH` (see the
repository README), or the source form `go run ./cmd/agentsync
install opencode --global` / `go run ./cmd/agentsync models opencode
--global`, run from a kit checkout, until then. Run `orchestra help`
(source form: `go run ./cmd/agentsync help`) for the exact, current
usage text.

Nothing here runs automatically. You opt in by running one of these
commands yourself.

## What this does and does not do

- **Global only.** It writes to the OpenCode global root
  (`~/.config/opencode`, or `$XDG_CONFIG_HOME/opencode` when
  `XDG_CONFIG_HOME` is set to an absolute path — a relative value is
  refused rather than guessed). It never writes project-level
  `.opencode/` configuration; a project directory is only read, to warn
  about overrides (see below).
- **A fixed mapping, not a generator.** The installer composes exactly
  seven kit roles into seven OpenCode agents, and copies exactly
  eighteen kit skills as starter skills — the ten (the nine original
  plus `commit-pr`) plus the eight product-management skills. It does
  not expose a flag to install a
  subset, rename an agent, or add extra skills. The eight
  product-management skills (`competitive-brief`, `metrics-review`,
  `product-brainstorming`, `roadmap-update`, `sprint-planning`,
  `stakeholder-update`, `synthesize-research`, `write-spec` — adapted
  from the upstream anthropics/knowledge-work-plugins
  "product-management" plugin, v1.2.0, Apache-2.0, pinned at commit
  f25a35d97b8f776bae5361a19172c4d23b7694d6) are granted to the
  maestro alone: per-task working tools for the product-management
  tasks a user's request may name, whose outputs stay drafts.
  `commit-pr`, the kit-authored task-scoped Git and pull-request
  workflow skill, is granted to the maestro alone the same way: a
  per-task flow applied only on the user's explicit request, its
  steps spanning the task — the branch may be created from an
  agreed base before implementation begins, while the commit
  follows review and push and pull request follow completion —
  never speculatively, never part of the brief (context-task
  stays the single initial brief skill), and unlike the drafts-only
  product-management skills it routes an execution flow while
  granting nothing: each Git/PR shell call runs under the run's
  effective rules, and validation stays the user's (see below and
  [commit-pr-runbook.md](commit-pr-runbook.md)).
  `project-docs` is user-supplied and grants nothing: no fixed
  role lists it, it is never preloaded, and the user opts in by
  invoking it by name. `no-ai-slop` is an upstream
  writing skill granted to the builder alone — a permission in the
  builder's skill allowlist for the writing tasks a task spec names,
  never an automatic invocation; see below.
- **Refuses on conflict instead of guessing.** If the existing global
  state is ambiguous or unsafe, the run is refused before anything is
  written. Existing assets follow fixed, user-confirmed rules instead
  of guesses: each of the seven global `agents/<id>.md` files is composed
  under its own existing model line and compared against the fresh
  composition — a byte-identical file is a
  true no-op, and a different regular file is REPLACED after a unique
  timestamped backup, never silently (the file's model line is the one
  field an install preserves); an installation from an older
  kit layout is migrated automatically for every changed legacy
  file, whoever wrote it (pre-checked, backed up, rolled back on
  failure); an existing starter skill
  directory is preserved untouched (only a missing skill is created);
  and the global config's `default_agent` value is replaced (after a
  backup) when it differs. Everything else that collides — a legacy
  V1 `agent/<id>.md`, a same-ID agent defined inline in the config,
  a symlink or non-directory in the write path — is still refused.
  See "What gets written" below.
- **Interactive, and only where a choice actually exists.** `models`
  prompts for a model choice for every agent; `install` prompts only
  for NEW agents — the fixed roles whose global agent file does not
  exist yet — because an existing agent keeps the valid model line
  already in its own file. Both commands use the `opencode models`
  command to list what is actually available. There is no default
  model, and an install with nothing new to create prompts nothing and
  runs non-interactively.

## Requirements

- A validated kit (`orchestra validate` passes — source form `go run
  ./cmd/agentsync validate` until you package the CLI locally). Both
  commands re-validate the kit before doing anything else; an invalid
  kit installs or updates nothing.
- `opencode` on `PATH`, because both commands run `opencode models` to
  list your available models before prompting (install only when it
  has a new agent to prompt for).
- An interactive terminal whenever a prompt is needed. Stdin must be a
  TTY; a non-interactive run that needs a prompt (piped input, CI, a
  script) fails closed with an explicit error
  before anything is written — this includes `--dry-run`, which is a
  full interactive preview, not a non-interactive summary. An install
  with no new agents needs no prompt and runs non-interactively.
- `OPENCODE_CONFIG` and `OPENCODE_CONFIG_CONTENT` must be unset. If
  either is set, OpenCode would read its configuration from somewhere
  other than the file this command manages, so the run refuses rather
  than rewriting a file OpenCode might not even use.

## The seven agents and eighteen skills

The role → agent mapping is fixed in `internal/opencodeinstall/rolespec.go`:

| Role (kit source) | OpenCode agent | Mode | Granted skills |
| --- | --- | --- | --- |
| `roles/maestro.md` | `maestro` | `primary` | `context-task`, `competitive-brief`, `metrics-review`, `product-brainstorming`, `roadmap-update`, `sprint-planning`, `stakeholder-update`, `synthesize-research`, `write-spec`, `commit-pr` |
| `roles/ranger.md` | `ranger` | `subagent` | none |
| `roles/designer.md` | `designer` | `subagent` | none |
| `roles/builder.md` | `builder` | `subagent` | `react`, `python`, `go`, `no-ai-slop` |
| `roles/scout.md` | `scout` | `subagent` | none |
| `roles/validator.md` | `validator` | `subagent` | none |
| `roles/researcher.md` | `researcher` | `primary` | `web-research`, `docs-research`, `papers-research` |

`researcher` is composed as a **primary** agent — the kit's
independent interactive research principal, started by selecting the
researcher agent explicitly — while `default_agent` still names
`maestro` for sessions that have not chosen one (see "What gets
written" below). `scout` replaces the earlier researcher subagent as
maestro's read-only research child; `validator` is the newest maestro
child — a one-shot post-implementation verification delegate,
dispatched only after implementation has returned. maestro's
subagent delegation covers `ranger`, `designer`, `builder`, `scout`,
and `validator` — never the researcher.

`validator`'s full v1 contract lives in `roles/validator.md`;
summarized here, not copied. Maestro hands it the task acceptance
spec plus the implementation's reported evidence, once, after
implementation has returned. It derives the exact check list from
those criteria plus the project's declared checks — Makefile targets,
task runners, scripts, CI configuration, documented commands — which
are read-only leads to it, never executable authority: it never
executes a Markdown body, a script, or any artifact to discover or
perform a check, and where the project declares no checks it does a
bounded read-only discovery and says so in the proposal. The user
approves the entire exact list once, and that approval is not shell
authorization — each shell call still requires the per-call approval
the runtime or the project's effective instructions demand. It runs
only the approved checks, and only where the project's effective
rules allow the run: under this integration's operator rule no
composed agent executes Bazel, Gazelle, format, lint, tests, or any
wrapper or Make target that invokes them, and in agent-kit the user
owns all validation, so there the validator proposes the exact
commands and interprets user-provided results only. It never reads or
changes `.env` files (`.env.example` is safe to read), adds no
declaration schema or runner, makes no edits, and returns to maestro
one verdict per check — pass, fail, or not-checked, with the exact
command, exit status, and cited evidence, plus functional
traceability to the acceptance criteria — never a readiness claim;
maestro owns the fixes.

maestro's own grants pair `context-task` — the single initial brief
skill — with the eight product-management skills
(`competitive-brief`, `metrics-review`, `product-brainstorming`,
`roadmap-update`, `sprint-planning`, `stakeholder-update`,
`synthesize-research`, `write-spec`): per-task working tools,
applied only when the user's request and the reconciled task call
for one, never speculatively and never part of the brief itself.
They are adapted from the upstream
anthropics/knowledge-work-plugins "product-management" plugin,
v1.2.0, Apache-2.0, pinned at commit
f25a35d97b8f776bae5361a19172c4d23b7694d6 — each directory carries
an Apache-2.0 notice in its own LICENSE, the upstream slash-command
usage is replaced with by-name invocation, and the upstream
connectors link is replaced with an in-file, tool-agnostic note
(see [skills/README.md](../skills/README.md)). Their outputs are
drafts for the user's review, never commitments made on the user's
behalf; they never mutate or message external systems, even when a
tool for an external service is connected in the running host; and
they bundle no MCP server and no command — this kit pre-configures
no MCP servers, so an external connector is never connected
automatically, and a `~~category` placeholder with no granted tool
means the user supplies that context.
The same allowlist carries `commit-pr`, the kit-authored
task-scoped Git and pull-request workflow skill — the per-task
flow applied only on the user's explicit request, its steps
spanning the task: the branch may be created from an agreed base
before implementation begins, while the commit follows review
and push and pull request follow completion.
It is neither a brief skill (context-task keeps that role alone)
nor a drafts-only working tool like the eight: it routes an
execution flow — review, stage, commit, push, PR — and grants
nothing, because every generated agent here carries an ask-gated
shell: each Git/PR call runs under the run's effective rules,
automatic Git/PR calls need the host configured manually and only
where its precedence actually allows the allowlist, and validation
belongs to the user everywhere. The operator-facing runbook is
[commit-pr-runbook.md](commit-pr-runbook.md).

Agents are written to `<global root>/agents/<id>.md`. The eighteen
starter skills (`context-task`, `competitive-brief`, `metrics-review`,
`product-brainstorming`, `roadmap-update`, `sprint-planning`,
`stakeholder-update`, `synthesize-research`, `write-spec`, `commit-pr`,
`react`,
`python`, `go`, `web-research`, `docs-research`, `papers-research`,
`project-docs`, `no-ai-slop`) are copied
file-by-file from `skills/<id>/` in the kit into `<global
root>/skills/<id>/`; symlinks inside a skill directory are refused
rather than followed. A role that references a skill outside its
fixed grant (for example, if `roles/ranger.md` grew a `skills:`
entry, or if any role tried to reference `project-docs`) fails the
install loudly instead of silently dropping or honoring it.

`project-docs` is a user-supplied starter skill: an OKF
documentation skill, copied for your own opt-in use. No fixed role
grants it and it is never preloaded — every generated agent's
`skill` allowlist omits it, and the boundaries section appended to
each generated file states that a skill merely present is not
granted — so you opt in by invoking it by name in a session. Its
own text suggests running the project's evals and an OKF validator;
under the operator rule that validation belongs to the user, those
suggestions are superseded — no composed agent executes evals or
validators; you run them yourself.

`no-ai-slop` is an upstream writing skill,
not authored with the kit (it ships its own `eval.md` and
`LICENSE`), editing drafts into sharper, more human prose or
flagging AI-slop patterns without rewriting. The builder alone
grants it — the one fixed role whose `skill` allowlist carries it,
beside the stack skills — and the grant is a permission, not an
automatic load or invocation: the builder applies it only when
maestro's reconciled task spec calls the task a writing task and
the skill is actually accessible, and only to prose — never
arbitrary code, never bulk "cleanup." Every other role's allowlist
omits it, it is never preloaded for anyone, and a kit role other
than the builder that references it fails the install loudly.

## Running the install

```sh
orchestra install opencode --global
orchestra install opencode --global --kit /path/to/kit
orchestra install opencode --global --dry-run
```

Until you package the CLI locally, the same commands run in source
form from a kit checkout: `go run ./cmd/agentsync install opencode
--global [--kit path] [--dry-run]`.

`--global` is required — it is the only supported scope, stated
explicitly so a future project-scoped mode is never assumed. `--kit`
follows the CLI's shared kit-source resolution: an explicit `--kit`
path always wins and never falls back; without one, the default is
the packaged kit beside the `orchestra` executable, else the current
directory when it is itself a kit root. `--dry-run` runs the same
interactive prompts and the same checks, prints the plan, and writes
nothing — run it first: it is the full interactive preview of
exactly what the real install will do.

### The model prompt

`models opencode` prompts for every one of the seven agents; `install
opencode` first inspects, read-only, which global agent files already
exist — announcing each existing agent's preserved model — and then
prompts for exactly the agents that are new. On a fresh install every
agent is new. Before anything is written, the command lists your
available models by
running the documented `opencode models` command (no undocumented
flags — there is no documented `--json`) and extracts every
recognizable `provider/model[#variant]` token from its output. If that
command fails, or produces no recognizable model ID, the run refuses
rather than letting you type a guess:

```
Available models (from `opencode models`):
    1. anthropic/claude-sonnet-4-5
    2. anthropic/claude-haiku-4-5
    3. openai/gpt-5
Pick a number or type a listed ID for every agent. No default model is inherited.
Model for agent "maestro": 1
Model for agent "ranger": 2
Model for agent "designer": 2
Model for agent "builder": 1
Model for agent "scout": 2
Model for agent "validator": 2
Model for agent "researcher": 1
```

Every prompted agent requires its own answer — a list number or an
exact listed ID. There is no default and no inherited model: a model
missing, empty, placeholder-looking, or not in the list is rejected
and re-prompted; every prompted choice is required before anything is
written. An existing agent is never prompted and never re-chosen: its
own file's model line is the one field an install preserves (see the
replacement rules below), so an install with no new agents prompts
nothing at all and runs non-interactively. The transcript above
reflects the real CLI flow in
`cmd/agentsync/main.go` (`promptModelChoices`, `resolveModelChoice`);
the exact model names available to you depend entirely on your own
`opencode models` output. Model IDs are validated only for syntax
(`provider/model` with an optional `#variant`, a closed character set,
no whitespace, a length bound) — agent-kit never checks a choice
against the harness's actual model catalog beyond what `opencode
models` itself reported, and no secret or credential material is ever
logged.

### What gets written

Each generated agent file has YAML frontmatter with exactly four keys,
in this order — `description`, `mode`, `model`, `permissions` — using
the role's own `description` verbatim and the mode from the table
above. The neutral kit role fields (`name`, `model_tier`,
`capabilities`, `skills`) are never copied into the agent file. The
`permissions` value is a fixed, generated policy per role (see
below); the role body is appended as-is, followed by a short, fixed
"Boundaries enforced by this agent file" section that states the
permissions are binding and win over anything more ambitious in the
role text above them. The kit's `AGENTS.base.md` is deliberately not
composed into the body: its verification section tells the agent to
run Make targets, which no composed agent here may run — the
no-shell `ranger` and `designer`, and the `builder` whose
approval-gated shell is filesystem-only and never verification.

`permissions` is emitted as an **ordered list** of
`{ "action": ..., "resource": ..., "effect": "allow" | "ask" | "deny" }`
entries, per OpenCode V2's documented schema
([opencode.ai/docs/agents](https://opencode.ai/docs/agents),
[opencode.ai/docs/permissions](https://opencode.ai/docs/permissions)):
the list is matched in order, and the **last matching entry wins**, so
every role's list starts with a broad `{action: "*", resource: "*",
effect: "deny"}` base entry, followed by each carve-out in order —
first a role's broad grant or denial for an action, then any
narrower, resource-specific exceptions on top of it. For example,
`read` for most roles emits (in order) a broad `allow`, then `*.env`
and `*.env.*` set back to `ask`, then `*.env.example` set back to
`allow`. The per-role policy — which actions are allowed, asked, or
denied in the end — is fixed as follows:

- **maestro** (primary): `read`/`glob`/`grep` allow (`.env`/`.env.*`
  ask, `.env.example` allow), `shell` ask, `question` allow,
  `todowrite` allow — the only role granted it; every other role
  carries an explicit `todowrite` deny. Upstream v2.5.0 registers the
  `todowrite` tool only when `experimental.todo` is true — a flag
  separately required, never set by this global-only installer — so
  the allow applies once you enable the flag yourself, and no claim
  is made here about any current session. Skill allowlist
  `context-task`, the eight product-management skills
  (`competitive-brief`, `metrics-review`, `product-brainstorming`,
  `roadmap-update`, `sprint-planning`, `stakeholder-update`,
  `synthesize-research`, `write-spec`), and `commit-pr`, subagent allowlist `ranger,
  designer, builder, scout, validator`.
- **ranger**, **designer** (subagents): same read/glob/grep grant;
  `edit` deny, `shell` deny, no skills, no subagent delegation, no
  web.
- **builder** (subagent): same read/glob/grep grant; `edit` ask,
  `shell` ask — an approval-gated, filesystem-only shell inside the
  ownership maestro confirmed, never verification; skill allowlist
  `react, python, go, no-ai-slop` (the writing skill granted for the
  writing tasks a task spec names, a permission not an automatic
  invocation), no subagent delegation, no web.
- **scout** (subagent): same read/glob/grep grant; `edit` deny,
  `shell` ask (read-only investigation, per its role body),
  `webfetch` and `websearch` allow, no skills, no subagent
  delegation.
- **validator** (subagent): same read/glob/grep grant; `shell` ask
  (the approved verification commands, per its role body), `edit`
  deny, no web, no skills, no subagent delegation, no `question`.
- **researcher** (primary): same read/glob/grep grant; `edit` ask —
  the research-paper workflow's own file writes (the interim draft
  kept outside the project and the final paper at the destination
  the user chose — `roles/researcher.md` states that workflow), so
  every such write is approval-gated; `shell` ask (read-only,
  per-call-approved inspection, per its role body), `webfetch` and
  `websearch` allow, `question` allow, skill allowlist
  `web-research, docs-research, papers-research`, no subagent
  delegation.

`external_directory` is denied for every role except the researcher,
whose research-paper workflow keeps its interim draft at a temporary
location outside the working directory: the researcher's
`external_directory` is `ask`, so every outside-directory access is
approval-gated. Neither that ask nor the researcher's `edit` ask is a
hard per-file sandbox: an `ask` gates the action behind user
approval, but both rules are broad (`resource: "*"`) and cannot pin
which file or path an approved write covers — the draft, the chosen
destination, and the never-overwrite rules stay with the role text
(`roles/researcher.md`) and are behavioral, with the agent halting
and reporting when it cannot ensure them. The builder's and the
validator's `shell` asks are the same kind of broad gate — not
per-command enforcement: neither pins the exact command nor enforces
the role's per-call approval, so the builder's filesystem-only,
ownership-contained, never-verification discipline and the
validator's approved-list-only discipline stay behavioral, with the
agent halting and reporting when it cannot
ensure them. `todowrite` is denied
for every role other than maestro, and every action not explicitly
listed above falls back to the broad base deny. Scout and researcher
are the only roles with web access in this mapping.

This ordered-list shape (`internal/opencodeinstall/permissions.go`,
`permissionsListNode`) replaces an earlier nested-mapping shape that
did not match OpenCode V2's documented schema; the round-trip and
entry-ordering are covered by `permissions_test.go`. Two limits still
apply: the installer's own tests check that the file this installer
writes is syntactically well-formed and decodes to the intended
ordered entries — they do not run OpenCode itself, so no claim is made
here about having observed real OpenCode V2 enforcing these
permissions at runtime; and the policy decisions above (who gets
`allow`/`ask`/`deny` on what) are this kit's own design choice, not
something OpenCode validates or agrees with independently.

**If any of the seven global agent files already exists, it is not a
conflict — and it is never silently overwritten either.** The model
line in each existing `agents/<id>.md` is the one field an install
preserves: the installer composes its generated content for every role
under that file's own valid model — your choices apply only to new
agents — and compares each existing file's
raw bytes against the fresh composition, without following symlinks
and without ever quoting the file's content:

- A **byte-identical** file is a true no-op: nothing is written for
  that agent, no backup is taken, the file's mode is untouched, and the
  plan says so.
- A **different regular file** is replaced: a unique, timestamped
  backup of the original bytes (with the original mode) is written
  first (`agents/<id>.md.agentsync.backup.<stamp>.<attempt>`), then the
  generated content is renamed into place atomically, keeping the
  original file mode. Every replaced agent gets its own backup, kept
  on success as your safety net.
- A symbolic link, a directory or other non-regular entry, or an
  unreadable file still refuses the whole run — the replacement never
  writes through or around an unsafe path, and the comparison itself
  is skipped entirely when the global root or `agents` directory is a
  symlink or non-directory. So does an existing file whose frontmatter
  has no valid `model` line (missing, malformed, or invalid): an
  install never overwrites an existing agent's model with a choice of
  its own — fix the file's model line by hand, or delete or move the
  file and rerun.
- Any drift detected between planning and writing — a file's type,
  mode, or bytes changed after it was read — fails closed before the
  backup or the replacement touches anything; rerun the command.

This is the fixed, user-confirmed rule for every one of the seven agent
assets ("when an agent file already exists, replace it"), and it adds
no extra prompt: only new agents are prompted, and an existing agent's
model is never asked for and never overwritten. A legacy V1
`agent/<id>.md` and a same-ID agent defined inline
in the config still refuse the whole run.

**Migrating an older kit installation.** When the existing global
agents were installed by an older version of this kit (for example the
earlier five-agent layout, with `researcher` as a subagent), the
install migrates them to the current layout automatically: the
researcher file is replaced by the primary-mode researcher, the scout
agent is created, and every other changed file follows the replacement
rules above. There is no provenance gate: a differing file with a
valid model line is backed up and replaced the same way whether this
kit wrote it, an older version of this kit wrote it, or you wrote it
by hand — the model line already in the file is the one field kept
(everything else is freshly composed). A researcher file
byte-identical to the kit's frozen former subagent composition is
additionally announced as a migration in the plan's warnings, so that
semantic change is never silent; any other differing file is replaced
just the same, without the notice. The migration is pre-checked (the
file's type, mode, and bytes are re-verified immediately before each
write), takes a unique timestamped backup of each original first,
replaces atomically with the original mode preserved, and rolls
everything back on any failure, exactly like the replacement rules
above. If you edited an installed agent on purpose and want to keep
your version, it survives in the unique timestamped backup this rule
always leaves beside the replaced file — restore it from there, or
move the file aside yourself before installing.

**If a starter skill directory already exists, it is preserved
untouched.** The installer never reads, compares, or overwrites an
existing skill's contents — only a missing starter skill is created,
and the rule covers all eighteen starter skills, `project-docs` and
`no-ai-slop` included.
Each preserved skill is announced in the plan and as a warning; a
symbolic link, a regular file, or any other non-directory entry at a
starter skill path refuses the run instead.

If anything fails after a replacement (another agent's replace, a
skill copy, the config rewrite, or final verification), rollback
restores every replaced agent's original bytes and mode — most recent
first — and removes those backups; if a restore itself fails, that
backup is kept and both paths are named in the error. The same
backup-first, atomic-replace, verify-then-keep safety model is what
`orchestra models opencode --global` applies to model-line changes.

The global config (`opencode.json` or `opencode.jsonc`) is always
written last, after every agent and skill file. If no config exists,
one is created with `default_agent: "maestro"`. If a config exists and
has no `default_agent`, `"maestro"` is added. **If a config already
has a different (or non-string) `default_agent`, it is replaced with
`"maestro"`** — this is a deliberate choice (replace, with a backup
taken first), not a refused conflict; a unique, timestamped backup of
the whole config is written before the replacement, and a warning is
also printed naming the agent (or value) that was replaced. If
`default_agent` is already `"maestro"`, nothing is
rewritten (a true no-op; no backup is taken). Per OpenCode V2's own
documented semantics, `default_agent` only selects the primary agent
for a **session that has not already selected one**; it never changes
the agent or model already stored on an existing session, and
selecting an agent by ID does not by itself change a session's
selected model. The researcher primary works the same way: a research
session starts by selecting the researcher agent explicitly, and
`default_agent` still names `maestro` for new sessions that have not
chosen one. A `.jsonc` config is parsed with its comments and
trailing commas stripped, and rewritten as strict JSON — it keeps its
original `.jsonc` file name, but comments and trailing commas are
lost by design. Every other key and value in the config, known or
unknown to this installer, is preserved.

### Safety model

- All new files are created exclusively (`O_EXCL`) — the installer
  never overwrites a file it did not itself just create, except for
  the planned replacements below: any of the seven existing global agent
  files whose content differs from what this run generates (an
  old-layout file included, per the migration rule above), and an
  existing global config whose `default_agent` it replaces. An
  existing starter skill is never a replacement: it is preserved
  untouched, and only a missing starter skill is created.
- Each existing agent file or config about to be replaced gets its
  own unique, timestamped backup first
  (`<path>.agentsync.backup.<stamp>.<attempt>`), also written with
  `O_EXCL`; the replacement itself is atomic (temp file + rename) and
  keeps the original file's permission mode, after a fail-closed
  recheck that the file is still the same regular file, mode, and
  bytes planning read.
- If anything fails partway through a real run, rollback removes only
  the paths this run created and restores every replaced agent file
  (most recent first) and the config from their in-memory originals,
  then deletes each backup — a failed run leaves the global state
  exactly as it found it. If a restore itself fails (for example, the
  target became unwritable mid-run), rollback does **not** delete that
  backup: it is kept, and the error names both the file it could not
  restore and the backup path holding the original, so you can restore
  by hand.

### Conflicts that refuse the whole run

Every conflict is collected during planning and reported together;
nothing is written unless the whole plan is clean. Conflicts include:

- A legacy OpenCode V1 agent file (`agent/<id>.md`). The current V2
  `agents/<id>.md` files are not conflicts — they follow the
  backup-first replacement rule above.
- A symbolic link, a non-regular entry, or an unreadable file at any
  of the seven `agents/<id>.md` targets.
- A symbolic link, a regular file, or any other non-directory entry at
  a starter skill path (`skills/<id>`). A real existing skill directory
  is not a conflict — it is preserved untouched.
- Both `opencode.json` and `opencode.jsonc` present at once — the
  installer refuses to guess which one OpenCode actually reads.
- The global config's `agents` object, or its legacy singular `agent`
  object, already defining one of the seven fixed IDs.
- The global root, its `agents` directory, or its `skills` directory
  being a symlink or an existing non-directory.

None of these are fixed automatically. The refusal message names each
conflict and tells you to clean it up (delete or move the conflicting
file, or resolve the dual-config case) and rerun.

### Warnings that never fail the run

Some existing global state can only be reported, never safely
resolved automatically, because resolving it could mean deleting
configuration you still want:

- An existing `plugins` directory, or a `plugin`/`plugins` key in the
  global config: plugin-provided agents or skills can override or
  collide with what this installer writes. The warning tells you to
  review the plugin configuration before relying on this install; it
  never touches the plugin configuration itself, and does not decide
  for you whether to keep, modify, or remove any prior setup — that
  review and any migration or removal decision is yours to make
  separately, before or after running this installer.
- A `managed` key, or a top-level `permission`/`permissions` key, in
  the global config: either can override the per-agent permissions
  this installer writes. Both are preserved untouched.
- **Project-level overrides.** If you run the install from inside a
  project directory, the installer reads (never writes) that
  project's `.opencode/agents/<id>.md` files and `opencode.json(c)`,
  and warns when one of the seven fixed IDs is already defined there —
  a project-level agent of the same ID overrides the global one for
  sessions started in that project. This repository is itself an
  example: `.opencode/agents/maestro.md` is a hand-written, pre-
  existing local agent definition that predates this installer and is
  not managed by it; running the install from this repository would
  warn that it overrides the global `maestro` agent for sessions
  started here, without touching or removing it.

## Changing an agent's model later

Reinstalling after an install already succeeded is a full no-op when
nothing changed: the existing agent files are byte-identical to what
the run composes under each file's own model, so nothing is written, no
backup is taken, the config is left untouched, and the existing skills
are preserved untouched — the rerun prompts nothing and works
non-interactively. (If you or the kit changed an agent file since,
a reinstall instead replaces that file under the backup-first rule
above, keeping its model line; an installation from an older kit
layout migrates under the migration rule above,
keeping the legacy file's model.) To change only the model of
already-installed agents, without
touching anything else:

```sh
orchestra models opencode --global
orchestra models opencode --global --kit /path/to/kit
orchestra models opencode --global --dry-run
```

Until you package the CLI locally, the same commands run in source
form from a kit checkout: `go run ./cmd/agentsync models opencode
--global [--kit path] [--dry-run]`.

This prompts for a new model choice for all seven agents the same way a
fresh install does, then changes **only the `model` frontmatter line**
of each installed, agentsync-managed agent file. The global config,
skills, and every other file are untouched, and an agent whose model
choice is unchanged is not rewritten at all.

Each installed agent file must still be byte-identical to what the
installer would regenerate from the same kit, using that file's own
current model — if you (or another tool) edited the file by hand, or
the kit changed since install, the file no longer matches and the
update refuses that agent rather than guessing at merge: the error
tells you to clean up and reinstall, or edit the model line by hand
instead. A target agent that isn't installed yet (no file at
`agents/<id>.md`) also refuses, pointing you at `install opencode
--global` first. Changed files get the same backup-first,
atomic-replace, verify-then-keep safety model as the installer itself,
including full rollback on any failure.

## Exit codes

- `0` — the kit is valid / the dry-run plan is clean / the command
  succeeded.
- `1` — the kit is invalid, or the command was refused for safety
  (a conflict, an unsafe environment, non-interactive input, or a
  write failure that was rolled back).
- `2` — a usage error (bad flags, missing `--global`, unknown
  subcommand), also returned when no kit source can be resolved: an
  unusable `--kit` path, an invalid packaged kit beside the
  executable, or no packaged kit with a current directory that is not
  a kit root.

## See also

- [Commit-PR runbook](commit-pr-runbook.md) — the operator-facing
  runbook (em português) for the task-scoped Git branch/commit/PR
  flow behind maestro's `commit-pr` grant, including what may and may
  not be promised about permission prompts on both hosts.
- [Composition model](design/composition-model.md) — how roles,
  skills, and this installer's generated output relate.
- [Decisions](design/decisions.md) — what about this installer is
  confirmed versus still open.
- `examples/opencode-demo/README.md` — a separate, hand-written,
  load-only OpenCode example that predates and is independent of this
  installer.
