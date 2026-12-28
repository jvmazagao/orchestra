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
  eight kit roles into eight OpenCode agents, and copies the selected
  starter skills from the fixed fourteen-skill catalog (`context-task`,
  `commit-pr`, `react`, `python`, `go`, `web-research`, `docs-research`,
  `papers-research`, `project-docs`, `project-init`, `no-ai-slop`,
  `security-api`, `security-web`, `security-mcp`).
  It does not expose a flag to rename an agent or add extra skills;
  the one selection
  surface — the `--skills` flag and the guided menu's prompt — is
  [cli/features/install.md](cli/features/install.md). `commit-pr`,
  the kit-authored task-scoped Git and pull-request
  workflow skill, is granted to the maestro alone: a
  per-task flow applied only on the user's explicit request, its
  steps spanning the task — the branch may be created from an
  agreed base before implementation begins, while the commit
  follows review and push and pull request follow completion —
  never speculatively, never part of the brief (context-task
  stays the single initial brief skill), and it routes an execution
  flow while
  granting nothing: each Git/PR shell call runs under the run's
  effective rules, and validation stays the user's (see below and
  [commit-pr-runbook.md](commit-pr-runbook.md)).
  `project-docs` is user-supplied and `project-init`, the
  target-repository setup skill, is kit-authored; neither is ever
  preloaded. `project-docs` grants nothing — no fixed role lists
  it, and the user opts in by invoking it by name in a session, an
  invocation that works only where that session's rules actually
  permit it. `project-init` is granted to the maestro alone, and
  only when the skill selection includes it — a permission, never
  an automatic load or execution, applied only when the user
  requests it in a session (detailed below). `no-ai-slop` is an upstream
  writing skill granted to the builder alone — a permission in the
  builder's skill allowlist for the writing tasks a task spec names,
  never an automatic invocation; see below.
- **Refuses on conflict instead of guessing.** If the existing global
  state is ambiguous or unsafe, the run is refused before anything is
  written. Existing assets follow fixed, user-confirmed rules instead
  of guesses: each of the eight global `agents/<id>.md` files is composed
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

## The eight agents and fourteen skills

The role → agent mapping is fixed in `internal/opencodeinstall/rolespec.go`:

| Role (kit source) | OpenCode agent | Mode | Granted skills |
| --- | --- | --- | --- |
| `roles/maestro.md` | `maestro` | `primary` | `context-task`, `commit-pr`, `project-init` |
| `roles/ranger.md` | `ranger` | `subagent` | none |
| `roles/designer.md` | `designer` | `subagent` | none |
| `roles/builder.md` | `builder` | `subagent` | `react`, `python`, `go`, `no-ai-slop`, `security-api`, `security-web`, `security-mcp` |
| `roles/scout.md` | `scout` | `subagent` | none |
| `roles/validator.md` | `validator` | `subagent` | none |
| `roles/sentinel.md` | `sentinel` | `subagent` | `security-api`, `security-web`, `security-mcp` |
| `roles/researcher.md` | `researcher` | `primary` | `web-research`, `docs-research`, `papers-research` |

