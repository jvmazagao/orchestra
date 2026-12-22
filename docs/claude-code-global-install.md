# Installing agent-kit into Claude Code (user-level, opt-in)

This is a how-to and runbook for `orchestra install claude`: the
command that composes this kit's fixed roles and starter skills into
[Claude Code](https://code.claude.com/docs/en/sub-agents)'s user-level
(global) configuration. It is implemented in `internal/claudeinstall`
and wired into `cmd/agentsync/main.go`. Two invocation forms: the
packaged form `orchestra install claude --global`, once you have
packaged the CLI locally and put its directory on `PATH` (see the
repository README), or the source form `go run ./cmd/agentsync install
claude --global`, run from a kit checkout, until then. Run `orchestra
help` (source form: `go run ./cmd/agentsync help`) for the exact,
current usage text.

Nothing here runs automatically. You opt in by running the command
yourself.

## What this does and does not do

- **User-level only.** It writes to the Claude Code user root
  (`~/.claude`): agents to `~/.claude/agents/<id>.md` and skills to
  `~/.claude/skills/<id>/`, the documented locations of user agents
  and personal skills. It never writes project-level `.claude/`
  configuration; a project directory is only checked read-only, to
  warn about precedence (see below).
- **A fixed mapping, not a generator.** The installer composes exactly
  seven kit roles into seven Claude Code agents, and copies the
  selected starter skills from the fixed ten-skill catalog
  (`context-task`, `commit-pr`, `react`, `python`, `go`,
  `web-research`, `docs-research`, `papers-research`, `project-docs`,
  `no-ai-slop`) — it does not expose a flag to rename an agent or add
  extra skills; the one selection surface is the documented `--skills`
  flag and the guided menu
  ([cli/features/install.md](cli/features/install.md)). `commit-pr`,
  the kit-authored task-scoped Git and pull-request workflow skill,
  is preloaded for the maestro alone, an actual grant through the
  documented `skills` field: the per-task
  flow applied only on the user's explicit request, its steps
  spanning the task — the branch may be created from an agreed
  base before implementation begins, while the commit follows
  review and push and pull request follow completion —
  never speculatively, never part of the brief, and it routes an
  execution flow while granting
  nothing (each Git/PR call runs under the session's effective
  permission rules; validation runs only through the validator). The
  kit's
  user-supplied `project-docs` (see
  [skills/README.md](../skills/README.md)) is copied for your own
  opt-in use — `references/` subdirectory included — and grants
  nothing: no fixed role lists it, nothing preloads it, and a kit
  role that references it fails the install loudly. `no-ai-slop` is
  an upstream writing skill that this install
  grants to no one through frontmatter and never preloads: the
  builder's tools line carries the skill-invocation tool as a
  coarse availability bound — it can technically invoke any
  installed skill — and the builder's generated boundaries bound its
  use behaviorally, the writing skill only for the writing tasks the
  reconciled task spec names. (The OpenCode installer copies the
  same ten skills the same way — there `commit-pr` is granted in
  maestro's skill allowlist,
  and `no-ai-slop` is granted
  in the builder's skill allowlist; see
  [Installing into OpenCode](opencode-global-install.md).)
- **Best effort against existing state, hard on the kit.** The fixed
  mapping is a prerequisite, not a best-effort surface: an invalid kit,
  or a kit that cannot compose the seven roles and ten starter skills
  (a missing role, a missing starter skill, a symlinked skill source,
  a role granting a skill outside its mapped set), refuses the whole
  run before anything is written. Against EXISTING user-level state the
  install is best-effort, by explicit user choice ("install, best
  effort, do not fail"): a safe, cleanly identified collision is
  backed up and replaced; an unsafe or ambiguous one is skipped and
  left untouched with its reason reported per item. A run that wrote
  and verified all seven agents and all ten skills reports
  "install complete"; anything else reports **PARTIAL / INCOMPLETE**
  with the installed and skipped lists — and still exits 0, per that
  same user choice. Failures DURING the writes are not best-effort:
  they exit nonzero, roll back this run's new files, and restore every
  pre-existing path from its backup. In particular,
  `~/.claude/settings.json` is never read and never modified — not to
  add permissions, not to change a permission mode, not to register
  anything.
- **Agents are identified by name, scanned recursively.** Claude Code
  scans user agents recursively and identifies an agent by its
  frontmatter `name`, not its filename. The installer matches that
  exactly: before writing anything it scans `~/.claude/agents`
  recursively, read-only and never following symlinks. A same-name
  definition anywhere in that tree — nested or not, whatever its
  filename — collides with the install exactly like the flat
  `~/.claude/agents/<id>.md` target does, and a safe regular readable
  file in either place is backed up IN PLACE: renamed to a unique
  sibling whose suffix is never `.md`, so Claude Code's recursive scan
  never parses the backup as a duplicate definition, and the kit's
  agent is then written, leaving exactly one definition of the name.
  A file at one agent's target that carries a different mapped name
  is backed up exactly once, by the agent whose target it occupies,
  and that name's agent installs fresh — or is skipped, when the
  path owner is itself skipped, so a name is never left defined
  twice.
  An entry whose identity cannot be read safely (unreadable,
  malformed frontmatter, no usable `name`, or a symlink) skips EVERY
  agent — which of the seven names such an entry defines is unknowable
  without following or reading it, so no agent name is claimed while
  any identity is unknown — and a mapped name defined at multiple
  paths skips only that one agent. Skip messages quote no file
  content. The scan is conditional on a safe anchor: it runs only
  after the home directory and `~/.claude` are verified to be real
  directories — when either is a symlink or non-directory, nothing
  below the unsafe anchor is read at all, the whole install is
  skipped, and the skip reason names only the unsafe anchor, so an
  unrelated tree behind a symlink is never read and its file names
  never reach the output.
- **Non-interactive.** There is no model prompt. Claude Code's
  documented sub-agent frontmatter supports `model: inherit`, so every
  freshly generated agent carries it: each agent runs on the model of
  the session that invokes it. No model is enumerated, and no fake
  `claude models`-style listing is attempted (none is documented). The
  one model decision the installer ever honors is yours, read back
  from your own file: when replacing an existing same-name agent file
  at a managed target, it preserves that file's valid `model`
  selection verbatim — `inherit` or a concrete Claude Code model
  identifier — and refreshes every other field; a missing, malformed,
  or unsafe model value is never guessed past (that agent alone is
  skipped, the file left untouched; see Conflicts below).
- **No default agent.** Claude Code documents no equivalent of
  OpenCode's `default_agent`, so this installer never configures one.
  Every session starts with an explicit agent choice — for example
  `claude --agent maestro`, or `claude --agent researcher` for the
  kit's independent research principal (the researcher is invoked
  directly by the user, never as a maestro child).

## Requirements

- A validated kit (`orchestra validate` passes — source form `go run
  ./cmd/agentsync validate` until you package the CLI locally). The
  installer re-validates the kit before doing anything else; an
  invalid kit installs nothing.
- The `claude` CLI installed if you want to *use* the agents
  afterwards. The installer itself never invokes the `claude` binary
  and never inspects your existing `~/.claude` configuration beyond
  deciding per item what to do with it (replace after a backup, or
  skip and leave untouched), scanning agent identities read-only,
  and emitting warnings.

## The seven agents and ten skills

The role → agent mapping is fixed in `internal/claudeinstall/install.go`:

| Role (kit source) | Claude Code agent | Frontmatter `tools` | Preloaded `skills` |
| --- | --- | --- | --- |
| `roles/maestro.md` | `maestro` | *(omitted — all tools available)* | `context-task`, `commit-pr` |
| `roles/ranger.md` | `ranger` | `Read, Grep, Glob` | none |
| `roles/designer.md` | `designer` | `Read, Grep, Glob` | none |
| `roles/builder.md` | `builder` | `Read, Grep, Glob, Edit, Write, Bash, Skill` | none |
| `roles/scout.md` | `scout` | `Read, Grep, Glob, WebFetch, WebSearch` | none |
| `roles/validator.md` | `validator` | `Read, Grep, Glob, Bash` | none |
| `roles/researcher.md` | `researcher` | `Read, Grep, Glob, WebFetch, WebSearch, Write` | `web-research`, `docs-research`, `papers-research` |

Per Claude Code's documented frontmatter semantics, the `tools` line
is an explicit allowlist and omitting it leaves every tool available —
so maestro, generated without a `tools` line, keeps Claude Code's
default toolset, while the six non-maestro agents are bounded to
exactly the tools listed. maestro's `skills` line preloads exactly
`context-task` and `commit-pr` through the
documented per-agent
skills field — explicit, actual grants for maestro (`commit-pr` is
the per-task Git/PR workflow, applied only on the user's explicit
request and spanning the task — the branch may be created from an
agreed base before implementation begins, while the commit follows
review and push and pull request follow completion — never part of
the brief that
context-task alone assembles, and it grants nothing and never runs
validation). The researcher — the kit's
independent interactive research principal, invoked directly by the
user (`claude --agent researcher`) and never a maestro child —
preloads exactly its three research skills (`web-research`,
`docs-research`, `papers-research`), likewise actual grants. The
scout — maestro's read-only research child — keeps the plain
read+web allowlist (`Read, Grep, Glob, WebFetch, WebSearch`); the
validator — maestro's one-shot post-implementation verification
child, dispatched only after implementation has returned and
maestro's integration review — is
bounded to read+Bash (`Read, Grep, Glob, Bash`) with no skills,
while
the researcher is bounded to read+web+write (`Read, Grep, Glob,
WebFetch, WebSearch, Write`): the extra `Write` exists for its
research-paper workflow's own file writes (the interim draft kept
outside the project and the final paper at the destination the user
chose — `roles/researcher.md` states that workflow), with `Edit`
and `Bash` both absent, so both role texts' read-only shell promises
are unsupported under this mapping (the caveats below), and the
`Write` itself is only an availability bound — it can neither pin
the path a write lands on nor itself ask anyone's approval, so the
workflow's approval, destination, and never-overwrite rules remain
behavioral, with the agent halting and reporting when it cannot
ensure them. No
other agent preloads anything, and the stack skills
(`react`, `python`, `go`) are preloaded for no one.

