---
type: Reference
title: install — the orchestra install command (opencode and claude)
description: >-
  The orchestra install command for OpenCode and Claude Code
  user-global installs: fixed roles and starter skills, model prompts
  for new OpenCode agents only, preflight refusals, backups with
  best-effort rollback, and the PARTIAL best-effort contract for
  install claude.
tags: [orchestra, cli, install, opencode, claude-code]
---

# install

`orchestra install opencode --global [--kit path] [--dry-run]`
`orchestra install claude --global [--kit path] [--dry-run]`

Copies the kit's fixed roles (7: maestro, ranger, designer, builder,
researcher, scout, validator) and starter skills (18) into one
harness's user-global configuration. `--global` is required and is
the only scope — only user-global configuration is written; project
definitions may be inspected read-only for override warnings but are
never changed. The kit is re-validated first; an invalid kit installs
nothing (exit 1). An unknown target or extra argument is a usage
error (exit 2).

Both commands share the kit resolver and exit-code conventions
([index.md](index.md)); the harnesses differ below.

## install opencode

([`main.go`](../../../cmd/agentsync/main.go):919-949, :1179-1212,
:1273-1306; detail guide:
[../../opencode-global-install.md](../../opencode-global-install.md))

- **Root:** `$XDG_CONFIG_HOME/opencode` when `XDG_CONFIG_HOME` is set
  (it must be absolute) else `~/.config/opencode`; a relative
  `XDG_CONFIG_HOME` refuses the run.
- **Environment refusal:** `OPENCODE_CONFIG` or
  `OPENCODE_CONFIG_CONTENT` set refuses the run (exit 1) — OpenCode
  would read a different config than the one this command manages.
- Writes 7 agent files `<root>/agents/<id>.md` and 18 starter skills
  `<root>/skills/<id>`.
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
- **Skills:** existing starter skill directories are preserved
  untouched — contents never read, compared, or overwritten; only a
  missing starter skill is created. A non-directory entry at a
  starter skill path refuses the run.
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

([`main.go`](../../../cmd/agentsync/main.go):961-982, :988-1064; detail
guide:
[../../claude-code-global-install.md](../../claude-code-global-install.md))

- **Root:** `~/.claude` only; no environment override is honored.
  Project definitions may be inspected read-only for override warnings
  but are never changed; `~/.claude/settings.json` is never read or
  written. No default agent is configured (invoke explicitly,
  e.g. `claude --agent maestro`).
- **Non-interactive:** every generated agent carries
  `model: "inherit"`; no model is enumerated or prompted for.
  `--dry-run` prints the full plan and writes nothing — no prompts at
  all.
- Writes the same 7 fixed roles into `~/.claude/agents/<id>.md` and
  the same 18 starter skills into `~/.claude/skills/<id>/`. Claude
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
| 1 | Invalid kit; compose failure; safety refusal (unsafe environment, non-interactive input where a prompt is required, write failure rolled back and restored). |
| 2 | Usage error — including a kit source that cannot be resolved. |

([`main.go`](../../../cmd/agentsync/main.go):538-548)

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
`models opencode` re-records all seven with their final bytes;
Claude records only the agents actually written, preserving prior
records verbatim
([`internal/opencodeinstall/install.go`](../../../internal/opencodeinstall/install.go):1411-1497;
[`internal/opencodeinstall/update.go`](../../../internal/opencodeinstall/update.go):403-473;
[`internal/claudeinstall/install.go`](../../../internal/claudeinstall/install.go):2381-2457).
This bookkeeping is what a later
[`uninstall`](uninstall.md) attributes through — trusted
user-local records, never an authorization boundary
([`internal/installmanifest/manifest.go`](../../../internal/installmanifest/manifest.go):9-16).

## Related

- [models.md](models.md) — change OpenCode agent models later.
- [plugin.md](plugin.md) — the separate, opt-in plugin install.
- [uninstall.md](uninstall.md) — the reverse surface: moves the
  manifest-recorded agent files into backups, never deletes.
