---
type: Reference
title: install — the orchestra install command (opencode and claude)
description: >-
  The orchestra install command for OpenCode and Claude Code
  user-global installs: fixed roles and starter skills with the
  --skills selection and its saved per-environment state, model
  prompts for new OpenCode agents only, preflight refusals, backups
  with best-effort rollback, and the PARTIAL best-effort contract
  for install claude.
tags: [orchestra, cli, install, opencode, claude-code]
---

# install

`orchestra install opencode --global [--kit path] [--dry-run] [--skills selection]`
`orchestra install claude --global [--kit path] [--dry-run] [--skills selection]`

Copies the kit's fixed roles (8: maestro, ranger, designer, builder,
researcher, scout, validator, sentinel) and the selected starter skills
(fourteen in the catalog) into one harness's user-global
configuration. `--global` is required and is
the only scope — only user-global configuration is written; project
definitions may be inspected read-only for override warnings but are
never changed. The kit is re-validated first; an invalid kit installs
nothing (exit 1). An unknown target or extra argument is a usage
error (exit 2).

Both commands share the kit resolver and exit-code conventions
([index.md](index.md)); the harnesses differ below.

## Starter-skill selection

Both commands compose the same fixed catalog of fourteen starter
skills and resolve one selection the same way: the mandatory
**context-task**, always installed and never a choice, plus six
selectable groups — **Workflow**
(commit-pr), **Stack** (react, python, go), **Research**
(web-research, docs-research, papers-research — one indivisible
group: all three or none), **Docs** (project-docs, project-init —
two independent skills, each its own toggle, never an all-or-none
pair), **Writing** (no-ai-slop), and **Security** (security-api,
security-web, security-mcp — three independent skills, each its own
toggle). Skill prose, grants, and licenses live in the
[contributing catalog](../../contributing.md#the-starter-skill-catalog).

- **Resolution, fail-closed.** An explicit selection — the `--skills`
  flag or the guided menu's prompt — always wins; without one, the
  selection saved under the harness root applies; with neither, the
  legacy default selects the whole current catalog. A saved
  selection never gains a skill the catalog added after it was
  recorded: a machine that saved its choice before `project-init`
  existed keeps that choice unchanged, and adding the new skill
  takes an explicit rerun with a `--skills` value naming it. A
  selection state that exists but cannot be read or validated
  refuses the run, even under `--dry-run` — including one saved by
  an older kit that names a starter skill since retired from the
  catalog.
- **`--skills`: `none` | `all` | ids.** `none` installs context-task
  alone; `all` installs every starter skill; anything else is a
  comma-separated list of exact starter skill ids, whitespace
  around commas ignored, context-task always included and never
  needing to be named. The research trio is indivisible — name all
  three or none; a partial research selection is an error naming
  the rule, never silently completed, and so are an unknown id, a
  repeat, or an empty element between commas (exit 2). An omitted
  flag is never an implicit `none`: it resolves the saved selection,
  else the legacy default. An explicitly empty value is not an
  omission — `--skills=` is a usage error (exit 2).
- **The guided menu asks once.** Both install flows in
  [interactive](interactions/interactive.md) ask the starter-skills
  question once, before the plan: context-task is printed as
  required above the rows and is never a toggle, every other skill
  is a row carrying its own frontmatter description, and the
  research trio is ONE row. A saved selection prepopulates the
  rows; with none saved, nothing is preselected and a notice names
  the kept-but-not-enabled state of anything already on disk. An
  empty answer is a real answer — context-task alone — and the same
  selection feeds the preview and the apply.
- **The saved state.** `<root>/.orchestra/skills-selection.json`
  under each harness's own root, separate from the install
  manifest. Only an explicit selection is ever recorded, and only
  by the confirmed run — a `--dry-run` writes nothing, a cancelled
  run writes nothing, and a run that merely obeyed a saved state
  or the legacy default never rewrites the file; identical bytes
  plan no write at all. Under an unsafe root anchor, install
  claude refuses an explicit selection it could never record
  rather than silently saving nothing.
- **Unselected means kept, not enabled.** An unselected skill is
  never copied; an existing directory at its path is kept but not
  enabled — nothing copied, overwritten, or removed, contents
  never read — with a warning naming how to enable it. The
  generated agents narrow to the selection: OpenCode allowlists
  and Claude preloads carry only the selected skills. Kept is not
  revoked — selection governs what this kit writes and grants, not
  what a harness can still discover under its own skills
  directory.
- **Later commands obey it.** [models](models.md) accepts no
  `--skills` (exit 2), recomposes under the saved selection, and
  never re-enables — rerun an install with a selection to
  reconfigure. [uninstall](uninstall.md) never touches the skills
  directories or the selection state, so a later install resolves
  the same selection again.
- **Retired starter skills fail closed, with an explicit-flag
  recovery.** No automatic migration exists: a saved selection naming
  a starter skill retired from the catalog refuses the no-flag
  install, `models`, and the guided menu alike. An explicit
  `--skills` value is parsed before any saved state is read, so the
  recovery is a rerun with one — `orchestra install opencode
  --global --skills all` (or the same form for `install claude`),
  `--skills none` (the mandatory `context-task` alone), or a
  comma-separated list — previewed first with `--dry-run`, then run
  without it to apply and re-record the state. `install claude` is
  non-interactive throughout; `install opencode` may still prompt
  for new agents' models. Skill directories the catalog no longer
  names are never deleted by any of these commands: the generated
  grants and preloads narrow to the catalog, not a runtime
  revocation of files already on disk.

([`cmd/agentsync/main.go`](../../../cmd/agentsync/main.go) —
`runInstall`, `runInstallClaude`, `parseSkillsFlag`; the catalog and
groups:
[`internal/skillselection/catalog.go`](../../../internal/skillselection/catalog.go);
the strict state:
[`internal/skillselection/state.go`](../../../internal/skillselection/state.go);
resolution, narrowing, and the state write — `resolveSelection`,
`planSelectionState` — in
[`internal/opencodeinstall/install.go`](../../../internal/opencodeinstall/install.go)
and
[`internal/claudeinstall/install.go`](../../../internal/claudeinstall/install.go).)

## install opencode

([`main.go`](../../../cmd/agentsync/main.go):968-1005 (runInstall —
flags, the `--skills` parse, exit 2 on a bad value), :1248-1287 (the
shared install/models seam); detail guide:
[../../opencode-global-install.md](../../opencode-global-install.md))

- **Root:** `$XDG_CONFIG_HOME/opencode` when `XDG_CONFIG_HOME` is set
  (it must be absolute) else `~/.config/opencode`; a relative
  `XDG_CONFIG_HOME` refuses the run.
- **Environment refusal:** `OPENCODE_CONFIG` or
  `OPENCODE_CONFIG_CONTENT` set refuses the run (exit 1) — OpenCode
  would read a different config than the one this command manages.
- Writes 7 agent files `<root>/agents/<id>.md` and the selected
  starter skills `<root>/skills/<id>`.
- **Models — conditional interactivity.** No implicit model is ever
  chosen for a new agent: install prompts **only new agents** (whose
  global file does not exist) for an explicit choice; an existing
  agent file retains its own valid model line — the one field an
  install preserves — and an existing file without a valid model line
  refuses the run. With no new agents, the run prompts nothing and
  works non-interactively.
  When prompts are needed they require an interactive terminal —
  **even under `--dry-run`**, a full interactive preview that writes
  nothing — and non-interactive input fails closed before any write.
  Choices come from the documented `opencode models` listing (pick by
  list number or ID); empty, placeholder, or malformed choices are
  rejected, and a listing that cannot be run or parsed fails closed.
- **Existing agent files:** byte-identical → true no-op (no write, no
  backup, mode untouched); a different regular file → replaced after
  a unique timestamped backup, atomically, original mode kept, backup
  kept on success; a symlink, non-regular entry, unreadable file, or
  drift detected between planning and writing refuses the whole run.
- **Legacy migration:** an install from an older kit layout (the
  earlier five-agent layout with researcher as a subagent) migrates
  automatically — each changed legacy file pre-checked, backed up
  uniquely, replaced atomically with the original mode, and rolled
  back on failure.
- **Skills:** existing directories at selected starter skill paths
  are preserved untouched — contents never read, compared, or
  overwritten; only a missing selected skill is created. An
  existing directory the selection excludes is kept but not
  enabled, with a warning naming it. A symlink or non-directory
  entry at any starter skill path refuses the run.
- **Preflight collisions refuse the run** — nothing is written and
  nothing pre-existing is modified; clean up first, then rerun:
  agents defined inline in the global config (including the legacy
  `"agent"` object, e.g. omo-slim setups), legacy V1 `agent/<id>.md`
  files, both `opencode.json` and `opencode.jsonc` existing, or an
  unreadable config.
- **Config written last:** `default_agent` is set to `"maestro"`. An
  existing different or non-string default is replaced after a unique
  timestamped backup (user choice: replace with backup); the file
  keeps its name, mode, and every other key and value. Plugins and
  managed/config-level permission policy are never modified, only
  reported as warnings.

## install claude

([`main.go`](../../../cmd/agentsync/main.go):1016-1043
(runInstallClaude — non-interactive, `--skills` parsed and never
prompted), :1076-1246 (claudeInstallCore); detail guide:
[../../claude-code-global-install.md](../../claude-code-global-install.md))

- **Root:** `~/.claude` only; no environment override is honored.
  Project definitions may be inspected read-only for override warnings
  but are never changed; `~/.claude/settings.json` is never read or
  written. No default agent is configured (invoke explicitly,
  e.g. `claude --agent maestro`).
- **Non-interactive — `--skills` included:** every generated agent
  carries `model: "inherit"`; no model is enumerated or prompted
  for, and `--skills` parses a selection without ever opening a
  prompt — the guided menu is the only interactive skills surface.
  `--dry-run` prints the full plan and writes nothing — no prompts at
  all. A real install, for either harness, prints counts of files
  written and backups kept instead of the plan or each path.
- Writes the same 7 fixed roles into `~/.claude/agents/<id>.md` and
  the selected starter skills into `~/.claude/skills/<id>/`. Claude
  Code identifies agents by frontmatter name, so preflight scans the
  agents tree read-only (never following symlinks) for same-name
  definitions; a safe collision is backed up and replaced (an agent
  file renamed to a unique non-`.md` sibling; a whole skills tree
  renamed to a unique slot under `~/.claude/.agentsync-backups/skills/`).
- **Best effort by explicit choice — exit 0 does not mean
  complete.** An unsafe or ambiguous state — a symlinked or
  non-directory home directory, `~/.claude`, `~/.claude/agents`, or
  `~/.claude/skills` (the first skips the whole install without
  reading below the anchor; the last two skip that category alone),
  an uninspectable agents tree, or a mapped name defined at multiple
  paths — is skipped and left untouched with its reason reported. A
  PARTIAL run still exits 0 with an explicit `PARTIAL / INCOMPLETE`
  report naming the installed and skipped items; it never says
  "install complete". Resolve the named paths, then rerun.
- **Hard failures (exit 1):** an invalid kit, a kit that cannot
  compose the fixed mapping, or a write failure — the run removes
  only the paths it created and restores every pre-existing path from
  its backup, most recent first; a restore that cannot complete keeps
  the backup and names both paths.

## Exit codes (both)

| Code | Meaning |
|---|---|
| 0 | Success, or a dry-run plan printed. For `install claude` this **includes a PARTIAL best-effort run**, reported explicitly, never as complete. |
| 1 | Invalid kit; compose failure; safety refusal (unsafe environment, non-interactive input where a prompt is required, an unreadable or invalid saved skills selection, write failure rolled back and restored). |
| 2 | Usage error — including a kit source that cannot be resolved and an invalid `--skills` value. |

([`main.go`](../../../cmd/agentsync/main.go):574-584)

## The install manifest

Both installers — and `models opencode` — record what they wrote in
`<root>/.orchestra/install-manifest.json`: one record per agent
file (fixed ID, root-relative `agents/<id>.md` path, SHA-256, byte
count). The manifest is created when absent and updated when the
records would change; when the final records equal what it already
holds, nothing is stored. A manifest that exists but cannot be
read, strictly decoded, or attributed to this harness's own fixed
roles **refuses the run** — an unknown manifest is never
overwritten. OpenCode records every agent the run writes and, when
the entire plan is byte-identical no-ops, seeds a record for every
agent (the files are proven to be this kit's composition);
`models opencode` re-records all eight with their final bytes;
Claude records only the agents actually written, preserving prior
records verbatim
([`internal/opencodeinstall/install.go`](../../../internal/opencodeinstall/install.go):1612,
:1688;
[`internal/opencodeinstall/update.go`](../../../internal/opencodeinstall/update.go):437;
[`internal/claudeinstall/install.go`](../../../internal/claudeinstall/install.go):2625,
:2695).
This bookkeeping is what a later
[`uninstall`](uninstall.md) attributes through — trusted
user-local records, never an authorization boundary
([`internal/installmanifest/manifest.go`](../../../internal/installmanifest/manifest.go):9-16).

## Related

- [models.md](models.md) — change OpenCode agent models later.
- [plugin.md](plugin.md) — the separate, opt-in plugin install.
- [uninstall.md](uninstall.md) — the reverse surface: moves the
  manifest-recorded agent files into backups, never deletes.