`validator`'s full v1 contract lives in `roles/validator.md`;
summarized here, not copied. Maestro hands it the original scope
and acceptance criteria, the changed files, the implementation's
reported evidence, and the known restrictions and policies — once,
after implementation has returned and maestro's integration review.
It derives the exact check list from those criteria plus a bounded
read-only discovery of what the repo itself declares — agent
instructions, Makefile targets and task runners, scripts, CI
configuration, rules, and the exceptions those rules state —
read-only leads, never executable authority: it never executes a
Markdown body, a script, or any artifact to discover a check, and
it assumes no `make changed`-style umbrella, `make lint`, or `make
test` exists or covers everything — where present, an umbrella is
checked against the criteria, and the opt-in checks the criteria
or policies reach beyond the default umbrella are included. It
separates coverage from availability (configured, partial, not
located, or blocked), preserves the repo's mandated entry points
wherever they are effective — an absent or conflicting wrapper is
reported for the user's decision, never bypassed — and where no
checks are provisioned it invents none: the uncovered criteria
stay unverified, and provisioning missing validation is a
separately scoped, approved builder task, never a validator edit.
It states the entire exact list
once for the record — no conversational approval gate; maestro's
request is the authorization — and the stated list is not shell
authorization: whether a command runs at all, and whether anyone is
asked first, follow the session's existing permission rules, which
the stated list never overrides. It runs the stated checks and only
where the project's effective rules allow, never
reads or changes `.env` files (`.env.example` is safe to read),
adds no declaration schema or runner, makes no edits, and returns
to maestro one verdict per check — pass, fail, or not-checked,
with the exact command, exit status, and cited evidence, plus
functional traceability to the acceptance criteria — never a
readiness claim; a check that is a human judgment is reported as
supported, uncertain, or not-tested instead, and a finding is
attributed to the change only with evidence, otherwise
undetermined. Maestro owns the fixes. Under this integration's
operator rule validation runs only through the validator on
maestro's request (the caveats below): it states its check list
once for the record and runs it without a conversational approval
gate — every prompt the runtime raises is honored — and where the
operator's effective rules reserve execution for the user, it hands
the user the exact commands and interprets the results the user
supplies; maestro and builder never run validation themselves.

