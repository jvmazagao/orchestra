---
type: Reference
title: plugin install — the orchestra plugin install command
description: >-
  The separate, opt-in orchestra plugin install command for
  opencode-subagent-sidebar: exactly what it copies, its stricter
  refusal rules, and what the plugin does and does not guarantee.
tags: [orchestra, cli, plugin, opencode]
---

# plugin install

`orchestra plugin install opencode-subagent-sidebar --global [--kit path] [--dry-run]`

A separate, opt-in command — never part of `install opencode` and
never run as its side effect. Exactly one plugin exists; any other
form or plugin id is a usage error (exit 2). `--global` is required
and is the only scope; the global config file is never read or
rewritten, and project configuration is never touched.

## Contract

- **Copies exactly one file:** the kit's
  `plugins/opencode-subagent-sidebar/tui.tsx` into
  `<OpenCode global root>/plugins/opencode-subagent-sidebar/tui.tsx`.
  OpenCode discovers global plugins by directory, so nothing is
  registered anywhere and no config change is needed.
- **Same environment rules as `install opencode`:**
  `OPENCODE_CONFIG` / `OPENCODE_CONFIG_CONTENT` set refuses the run
  (exit 1); `XDG_CONFIG_HOME` must be absolute when it relocates the
  root; kit resolution and its exit codes are shared.
- **No prompts:** no model is chosen or prompted for; `--dry-run`
  prints the full plan and writes nothing.
- **Safety model:** the source must be a regular, non-symlink,
  non-empty file reached only through real directories, and every
  existing ancestor of the target must be a real directory — a
  symlink or non-directory anywhere in the chain refuses the run
  before anything is read or written through it. A missing target is
  created exclusively (O_EXCL, never overwriting). A byte-identical
  existing target is a true no-op. A different regular target is
  replaced **only when the plugin directory holds nothing besides
  `tui.tsx`**: the original gets a unique timestamped backup written
  beside the plugin directory — never inside the auto-discovered
  directory, so later installs, no-ops, and dry-runs keep working —
  drift is re-checked immediately before the replacement, the new
  content is renamed into place atomically with the mode preserved,
  and the backup is kept on success. A failed replace restores the
  original; if the restore fails, the backup is kept and named.
  Extra files in the plugin directory — including any entry
  appearing between planning and writing — a symlinked or
  non-regular target, or an unreadable or ambiguous state refuse the
  run.

## What the plugin is (and is not)

Experimental, and **not** a guaranteed-live status view: the current
`tui.tsx` re-reads its `session.panel` snapshot roughly once a
second, so panel state can lag behind real subagent state, running
indicators may animate on the last observed status, and it may never
show a subagent even while one runs. No live or continuously fresh
UI is claimed.

Design notes, the manual install and manual uninstall steps, and
where the manual path's environment handling differs from this CLI's
stricter refusal rules are in
[../../opencode-subagent-sidebar.md](../../opencode-subagent-sidebar.md)
(in Portuguese; the contract above is the implemented CLI behavior).

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success — created, replaced, or no-op (byte-identical); or a dry-run plan printed |
| 1 | Safety refusal or failure: unsafe environment or anchors, drift, unreadable or ambiguous state, write failure |
| 2 | Usage error — wrong form, unknown plugin, missing `--global`, or a kit source that cannot be resolved |

Source: [`main.go`](../../../cmd/agentsync/main.go):152-160, :457-500,
:981-1050.

## Related

- [install.md](install.md) — the agent/skill installer this command
  deliberately stands apart from.
- [uninstall.md](uninstall.md) — proposed removal; the plugin is in
  uninstall's preserved set.