`researcher` is composed as a **primary** agent — the kit's
independent interactive research principal, started by selecting the
researcher agent explicitly — while `default_agent` still names
`maestro` for sessions that have not chosen one (see "What gets
written" below). `scout` replaces the earlier researcher subagent as
maestro's read-only research child; `validator` is the newest maestro
child — a one-shot post-implementation verification delegate,
dispatched only after implementation has returned and maestro's
integration review. maestro's
subagent delegation covers `ranger`, `designer`, `builder`, `scout`,
and `validator` — never the researcher.

`validator`'s full v1 contract lives in `roles/validator.md`;
summarized here, not copied. Maestro hands it the original scope and
acceptance criteria, the changed files, the implementation's reported
evidence, and the known restrictions and policies — once, after
implementation has returned and maestro's integration review. It
derives the exact check list from those criteria plus a bounded
read-only discovery of what the repo itself declares — agent
instructions, Makefile targets and task runners, scripts, CI
configuration, rules, and the exceptions those rules state — which
are read-only leads to it, never executable authority: it never
executes a Markdown body, a script, or any artifact to discover or
perform a check, and it assumes no `make changed`-style umbrella,
`make lint`, or `make test` exists or covers everything — where
present, an umbrella is checked against the criteria, and the
opt-in checks the criteria or policies reach beyond the default
umbrella are included. It separates coverage from availability
(configured, partial, not located, or blocked), preserves the
repo's mandated entry points wherever they are effective — an absent
or conflicting wrapper is reported for the user's decision, never
bypassed — and where no checks are provisioned it invents none: the
uncovered criteria stay unverified, and provisioning missing
validation is a separately scoped, approved builder task, never a
validator edit. The
request from maestro is the approval, and the validator's shell is
allowed without a per-call prompt, except for destructive and
project-listed commands (e.g. `make migrate-reset`,
`make down-local-stack`), which stay denied. It states the list once,
runs it, and never edits. It never reads or changes `.env` files
(`.env.example` is safe to read), adds no declaration schema or
runner, makes no edits, and returns to maestro one verdict per check
— pass, fail, or not-checked, with the exact command, exit status,
and cited evidence, plus functional traceability to the acceptance
criteria — never a readiness claim; a check that is a human judgment
is reported as supported, uncertain, or not-tested instead, and a
finding is attributed to the change only with evidence (otherwise
undetermined — known debt cuts neither way). Maestro owns the fixes.

maestro's own grants pair `context-task` — the single initial brief
skill — with `commit-pr`, the kit-authored
task-scoped Git and pull-request workflow skill — the per-task
flow applied only on the user's explicit request, its steps
spanning the task: the branch may be created from an agreed base
before implementation begins, while the commit follows review
and push and pull request follow completion.
It is not a brief skill (context-task keeps that role alone): it
routes an
execution flow — review, stage, commit, push, PR — and grants
nothing: the maestro's generated shell carries a narrow, static
Git/PR allowlist on a broad ask base (detailed below), a
convenience this installer composes — never task enforcement,
never exhaustive argument validation, and never a promise the host
skips a prompt. Each Git/PR call still runs under the run's
effective rules, other project rules may still require approval
per call, and validation belongs to the user everywhere. The
operator-facing runbook is
[commit-pr-runbook.md](commit-pr-runbook.md). A third grant
completes the set: `project-init`, the kit-authored
target-repository setup skill, is granted to the maestro alone
and applied only on the user's explicit request, and it enters
the generated maestro allowlist only when the skill selection
includes it — never preloaded, nothing automatic (detailed
below).

Agents are written to `<global root>/agents/<id>.md`. The fourteen
starter skills (`context-task`, `commit-pr`, `react`,
`python`, `go`, `web-research`, `docs-research`, `papers-research`,
`project-docs`, `project-init`, `no-ai-slop`, `security-api`,
`security-web`, `security-mcp`) are copied
file-by-file from `skills/<id>/` in the kit into `<global
root>/skills/<id>/`; symlinks inside a skill directory are refused
rather than followed. A role that references a skill outside its
fixed frontmatter allowlist (for example, if `roles/ranger.md` grew
a `skills:` entry, or if any role tried to reference
`project-docs`, or if any role — maestro included — tried to
reference `project-init`) fails the install loudly instead of
silently dropping or honoring it. That frontmatter allowlist is
narrower than the generated runtime grants: the generated maestro
file may carry `project-init` in its runtime skill allowlist when
the selection includes it, but the maestro role's own frontmatter
may still name only `context-task` and `commit-pr` — the runtime
grant is composed by the installer's fixed mapping, never by the
role file.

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

`project-init` is the kit-authored target-repository setup skill,
copied for the same opt-in use: it prepares a new or existing
repository to work with the installed agents — confirming the
root, the stack, and the harness; discovering the repository's
own declared commands read-only; and writing the minimal local
instructions only after a human checkpoint approves the exact
file plan, create-vs-edit per file — preserving existing
instruction files and never scaffolding an application, running
checks, installing anything, or touching git. The maestro alone
is granted it, and only when the skill selection includes it — a
saved selection from before it existed keeps the older choice,
and adding it takes a rerun with a `--skills` value naming it.
The grant is a permission, not access on its own: it is never
preloaded, nothing executes it automatically, and the maestro
applies it only when the user requests it in a session — the
run's effective rules and the human checkpoint above stay
exactly as they are. No other role grants it, so for every other
agent invoking it by name works only where the session's own
rules actually permit the invocation, and a kit role that
references it in its frontmatter still fails the install
loudly.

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
orchestra install opencode --global --skills all
```

Until you package the CLI locally, the same commands run in source
form from a kit checkout: `go run ./cmd/agentsync install opencode
--global [--kit path] [--dry-run] [--skills selection]`.

`--skills` selects the starter skills explicitly (`all`, `none`, or a
comma-separated list of ids) and is parsed before any saved selection
is read. A saved selection never gains a skill the catalog later
adds — a machine that saved its choice before `project-init`
existed keeps that choice, and adding it takes a rerun with a
`--skills` value naming it. With neither an explicit choice nor a
saved selection, the default selects the whole current catalog. A
selection saved by an older kit that names a starter skill retired
from the catalog refuses the no-flag install and `models opencode`
alike; the recovery is a rerun with an explicit choice — `--skills
all`, for example — previewed first with `--dry-run`. The model prompts for new agents (below) are unchanged.
The full selection contract is
[cli/features/install.md](cli/features/install.md).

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

`models opencode` prompts for every one of the eight agents; `install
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
composed into the body: its verification section now delegates
post-implementation validation to the validator and allows a check to
run only where the project's effective rules permit — an allowance
this integration's operator rule supersedes outright, since here no
composed agent executes validation at all — and the
no-shell `ranger` and `designer`, and the `builder` whose
approval-gated shell is filesystem-only and never verification,
compose no checks either way.

`permissions` is emitted as an **ordered list** of
`{ "action": ..., "resource": ..., "effect": "allow" | "ask" | "deny" }`
entries, per OpenCode V2's documented schema
([opencode.ai/docs/agents](https://opencode.ai/docs/agents),
[opencode.ai/v2/docs/permissions](https://opencode.ai/v2/docs/permissions)):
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
  ask, `.env.example` allow), `shell` as an ordered group of
  entries — a broad `*` ask base, then allow entries for exactly
  eight literal command patterns, then, last, deny entries for
  their dangerous prefix forms (detailed below the list),
  `question` allow,
  `todowrite` allow — the only role granted it; every other role
  carries an explicit `todowrite` deny. Upstream v2.5.0 registers the
  `todowrite` tool only when `experimental.todo` is true — a flag
  separately required, never set by this global-only installer — so
  the allow applies once you enable the flag yourself, and no claim
  is made here about any current session. Skill allowlist
  `context-task`, `commit-pr`, and `project-init` — each granted
  only when the skill selection includes it (see the `--skills`
  contract above) — subagent allowlist `ranger,
  designer, builder, scout, validator`.
- **ranger**, **designer** (subagents): same read/glob/grep grant;
  `edit` deny, `shell` deny, no skills, no subagent delegation, no
  web.
- **builder** (subagent): same read/glob/grep grant; `edit` as an
  ordered group of entries — a broad `*` ask base, then allow
  entries for exactly the canonical global temporary directories,
  then, last, the `.env` posture re-stated after them — and
  `external_directory` as an ordered group of entries too, a broad
  deny base with allow entries for those same directories (both
  detailed below the list); `shell` ask —
  an approval-gated, filesystem-only shell inside the
  ownership maestro confirmed, never verification, and never
  granted for the temporary directories; skill allowlist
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

`external_directory` is denied for every role except two. The
researcher's is a flat `ask` — every outside-directory access
approval-gated — for the research-paper workflow that keeps its
interim draft at a temporary location outside the working
directory. The builder's is an ordered group of entries instead: a
broad `*` deny base, then allow entries for exactly the canonical
global temporary directories (detailed below the list), so every
other path outside the working directory stays denied. Neither the
researcher's asks nor the builder's temp-dir allows are a hard
per-file sandbox: an `ask` gates the action behind user approval,
but the researcher's rules are broad (`resource: "*"`) and cannot
pin which file or path an approved write covers — the draft, the
chosen destination, and the never-overwrite rules stay with the
role text (`roles/researcher.md`) and are behavioral, with the
agent halting and reporting when it cannot ensure them. The
builder's and the validator's `shell` asks are the same kind of
broad gate — not per-command enforcement: neither pins the exact
command nor enforces the role's per-call approval, and the
builder's temp-dir allows grant no shell at all, so the builder's
filesystem-only, ownership-contained, never-verification discipline
and the validator's approved-list-only discipline stay behavioral,
with the agent halting and reporting when it cannot ensure them.
`todowrite` is denied for every role other than maestro, and every
action not explicitly listed above falls back to the broad base
deny. Scout and researcher are the only roles with web access in
this mapping.

The maestro's `shell` entries, in full — emitted as consecutive
entries in the one ordered list: a broad `*` ask base first, then
allow entries for exactly eight literal command patterns —
`git status *`, `git diff *`, `git log *`, `git switch -c *`,
`git add *`, `git commit *`, `git push *`, `gh pr create *`, the
eligible commands of the task-scoped Git/PR flow, each ending in
` *`, which per V2's documented matching also covers the bare
command — then, last because the last matching entry wins, deny
entries for the dangerous prefix forms of those same commands:
`git push --force *`, `git push --force-with-lease *`,
`git push -f *`, `git push --mirror *`, `git push --delete *`,
`git push --no-verify *`, `git commit --amend *`, and
`git commit --no-verify *`. There is no `git *` or `gh *` wildcard
and no generic shell allow. The allows are a static convenience
only — broader than any single task's authorization, never task
enforcement, and never a promise the host skips a prompt: every
prompt the runtime raises is honored, and other project rules may
still require approval per call. The denies are prefix-shaped, not
exhaustive argument validation — a dangerous flag reordered past
other arguments (a trailing `--force`, say) is not caught by them —
so the role text's Never list, the task's own authorization, and
the operator's rules remain the real boundary, and branch
deletion, reset, clean, and every other unlisted command stay on
the broad ask base. An installation from an older version of this
kit keeps its old bytes until you explicitly reinstall; a session
already running never changes on its own.

The builder's temp-dir entries, in full. Their candidate
directories are fixed and computed at INSTALL time: the
conventional shared `/tmp`, then the canonical temporary directory
the host reports (`os.TempDir()`, already expanded by the Go
runtime — never a literal `$TMPDIR` string), each made absolute and
cleaned, then resolved through symlinks best-effort (on macOS this
canonicalizes `/tmp` to `/private/tmp`; a candidate that cannot be
resolved keeps its cleaned absolute form), de-duplicated in
first-seen order, with no `/` fallback. The `edit` entries are a
broad `*` ask base, then allow entries for exactly those
directories as `<dir>/*` — only paths under them match; the bare
directory does not — then, after those because the last matching
entry wins, the `.env` posture re-stated: V2's `*` matches `/`, so
an absolute path under a temporary directory still matches the
`*.env` patterns, keeping `.env` approval-gated (and
`.env.example` plain allowed) everywhere, temporary directories
included. The `external_directory` entries are a broad `*` deny
base, then allow entries for the same `<dir>/*` keys, so every
other path outside the working directory stays denied. These
allows are a permission to save the user-requested output file
there through the file tools — not a write-only sandbox, and not
authority over the directory: `read`/`glob`/`grep` were already
allowed everywhere, so the allows cannot make the location
read-free; the permission patterns cannot technically separate a
deletion from any other edit under those directories; and the
`shell` entries stay a flat ask with no temp-dir allow, so
execution there is never granted, only ever approval-gated.
Unrelated files there stay off-limits, the `<dir>/*` pattern cannot
pin the one output file the task names, and no file there is
overwritten absent authorization — all of that stays with the role
text (`roles/builder.md`) and is behavioral, with the agent
halting and reporting when it cannot ensure it. The directories
are computed at install time only: changing the process `TMPDIR`
afterwards does not update an already-installed agent, an
installation from an older version of this kit keeps its old bytes
until you explicitly reinstall, and a session already running never
changes on its own.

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

**If any of the eight global agent files already exists, it is not a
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

This is the fixed, user-confirmed rule for every one of the eight agent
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
and the rule covers all fourteen starter skills, `project-docs`,
`project-init`, and `no-ai-slop` included. A skill directory the catalog no longer names —
one left by an older kit — is likewise never read or removed by this
command; the generated agents stop granting it, which narrows what
this kit writes, not a runtime revocation of files already on disk.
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
  the planned replacements below: any of the eight existing global agent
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
  of the eight `agents/<id>.md` targets.
- A symbolic link, a regular file, or any other non-directory entry at
  a starter skill path (`skills/<id>`). A real existing skill directory
  is not a conflict — it is preserved untouched.
- Both `opencode.json` and `opencode.jsonc` present at once — the
  installer refuses to guess which one OpenCode actually reads.
- The global config's `agents` object, or its legacy singular `agent`
  object, already defining one of the eight fixed IDs.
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
  and warns when one of the eight fixed IDs is already defined there —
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

This prompts for a new model choice for all eight agents the same way a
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