`commit-pr` (`skills/commit-pr/SKILL.md`), also preloaded for
maestro, is kit-authored and different in kind from the brief: it is
the per-task
Git and pull-request workflow, applied only on the user's explicit
request, its steps spanning the task — the branch may be created
from an agreed base before implementation begins, while the commit
follows review and push and pull request follow completion. It
routes an execution flow — and grants
nothing: whether a Git/PR call runs, and whether anyone is asked
first, follow the session's existing permission rules (no bypass is
ever written), and validation runs only through the validator
everywhere. Its
authorization is task-scoped: it covers exactly the one task the
request names, never a later task, session, or subagent call. The
operator-facing runbook (em português) is
[commit-pr-runbook.md](commit-pr-runbook.md).

The role bodies are preserved verbatim; two generated additions follow
each body (see "What gets written"): a fixed "Availability
boundaries" note on every agent, and a harness-specific note on
exactly five agents — maestro, scout, the researcher, the builder,
and the validator (see
"Validation runs through the validator" and the caveats below).

Agents are written to `~/.claude/agents/<id>.md`. The ten
starter skills (`context-task`, `commit-pr`, `react`,
`python`, `go`, `web-research`, `docs-research`, `papers-research`,
`project-docs`, `no-ai-slop`) are
copied file-by-file from `skills/<id>/` in the kit into
`~/.claude/skills/<id>/`, including files nested in real
subdirectories — `project-docs` arrives whole, its `references/`
subdirectory included — each with its source permissions preserved;
each skill must carry its `SKILL.md` at the directory root — a
nested one does not satisfy that — and a skill directory that is
itself a symlink, like any symlink inside one, is refused rather
than followed. A skill directory under `~/.claude/skills` that the
catalog no longer names — one left by an older kit — is never read,
moved, or removed by this command; the generated files stop carrying
retired skills, which narrows what this kit writes, not a runtime
revocation of files already on disk. A role that references a skill outside its mapped
set — any skill for ranger, designer, builder, scout, or
validator; anything other than `context-task` and `commit-pr` for
maestro; or
anything other than the three research skills for researcher —
fails the install loudly instead of being silently dropped or
misrepresented. The builder is no exception: its mapped set is
empty under this installer, so a kit builder role that references
`no-ai-slop` — or any other skill — in its frontmatter still
refuses the install. That closed rule is what keeps
`project-docs` ungranted: it is outside every role's mapped set,
so a kit role referencing it refuses the install, and the user
opts in by invoking it by name in a session. `no-ai-slop` is kept
ungranted the same way — nothing preloads it and no frontmatter
`skills` field lists it — and that refusal costs the builder
nothing at runtime, because its use of the skill needs no
frontmatter at all: the builder's tools line carries the
skill-invocation tool as a coarse availability bound, and its
generated boundaries bound that use behaviorally to the writing
tasks the task spec names (see the guardrail caveats below).

## Running the install

```sh
orchestra install claude --global
orchestra install claude --global --kit /path/to/kit
orchestra install claude --global --dry-run
orchestra install claude --global --skills all
```

Until you package the CLI locally, the same commands run in source
form from a kit checkout: `go run ./cmd/agentsync install claude
--global [--kit path] [--dry-run] [--skills selection]`.

`--skills` selects the starter skills explicitly (`all`, `none`, or a
comma-separated list of ids) and is parsed before any saved selection
is read; the command stays non-interactive throughout. A selection
saved by an older kit that names a starter skill retired from the
catalog refuses the no-flag install — the recovery is a rerun with an
explicit choice such as `--skills all`, previewed first with
`--dry-run`. The full selection contract is
[cli/features/install.md](cli/features/install.md).

`--global` is required — it is the only supported scope, stated
explicitly so a future project-scoped mode is never assumed. `--kit`
follows the CLI's shared kit-source resolution: an explicit `--kit`
path always wins and never falls back; without one, the default is
the packaged kit beside the `orchestra` executable, else the current
directory when it is itself a kit root. `--dry-run` runs the same
checks, prints the full plan (including every warning) with each
item's action — create, replace-with-backup naming the exact backup
path, or skip with its reason — and writes nothing; it takes no
backups either, so it is safe to point at live state. It also
announces up front whether a real run over that exact state would be
PARTIAL / INCOMPLETE — so run it before the real install. Because the
command is non-interactive, a dry-run is safe to run from scripts and
CI. A real run over the same state performs exactly what the dry-run
announced.

## What gets written

Each generated agent file has YAML frontmatter with, in this order:

- `name` — the fixed role ID (`maestro`, `ranger`, …).
- `description` — the kit role's own `description`, reused verbatim.
- `tools` — only for the six non-maestro agents; the exact allowlist
  from the table above. maestro omits the line.
- `skills` — only for maestro and the researcher: `context-task`
  and `commit-pr` for maestro, and `web-research`,
  `docs-research`,
  `papers-research` for the researcher — the documented per-agent
  preload, an actual grant each.
- `model` — `inherit` on every fresh compose, Claude Code's documented
  value that runs the agent on the invoking session's model. On a
  replace, this is the ONE field carried over from the existing
  file: when the file at the agent's own managed target
  (`~/.claude/agents/<id>.md`) declares that same agent's name, its
  valid model selection — `inherit`, or a concrete Claude Code model
  identifier you set — is preserved verbatim and every other field
  above is composed fresh from the kit. The installer never selects a
  model for you and never enumerates Claude's model set; an existing
  file whose model selection is missing, malformed, or unsafe is
  skipped, never silently replaced (see Conflicts below).

Nothing else is written into the frontmatter: no neutral kit role
fields (`model_tier`, `capabilities`) leak through, and no
OpenCode-style `permissions` list is emitted — the schema is Claude
Code's own. The role body follows verbatim, then:

- a fixed **"Availability boundaries noted by this generated file"**
  section stating, in the generated artifact itself, that the `tools`
  line is an availability bound (not a security sandbox), that no
  permission mode is set and `bypassPermissions` is never written, and
  that permission prompts happen only where the session's existing
  settings permit them — no particular prompting behavior is
  guaranteed. Its skills bullet is role-aware: ranger, designer,
  scout, and validator read that they can neither invoke installed
  skills as skills nor were granted any (the files stay readable as
  plain text); the builder reads its own bullet — its tools line
  includes the skill-invocation tool and preloads nothing, so no
  skill is granted by frontmatter, the tool can invoke ANY
  installed skill, and which skills it may actually use is
  behavioral: a skill is invoked only as the task spec grants it,
  the writing skill `no-ai-slop` only for the writing tasks the
  spec names; maestro reads that its preload is an actual grant and
  that installed-but-unpreloaded skills remain invocable from
  maestro — treating those as grant-only is maestro's discipline, not
  a technical restriction; the researcher reads that its three
  research-skill preloads are actual grants for it, arrived through
  the same documented `skills` field.
- a **harness-specific note** on exactly five agents (below): the
  maestro validation override; the no-shell caveats carried by the
  scout and the researcher, each routing the task's checks to the
  validator (the researcher's note adds its paper workflow's
  write caveat); the builder's per-call filesystem-shell caveat
  (every filesystem command still needs the user's explicit
  approval, no carryover, inside maestro-confirmed ownership only,
  never verification); and the validator's conditional-`Bash`
  caveat, which keeps the stated list under the session's
  permission rules.

The kit's `AGENTS.base.md` is deliberately not composed into the body,
mirroring the OpenCode installer: its verification section delegates
post-implementation validation to the validator, which states the
applicable list once for the record and runs the stated checks where
the project's effective rules allow — the same contract the operator
rule below states for this harness, routing all validation through
the validator and letting no other agent execute a check. ranger,
designer, scout, and the researcher are all generated without a shell
tool; the builder's and the validator's `Bash` are coarse availability
bounds, and each one's appended note bounds how it may be used for
this harness (the caveats below).

Explicitly **never** written by this command:

- `~/.claude/settings.json` (or any other settings file) — never read,
  never modified.
- Any permission mode, permission rule, hook, or MCP configuration.
- Any default-agent setting (none is documented to exist).
- Any file under a project's `.claude/`.

## Validation runs through the validator (operator rule)

No role other than the validator is instructed by the neutral kit's
role texts to run checks itself: `roles/maestro.md` runs no checks
and, after the builder returns and its own integration review,
delegates the post-implementation validation assessment once to the
validator — the one role that may execute a check, and only where
the project's effective rules allow. **For this Claude Code integration the
operator rule routes ALL validation through the validator.** No
other installed agent — maestro included, and not via a delegated
sub-agent either — executes Bazel, Gazelle, format, lint, tests, or
any wrapper or Make target that invokes them.

The boundary is stated in the generated artifacts themselves: the
generated maestro file carries an appended **"Harness-specific
override: validation runs through the validator"** section that
restates the role text's own delegation — validation assessment goes
to the validator, and maestro's verification duties stay read-only
(reviewing work products, deciding next actions from per-check
findings) — and adds, for this harness, the overriding boundary:
maestro never runs validation itself; it asks the validator to run
all necessary validations, which states its check list once for the
record and runs it without asking permission — no conversational
approval list stands between the dispatch and the run; every prompt
the runtime raises is honored — and, where the operator's effective
rules reserve execution for the user, hands the user the exact
commands and interprets the results the user supplies; never editing,
never running destructive or project-listed commands, and never
touching `.env`. The generated scout and
researcher files each carry the same rule alongside a no-shell caveat:
neither agent is generated with a
shell tool, so each role text's read-only shell promise is
unsupported here (the caveats below). The generated validator file
carries the same rule alongside its conditional-`Bash` caveat: the
`Bash` in its tools line is a coarse availability bound only —
whether a command can run at all, and whether anyone is asked
first, follow the session's existing permission rules, so the
stated list never overrides them — and under this operator rule the
validator runs the task's checks itself where the session's rules
allow, stating the whole list once for the record without a
conversational approval gate, never editing, never running
destructive or project-listed commands, never touching `.env`, and
handing the user the exact commands with interpreted user-provided
results only where the operator's effective rules reserve execution
for the user. The
generated builder file carries the same rule alongside its per-call
`Bash` caveat: the `Bash` in its tools line is a coarse availability
bound only — whether a command can run at all, and whether anyone is
asked first, follow the session's existing permission rules, so no
approval ever carries over and no particular prompting behavior is
guaranteed — while the role's own rules bind exactly as written: the
user's explicit approval for EACH filesystem command before running
it, every touched path — source, destination, and every recursively
covered descendant — inside the ownership maestro confirmed, a halt
and report when no explicit approval is possible or a touched path
cannot be determined exactly, and never a script, test, lint,
format, network access, Bazel, or any wrapper that invokes them. The
neutral
role files themselves are preserved verbatim and untouched — this is a
harness-specific, prompt-level override layered on top, and that is
exactly what it claims to be: a documented instruction that wins for
this harness, not a rewrite of the kit and not a technical enforcement
mechanism.

The same operator rule prevails over any skill's own suggested
validation steps: the kit's user-supplied `project-docs` skill, for
example, suggests running the project's evals (its check mode) and an
OKF validator (its checklist) — wherever that skill is in use, those
runs go to the validator, which executes them where the session's
rules allow and, where the operator's effective rules reserve
execution for the user, hands the user the exact commands and
interprets the results the user supplies; no other installed agent
executes them. (This
installer copies `project-docs` as an ungranted, never-preloaded,
opt-in-only starter skill; see "What this does and
does not do".)

## The guardrail policy — and exactly what it does and does not enforce

This install encodes the user-approved **limited guardrail policy**.
It is stated here precisely because it is a policy, not a security
claim:

- **maestro keeps Claude Code's default tools.** Its frontmatter omits
  the `tools` line, so every tool available to the session is
  available to maestro. The kit's role text says maestro should not
  edit files itself; under this policy that discipline is
  **behavioral, not technical** — the generated maestro *can* edit,
  and the kit does not claim otherwise. Likewise the role bodies'
  statement that builder runs no verification has no tool gap to
  lean on: the generated builder carries `Bash` for its role's
  approval-gated, filesystem-only shell — itself only a coarse
  availability bound, not a sandbox — so the no-verification limit
  rests entirely on the operator rule and the builder's appended
  note, both behavioral.
- **Non-maestro agents are bounded by availability.** ranger and
  designer get the read-only tools (`Read, Grep, Glob`); the scout
  gets the read+web allowlist (`Read, Grep, Glob, WebFetch,
  WebSearch`) and the researcher read+web+write — the same list plus
  `Write`, which serves its paper workflow's own file writes; when
  the host environment does not offer the web tools, they are
  simply not available — with **no `Bash`** and no shell tool for
  either. The researcher's `Write`, like every tools line, is a
  coarse availability bound: it cannot pin which path a write lands
  on, and it does not itself prompt per access, so the workflow's
  approval, destination, and never-overwrite rules stay behavioral,
  with the agent halting and reporting when it cannot ensure them.
  builder gets read+edit+Bash+Skill (`Read, Grep, Glob, Edit, Write,
  Bash, Skill`) — its `Bash` backs the role's
  approval-gated, filesystem-only shell as a coarse availability
  bound: it neither pins the command, the touched paths, nor the
  per-call user approval, so it is never a sandbox, and never
  verification; its `Skill`, the skill-invocation tool, is likewise
  a coarse availability bound and never a grant — nothing preloads
  for the builder and the tool can technically invoke any installed
  skill, so the generated boundaries state that honestly and bound
  its use behaviorally to the skills the task spec grants, the
  writing skill `no-ai-slop` only for the writing tasks the spec
  names; the validator gets
  read+Bash (`Read, Grep, Glob, Bash`) with no web, no edit, and no
  skill-invocation tool. Its `Bash` is likewise a coarse availability bound:
  it neither pins the command nor enforces the stated-list
  contract, so the validator's stated-list, run-where-allowed
  discipline stays behavioral, and the operator rule above still
  routes all validation through the validator.
- **Tool lists are availability bounds, not security isolation.**
  Claude Code sub-agents inherit the parent session's permission
  rules; there is no reliable per-sub-agent sandbox, and this kit does
  not claim one. No particular prompting behavior is guaranteed
  either: permission handling follows the session's existing settings,
  so prompts happen only where those settings permit them, and
  pre-existing tool restrictions — including ones that can bypass
  prompts — may narrow or widen what these agents can do. Unknown MCP
  servers, hooks, managed or project or user settings, `--agents`
  overrides, and any other agents present on the machine can add to or
  override behavior at runtime.
- **Skills: installed is not the same as granted — for maestro and
  the researcher it is reachability plus actual grants, and for the
  builder reachability plus behavioral discipline.** Copying
  `react`, `python`, and `go` into `~/.claude/skills` makes them
  *discoverable* by any Claude Code session whose toolset includes the
  skill tool. maestro retains the skill-invocation tool and **can
  invoke any installed skill**; only `context-task` and `commit-pr`
  are actually
  preloaded (granted) to it, so "stack-skill grants come only from the
  reconciled task spec" is maestro's behavioral discipline, not a
  technical bound this install enforces. The builder carries the
  skill-invocation tool with nothing preloaded: it can technically
  invoke any installed skill — reachability stated honestly in its
  generated file — and its grants stay behavioral the same way
  maestro's do, the writing skill `no-ai-slop` used only for the
  writing tasks the reconciled task spec names. The researcher cannot
  invoke installed skills as skills (no skill tool in its allowlist),
  but its three research skills arrive through the documented `skills`
  preload — actual grants for it, per the same mechanism as maestro's
  `context-task`. ranger, designer, scout, and validator cannot
  invoke installed skills as skills at all (no skill tool in their
  allowlists) — though
  no exact skill isolation is claimed either: an agent holding `Read`
  can still open a `SKILL.md` as a plain file, and the session that
  owns a sub-agent can always read skills itself.
- **The scout's and the researcher's shell promises are unsupported
  here.** Both role texts describe read-only shell investigation;
  this mapping grants neither agent a shell tool (`Bash`), so that
  part of each role text is unsupported under this guardrail. Each
  generated file says so explicitly: the scout's note directs
  maestro to other means (its own session, another role, or the
  user) instead of expecting the scout to run commands, and the
  researcher's note — never referring to maestro or to being
  anyone's child, because the researcher is independent and
  user-invocable — says the same to whoever invoked it, the user
  included. The researcher's note also carries its paper workflow's
  own caveat: the draft and the paper are never written, read back,
  updated, formatted, or validated through the shell, and the
  `Write` in its tools line is a coarse availability bound — it can
  neither pin the path a write lands on nor itself ask anyone's
  approval — so the role text's rules (the draft workflow covered
  by the user's standing pre-approval — no additional conversational
  per-access question, with the run's own runtime permission prompts
  still obeyed normally — and approval before the final write, which
  never overwrites an existing file) bind behaviorally, and the agent
  halts and reports when it cannot ensure them.
- **No permission-mode claims.** This installer writes no
  `permissionMode` for any agent. Claude Code's default behavior
  applies. Writing `permissionMode: default` would change nothing
  about the parent's deny rules, so nothing is written and nothing is
  claimed.

The installer's own tests check that the files it writes are
syntactically well-formed, decode to the intended frontmatter, and
that the write/rollback behaviors hold — they do not run Claude Code
itself, so no claim is made here about having observed real Claude
Code enforcing these bounds at runtime. Full production parity with
the neutral kit is likewise not claimed: the documented gaps above
(scout and researcher shell, agent-run verification) are exactly the
deltas.

## Precedence and overrides

Per Claude Code's documented precedence (managed policy, then the
`--agents` flag, then project-level configuration, then user-level
configuration, then plugins), several things can override or extend
this install. None of them are modified by this installer; they are
surfaced as warnings where they can be detected cheaply:

- **Project agents.** A project's `.claude/agents/` tree takes
  precedence over user-level agents of the same name for sessions
  started in that project — and Claude Code scans it recursively by
  frontmatter name, so this installer scans it the same way,
  read-only, never following symlinks — but only when the project's
  `.claude` itself is a real directory: a symlinked or non-directory
  `.claude` is never resolved, nothing behind it is read, and one
  warning says exactly that. Running the install from inside
  a project that defines one of the seven names anywhere in that tree
  warns about it; an entry that cannot be scanned safely is warned
  about as undetectable rather than guessed past.
- **Project settings.** A project's `.claude/settings.json` (and
  `settings.local.json`) apply to sessions in that project and take
  precedence over user-level configuration; their existence is warned
  about, never modified.
- **User settings.** An existing `~/.claude/settings.json` is never
  read or modified; its permission rules, hooks, and MCP servers apply
  to Claude Code sessions and sub-agents alike and may override or
  extend this install. Review it yourself before relying on the kit.
- **Plugins.** A `~/.claude/plugins` directory may contribute agents,
  skills, and MCP servers that add to or override this install's
  behavior; its existence is warned about, never modified.
- **Managed policy.** Enterprise/managed settings outrank everything
  here; this installer neither reads nor modifies them.
- **The standing boundary of the check.** Only the current working
  directory's project configuration is inspected, read-only. Project
  `.claude` configuration elsewhere — parent directories, other
  projects — plus the `--agents` flag and managed policy are not
  detectable from here, and every real run says so in its warnings.

## The builder's temporary-output exception (manual, user-only here)

The neutral builder role carries a narrow, user-requested
temporary-output exception (`roles/builder.md`): exactly the output
file the task names may be saved under the canonical global
temporary directories, through the file tools — never the shell —
with no execution there, deletion only as its own separately
approved task, no unrelated files, and no overwrite absent
authorization. Under Claude Code this installer composes **no
technical rule for it**: no `permissions` list is ever emitted (the
schema is Claude Code's own), and the `Edit`/`Write` in the
builder's tools line are coarse availability bounds that cannot pin
a path — so the exception arrives through the role body, verbatim,
and is purely behavioral. Whether a write outside the working
directory can happen at all, and whether it prompts, follow the
session's existing permission settings, which this installer never
reads and never modifies; a builder that cannot make the write
halts and reports, exactly as its role text says.

If you want a technical carve-out, it is yours to write by hand, in
your own settings — never an agent's edit, never this installer's.
Claude Code's documented permission rules
([permissions](https://code.claude.com/docs/en/permissions),
[settings](https://code.claude.com/docs/en/settings)) support a
narrow shape: an `Edit` rule naming the path, for example
`Edit(//tmp/**)` in your own settings file. Three honest warnings
before you copy anything:

- **Name the path exactly as your session sees it.** On macOS the
  conventional `/tmp` canonicalizes to `/private/tmp`, and the
  actual per-process temporary directory (`$TMPDIR`) is usually
  elsewhere — a rule naming the wrong spelling matches nothing. This
  document cannot read your configuration, so nothing here is
  tailored to it.
- **`Edit` covers both the Edit and Write tools — there is no
  separate `Write(path)` matcher.** A file-modification rule is an
  edit-and-write rule; a genuinely write-only carve-out is not
  expressible that way. `permissions.additionalDirectories` is no
  narrower: it grants read and edit over whole additional
  directories, broadly — not write-only, and not per-file.
- **Do not widen past the exception.** `bypassPermissions` and
  `acceptEdits` modes, broad `Bash` allows, and broad git command
  allows all reach far past "one user-requested output file", so
  none is recommended here; where your effective settings keep
  asking, the asking is the boundary working — the builder halts and
  reports rather than routing around it.

Precedence is host-specific and nothing is promised across hosts:
Claude Code documents `deny` outranking `ask` and `ask` outranking
`allow` — a matching `ask` keeps asking even where an `allow`
exists — while OpenCode V2 documents an ordered list where the last
matching entry wins (the OpenCode installer composes the narrow
temp-dir allows into its generated permissions; see
[Installing into OpenCode](opencode-global-install.md)). Doing
nothing at all is a valid choice here: without any manual rule the
exception stays behavioral, a write outside the project simply
follows your session's settings, and the operator-facing runbook
([commit-pr-runbook.md](commit-pr-runbook.md), em português) records
what may and may not be promised about prompts on both hosts.

## Conflicts: replaced, skipped, or refused

Everything below is decided during planning, per item, and reported
in the plan before anything is written. Nothing here fails the run on
its own: unsafe or ambiguous items are skipped and their reasons
named, and the run reports PARTIAL / INCOMPLETE (exit 0) unless the
whole plan is clean.

**Replaced with a backup** (the requested best-effort override):

- An existing `~/.claude/agents/<id>.md`, or an existing definition
  **anywhere** under `~/.claude/agents` whose frontmatter `name`
  equals one of the seven IDs (nested, or under a completely different
  filename) — when the file is a regular, readable, cleanly identified
  one. It is renamed in place to a unique sibling
  (`<original>.agentsync.backup.<stamp>.<n>`, a name that never ends
  in `.md`), and the kit's agent is written. A second install over a
  completed one is exactly this: every item replaced after a backup —
  and the model is the ONE field such a replace preserves. When the
  file at an agent's own managed target declares that same agent's
  name, its valid `model` selection — `inherit`, or a concrete Claude
  Code model identifier you set — is carried verbatim into the freshly
  composed replacement, and every other kit field is refreshed around
  it. This holds for the researcher's migration too: a researcher file
  identified with certainty as this kit's own generated output —
  either generation — keeps that status when its only user edit is a
  valid model value, and the migration preserves the selection the
  same way. The model is validated for safety, never pinned to a
  list: the installer recognizes no Claude model enumeration and
  consults none. A same-name definition nested ELSEWHERE in the tree,
  or a target file declaring a different name, is not the agent's own
  definition: it is replaced wholesale and the fresh compose carries
  `inherit`. One file can matter to two agents at once — an existing
  `agents/<X>.md` whose frontmatter name is a different mapped name
  Y — and such a file is backed up exactly once, by the agent whose
  target it occupies, with Y still installing fresh (its old
  definition disappears into X's backup); if X is itself skipped,
  Y is skipped too, so no name is ever left defined twice.
- An existing `~/.claude/skills/<id>` that is a real, fully
  inspectable directory — every entry inside a real directory or a
  readable regular file. The WHOLE tree is renamed to a unique slot
  under `~/.claude/.agentsync-backups/skills/` — OUTSIDE the skills
  tree, so Claude Code's skill discovery never reads the backup's
  `SKILL.md` as a duplicate skill (extra files included) — and a
  fresh directory is created; existing skill content is never merged
  into and never recursively deleted.

**Skipped, left untouched** (with the reason reported per item):

- Any `.md` entry under `~/.claude/agents` whose identity cannot be
  read safely — unreadable, malformed frontmatter, no usable `name`,
  or a symlink (file or directory). This skips EVERY agent, because
  which of the seven names such an entry defines is unknowable; skills
  may still install. Non-agent files are ignored.
- A mapped name defined at multiple paths: knowable but ambiguous, so
  only that agent is skipped.
- An existing `~/.claude/agents/<id>.md` that declares that same
  agent's name but whose `model` selection cannot be read safely — the
  field is missing, defined more than once, not a plain string
  scalar, or an unsafe value (empty, whitespace or control
  characters, or too long to be an identifier): only that agent is
  skipped, byte-untouched with no backup taken, because the model is
  never guessed and a fresh compose would impose a model the file
  never carried. The skip reason names the file and the exact
  problem; set the documented `model` field and rerun, or rename or
  remove the file and rerun to install the agent fresh with
  `inherit`.
- An existing `~/.claude/skills/<id>` that is a symlink, a
  non-directory, or not fully inspectable (a symlink or unreadable or
  non-regular entry inside it): only that skill is skipped.
- `~/.claude/agents` or `~/.claude/skills` being a symlink or an
  existing non-directory: that category alone is skipped, and nothing
  below or through it is read.
- `~/.claude` itself — or its parent, the home directory — being a
  symlink, an existing non-directory, or uninspectable: the WHOLE
  install is skipped, zero writes, and nothing below the unsafe anchor
  is read. The skip reason names only the anchor, never files that
  happen to sit behind it. A symlinked home would silently redirect
  every write, so the parent is checked directly, at the parent
  itself, whether `~/.claude` already exists or is still to be created.

**Refused outright** (exit 1, nothing written) — the fixed mapping is
a prerequisite, not a best-effort surface:

- An invalid kit, a missing fixed role file, a missing starter skill,
  a kit skill directory that is itself a symlink or has a symlink
  inside it, or a role referencing a skill outside its mapped set.
- Any failure DURING the writes: rolled back and restored (see the
  safety model below), never silently best-efforted.

An existing `~/.claude/settings.json` is never a conflict — it is
never touched, only warned about. Skipped items are not fixed
automatically: each skip reason names the exact path and what to do
(resolve a symlink, fix permissions, deduplicate a name), and you
rerun.

## Safety model

- All new files are created exclusively (`O_EXCL`) — the installer
  never overwrites a file it did not itself just create, and the
  write path only ever creates files under `~/.claude/agents` and
  `~/.claude/skills`.
- Directories are created **one level at a time**, bounded by the
  user-level root: unlike a bulk recursive mkdir, the installer never
  creates anything **above** `~/.claude` — it may create `~/.claude`
  itself, and only after verifying that its parent (the home
  directory) is a real directory, a check that applies whether
  `~/.claude` already exists or not. It re-checks every parent
  immediately before creating under it and every new directory
  immediately after, fails closed on a symlinked or non-directory
  ancestor, and re-verifies the root and the home directory before
  the first mutation and again before **every** mutation — backup
  renames included. These are path checks, not an atomic sandbox:
  each re-check narrows the window for a mid-run swap (an ancestor
  replaced by a symlink with a decoy tree behind it) to the gap
  between the check and the next mutation, and that residual TOCTOU
  gap is the honest limit — no race-free guarantee is claimed.
- **Backups are renames, not copies, and never deletions.** A
  pre-existing agent file is renamed to a unique non-`.md` sibling; a
  pre-existing skill directory is renamed WHOLE to a unique slot under
  `~/.claude/.agentsync-backups/skills/` — outside the skills tree,
  so no discovery surface ever reads a backup. Every original byte
  and mode survives the rename; nothing of yours is ever read for
  content, merged, or recursively deleted — the only mutation
  pre-existing state ever suffers is being renamed to a unique backup
  path. Each rename is re-verified against what planning saw (the
  entry is still the same kind of thing, the anchor is still real)
  immediately before it happens, and each slot is claimed without
  overwriting: an agent-file slot is pre-claimed with an
  exclusively-created empty placeholder (a file rename silently
  replaces, so it must only ever replace this run's own placeholder),
  while a directory rename can never overwrite content at all —
  rename(2) fails unless the slot is free or an empty directory — so
  its slot is verified free immediately before the rename and the
  rename itself is the claim. A slot taken since planning, or in the
  narrow check-to-rename gap by a concurrent writer, costs the next
  candidate instead; no race-free guarantee is claimed.
- If anything fails partway through a real run, rollback removes only
  the paths this run created (files and directories, in reverse
  creation order) **and then restores every pre-existing path it
  renamed to a backup, most recent first**. A restore that cannot
  complete — the original slot is occupied by a leftover, or the
  rename fails — is never forced: the backup is kept and both paths
  are named in the error for manual recovery. A failed run therefore
  leaves the user-level state exactly as it found it **as long as
  every rollback removal and every restore succeeds**; anything that
  could not be undone is named in the error, never silently
  abandoned.
- Every created path is verified after writing; a failed verification
  triggers the same full rollback-and-restore.
- `--dry-run` runs every check, prints the full plan with per-item
  actions and reasons, takes no backups, and writes nothing.

## Exit codes

- `0` — the kit is valid / the dry-run plan was printed / the command
  succeeded. For `install claude` this includes a PARTIAL best-effort
  run: some items were skipped and left untouched, and the output
  says **PARTIAL / INCOMPLETE** explicitly — never "install complete".
- `1` — the kit is invalid; the fixed mapping could not compose; or
  the command failed for safety (an unsafe environment, or a write
  failure that was rolled back and, where backups had been taken,
  restored — with any path that could not be undone named in the
  error for manual review).
- `2` — a usage error (bad flags, missing `--global`, unknown
  target), also returned when no kit source can be resolved: an
  unusable `--kit` path, an invalid packaged kit beside the
  executable, or no packaged kit with a current directory that is not
  a kit root.

## Validation handoff

The implementing agent for this feature had no shell and ran no
verification; nothing below has been executed as part of this change,
and no runtime validation against a real `claude` binary is claimed.
Run, in this order — through the validator at maestro's request, or
yourself where you reserve execution:

```sh
make changed                 # go vet ./... + go test ./... + gofmt check (or: make lint, make test, gofmt -l .)
orchestra validate           # source form, before any local packaging: go run ./cmd/agentsync validate
orchestra install claude --global --dry-run
orchestra install claude --global   # only when you opt in
claude --agent maestro       # afterwards, to use the kit
claude --agent researcher   # or the kit's independent research principal
```

`internal/claudeinstall/install_test.go` covers the planned behaviors —
frontmatter composition and ordering, the maestro
context-task-plus-commit-pr and
researcher research-skill preloads, the per-role tools allowlists,
the appended harness-specific notes (maestro's validation override,
the scout's and the researcher's no-shell,
validation-belongs-to-the-user caveats, the builder's per-call
filesystem-shell and validation note, and the validator's
conditional-Bash caveat), nested
same-name agent
replacement with in-place non-`.md` backups, ambiguous and
unknown-identity entries skipping the agents, duplicate names
skipping only the claiming agent, cross-identity managed-target
files backed up exactly once (their name-claiming agent installs
fresh, or is skipped when the path owner is), whole-directory skill
replacement moved out of the skills tree and preserving extras, unsafe skill entries skipped, symlink and
non-directory anchors skipping whole installs or single categories
without reading behind them, settings.json non-modification, dry-run
writes nothing and announces replaces, the reinstall model policy (a
preserved concrete selection carried verbatim into the replace with
every other kit field refreshed and the old bytes — user edit
included — surviving in the backup; a missing, duplicated,
non-string, or unsafe model value skipping only that agent,
byte-untouched with no backup; a foreign-named target file's model
never leaking into the fresh compose; and both researcher
generations — the previous install's legacy shape and this
installer's own current output — migrating with the user's model
selection preserved, while a researcher whose only difference is a
missing, non-string, or unsafe model value fails closed as
customized), one-level-at-a-time directory
creation, the symlinked-home skips (missing root, existing root
behind the symlink) and the mid-write home swap failing closed,
rollback, and rollback-with-restore (including a restore that cannot
complete keeping the backup) —
but, again, those tests were authored and not executed here.

## Orchestra para Claude Code — estudo (não instalado)

Estudo de viabilidade, delimitado e sem caminho de instalação: nada
do que segue está implementado, prometido, ou planejado como próximo
passo — o objetivo aqui é apenas registrar por que o painel lateral
do OpenCode não se traduz diretamente.

- **O `tui.tsx` do OpenCode não pode ser copiado.** Ele depende da
  superfície de hospedagem específica do OpenCode: o slot
  `sidebar.content` registrado pela extensão, os snapshots de
  `session.panel`, e a renderização via Solid. O que não existe na API
  de mods do Claude Code são esses slots e esse host — os mods do
  Claude Code têm suporte próprio de UI (componentes resolvidos por
  `$.ui.resolve`, como `Box`, `Text` e `Button`), apenas não o TSX/Solid
  do OpenCode, então o arquivo não é um ponto de partida portável.
  (Fonte no repositório: `docs/opencode-subagent-sidebar.md`, que
  documenta o experimento e suas limitações.)
- **Mods do Claude Code oferecem um Painel interativo — que pode ser
  uma barra lateral.** Nos builds com suporte, um mod abre uma UI
  interativa via `$.ui.open` e conecta-se a
  `on('ui.render', { component: 'Pane' })`, construindo a interface
  com componentes resolvidos por `$.ui.resolve` (`Box`, `Text`,
  `Button`, entre outros). Conforme a documentação oficial de
  interface (https://code.claude.com/docs/en/plugins/mods/interface),
  o `Pane` aparece como uma barra lateral ao lado da transcrição em
  terminais fullscreen suficientemente largos, e como uma região
  emoldurada acima do prompt caso contrário — a disposição lateral
  depende da largura disponível, não é garantida. Visão geral em
  https://code.claude.com/docs/en/plugins/mods/overview e referência
  de símbolos em
  https://code.claude.com/docs/en/plugins/mods/reference.
- **`statusLine`/`subagentStatusLine` são não interativos.** As
  linhas de status customizáveis documentadas em
  https://code.claude.com/docs/en/statusline exibem informação, mas
  não fornecem navegação nem interação — não são um substituto de
  painel.
- **Navegar até a sessão de um subagente não é confirmado pela
  documentação oficial de mods.** Os documentos atuais não
  confirmam uma API de mod para entrar na sessão de um subagente
  dentro do TUI atual; sem essa confirmação, nenhum caminho de
  instalação é reivindicado aqui, e nenhuma promessa futura é feita.

## See also

- [Commit-PR runbook](commit-pr-runbook.md) — the operator-facing
  runbook (em português) for the task-scoped Git branch/commit/PR
  flow behind maestro's `commit-pr` preload, including what may and
  may not be promised about permission prompts on both hosts.
- [Installing into OpenCode](opencode-global-install.md) — the
  parallel installer for OpenCode V2, including its one deliberate
  `default_agent` replace-with-backup exception.
- [Composition model](design/composition-model.md) — how roles, skills,
  and installers' generated output relate.
- Claude Code's own documentation for
  [sub-agents](https://code.claude.com/docs/en/sub-agents),
  [skills](https://code.claude.com/docs/en/skills),
  [permissions](https://code.claude.com/docs/en/permissions), and
  [settings](https://code.claude.com/docs/en/settings) — the frontmatter
  shape, tool names, and precedence described here follow those docs.
