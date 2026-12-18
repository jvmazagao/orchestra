---
type: Reference
title: uninstall — the orchestra uninstall commands (opencode, claude, cli)
description: >-
  The three orchestra uninstall commands: one target per invocation,
  manifest-based attribution, backup-by-rename instead of deletion,
  a literal-yes confirmation on a real terminal, and the exact
  refusal, no-op, drift, and cancellation contract.
tags: [orchestra, cli, uninstall, reference]
---

# uninstall

`orchestra uninstall opencode --global [--dry-run]`
`orchestra uninstall claude --global [--dry-run]`
`orchestra uninstall cli [--dry-run]`

**Implemented in the current source of this repository** — a
description of the checkout, not a claim about any released version.
Date: 2026-12-17.

This page began as a draft specification (an Architecture Note
whose every command was "proposed; none exists") and was rewritten
when the commands landed; [History](#history) records how the
draft's open questions resolved. Where this page and the code seem
to disagree, the code wins.

## What the commands do

Each invocation names **exactly one target**; there is no combined
mode, no `--all`, no `--force`, and no `--yes` — the only flags are
`--global` (required for the two harness targets) and `--dry-run`
([`cmd/agentsync/uninstall.go`](../../../cmd/agentsync/uninstall.go):40-83).

Nothing is ever deleted. Every uninstall **moves** files into a
unique new backup directory and leaves a sidecar record:

- `uninstall opencode --global` moves the **recorded** OpenCode
  agent files from `<root>/agents/` (`$XDG_CONFIG_HOME/opencode`
  when set and absolute, else `~/.config/opencode`) into a unique
  new directory under `<root>/.orchestra/backups/uninstall/`.
- `uninstall claude --global` moves the recorded Claude Code agent
  files from `~/.claude/agents/` into a unique new directory under
  `~/.claude/.orchestra/backups/uninstall/`.
- `uninstall cli` moves the one recognized
  `~/.local/bin/orchestra` command link into a unique new directory
  under `~/.local/share/orchestra/backups/uninstall/`. The managed
  bundles under `~/opt` are kept — `uninstall cli` is not disk
  reclamation — and PATH and shell startup files are never touched.

Backup directories are `<stamp>.<attempt>`-named and created
exclusively, bumping the attempt counter on a same-second collision
([`internal/uninstall/uninstall.go`](../../../internal/uninstall/uninstall.go):899-924).
A `uninstall-record.json` sidecar records the harness, the time,
and one entry per moved file (ID, original relative path, recorded
SHA-256, byte count) — paths and hashes, never file contents
(:726-771). The same shape backs the link, whose sidecar records
the link path, its target, and the release tag
([`internal/orchestraupdate/uninstall.go`](../../../internal/orchestraupdate/uninstall.go):359-380).
Restoration is manual: rename or copy the files back yourself; for
the link, recreate it at the recorded path pointing at the recorded
target. No automatic restore command exists.

## Attribution — the install manifest

Uninstall is **manifest-based**. The kit's installers —
`install opencode`, `install claude`, and `models opencode` — write
and update `<root>/.orchestra/install-manifest.json`, one record
per agent file they wrote: the fixed ID, the root-relative path,
the SHA-256 of the file's final bytes, and the byte count
([`internal/installmanifest/manifest.go`](../../../internal/installmanifest/manifest.go):1-22,
:79-98). Uninstall moves only files that manifest records, and only
while their current bytes still match the record
([`internal/uninstall/uninstall.go`](../../../internal/uninstall/uninstall.go):618-673).

The manifest is **trusted user-local bookkeeping for attribution,
not an authorization boundary** — its hashes tell the user when an
agent file drifted from what the installer wrote; they never grant
a removal, because a real run still needs the interactive
confirmation
([`internal/installmanifest/manifest.go`](../../../internal/installmanifest/manifest.go):9-16).

Decoding is strict and fail-closed — an unknown schema, unknown
field, duplicate record, traversal-shaped or absolute path, unknown
harness, oversize file, or a manifest that is not a regular file
refuses the run instead of being overwritten or guessed past
(:180-204, :220-267).

## Refusals (the whole scope blocks — before any write)

Every refusal below refuses the **whole scope** — no partial
removal — and every reason is collected across every fixed-role
candidate and reported together. **A dry run refuses identically**:
recognition problems are state problems, not write problems
([`internal/uninstall/uninstall.go`](../../../internal/uninstall/uninstall.go):344-377).

- **A modified recorded file.** A recorded agent whose bytes no
  longer match the manifest blocks the scope — hand-edited,
  drifted, or replaced files are never moved
  (:654-661).
- **An unrecorded fixed-role path.** A fixed-role candidate the
  manifest does not record is equally unattributable and blocks the
  scope, whatever its form — a regular file, a symlink, or a
  directory squatting on a candidate name (:640-647).
- **No manifest with existing candidates (legacy installs).** A
  state with fixed-role paths present and no manifest cannot be
  attributed, and the run refuses — it never claims to recognize
  legacy files (:289-322). The refusal names every candidate and
  states plainly that **reinstalling is not a harmless fix**:
  `orchestra install … --global` replaces agent files with the
  kit's versions, so any custom content in those paths leaves the
  working tree — review the files yourself first, then either rerun
  the install deliberately or remove the files by hand.
- **A foreign manifest.** A manifest recording the wrong harness,
  or a record whose ID or path is not a file this kit's installer
  writes, refuses the run; it is never overwritten (:324-326,
  :621-623).
- **Symlinks anywhere on the way in.** A symlinked or non-directory
  ancestor of the harness root, the root itself, the agents
  directory, the `.orchestra` bookkeeping tree, or a backup
  directory refuses the run — enumeration uses `Lstat`, nothing is
  read or written through a link, and there is no recursive
  deletion anywhere (:815-840, :270-277, :330-342).
- **The CLI link, unrecognized.** `uninstall cli` moves only a link
  the updater's own rules recognize — an absolute, clean
  `~/opt/orchestra-<tag>-<goos>-<goarch>/orchestra` target of the
  same platform with a valid bundle layout; a regular file, a
  directory, a symlink chain, or an unknown destination at the
  link path is refused untouched, and so is a link pointing at a
  **damaged bundle** — the link is never removed on top of one
  ([`internal/orchestraupdate/uninstall.go`](../../../internal/orchestraupdate/uninstall.go):170-195,
  [`internal/orchestraupdate/layout.go`](../../../internal/orchestraupdate/layout.go):144-175,
  :182-209).

## No-ops

A missing harness root, a state with neither manifest nor
fixed-role candidates, a recorded agent whose file is already gone
(reported as absent, never an error), a `cli` run with no link at
all — each is a successful no-op, exit 0
([`internal/uninstall/uninstall.go`](../../../internal/uninstall/uninstall.go):254-266,
:289-322, :143-145, :187-189;
[`internal/orchestraupdate/uninstall.go`](../../../internal/orchestraupdate/uninstall.go):184-187).

## Plan, confirm, apply

**Offline and kit-free.** No uninstall command resolves a kit
source, reads a harness catalog, prompts for a model, or touches
the network — every path is local
([`cmd/agentsync/uninstall.go`](../../../cmd/agentsync/uninstall.go):95-117).

1. **Plan (`--dry-run` or the first half of a real run).** Prepare
   computes the whole plan read-only — no directories, no temp
   files, no backups are created — and prints it: every move with
   its ID, the absent records, the backup destination, and the
   notes. `--dry-run` prints the plan and exits 0 with **zero
   artifacts**; it needs no terminal
   ([`internal/uninstall/uninstall.go`](../../../internal/uninstall/uninstall.go):228-231,
   :117-121 in the command).
2. **Confirm.** A real run requires an interactive terminal for
   **stdin and stdout** — the standard character-device check, not
   a proof of a true TTY — and without one the run fails closed
   before asking: exit 1, nothing written, `--dry-run` suggested
   ([`cmd/agentsync/uninstall.go`](../../../cmd/agentsync/uninstall.go):197-208).
   The plan's summary prints in full, and **only the literal word
   `yes` proceeds**; anything else, including a ctrl-d on an empty
   line, is a clean cancellation — exit 0, nothing written. The
   `interactive` menu substitutes its huh Apply/Cancel confirm for
   the typed word, over the same handler
   ([`cmd/agentsync/interactive.go`](../../../cmd/agentsync/interactive.go):145-152,
   :243-258).
3. **Apply.** The preflight re-classifies the **entire** candidate
   state — not just the planned items — re-verifies the manifest's
   exact bytes, and re-checks the real-directory chain; anything
   that appeared, drifted, or vanished between confirmation and
   execution stops the run **with nothing written**, naming the
   specific divergence
   ([`internal/uninstall/uninstall.go`](../../../internal/uninstall/uninstall.go):392-464,
   :684-714). Each file is then re-hashed immediately before its
   single rename into this run's own fresh backup directory and
   re-checked immediately after (:525-552). The manifest drops the
   records for the moved files in the same run, written
   temp-then-rename with a byte re-verify (:566-591). The CLI link
   follows the same shape: one rename of the link itself —
   renaming a link does not traverse it — with the recognition and
   exact target re-verified first
   ([`internal/orchestraupdate/uninstall.go`](../../../internal/orchestraupdate/uninstall.go):237-321).

**Failure and rollback.** A mismatch during the move sequence
attempts to undo the earlier moves by renaming them back, newest
first; an undo that cannot complete is reported and the backup is
**preserved, never forced, never deleted**
([`internal/uninstall/uninstall.go`](../../../internal/uninstall/uninstall.go):481-520).
No atomicity beyond each single rename is claimed, and no global
transaction: the gaps between a check and its rename are the same
irreducible TOCTOU residual as everywhere else in this kit (:389-391).

## What is preserved

Skills (both harnesses), plugins, the global configuration, prior
backups, the managed bundles, project files, PATH, and shell
startup files are never touched
([`internal/uninstall/uninstall.go`](../../../internal/uninstall/uninstall.go):9-17,
:375).

- **OpenCode config:** probed **minimally and read-only** for the
  one `default_agent` key — and only to warn, and only when it
  actually names an agent this run removes; the config file itself
  is never modified and no fallback default is ever written
  (:365-374, :779-807).
- **Claude Code:** `~/.claude/settings.json` is never read at all;
  no permission or model configuration is inspected or reported.
- **Cancellation scope.** Cancelling the current operation writes
  nothing **from that operation**; operations already completed
  earlier in an interactive-menu session keep their changes — the
  cancellation line makes exactly that scoped claim and no more
  ([`cmd/agentsync/interactive.go`](../../../cmd/agentsync/interactive.go):76-94).

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success; absent-target no-op; clean `--dry-run` preview; user cancellation |
| 1 | Any refusal or operational failure — unrecognized state, drift, foreign manifest, non-TTY real run, symlink, write or rollback failure |
| 2 | Usage error — no target, an invalid target name, a missing `--global`, or an unexpected argument |

([`cmd/agentsync/uninstall.go`](../../../cmd/agentsync/uninstall.go):19-21,
:40-83.)

## Safety and tests

The test suite is **authored, not run by any agent** — the
operator runs the repository's validation
(`make changed`, `go run ./cmd/agentsync validate`); nothing here
claims a passing run.

- [`cmd/agentsync/uninstall_test.go`](../../../cmd/agentsync/uninstall_test.go)
  — usage errors; dry-run writes nothing for both harnesses; a
  real run without a TTY fails closed; a declined confirm writes
  nothing; a confirmed apply moves the files; the no-manifest
  refusal; the modified-agent refusal (even on a dry run); the
  absent-root and no-link no-ops.
- [`internal/uninstall/uninstall_test.go`](../../../internal/uninstall/uninstall_test.go)
  — 29 tests: bad options; no-op cases; symlink refusals (ancestor,
  root, agents dir, bookkeeping dir, agent file); the legacy
  no-manifest refusals including symlink and directory candidates;
  wrong-harness and foreign-record refusals; absent-record
  reporting; the modified and unrecorded candidate refusals; the
  `default_agent` warning; plan rendering never printing file
  contents; apply moving files and dropping only moved records;
  preflight aborts before any write (manifest changed, file
  changed, symlink swap, unrecorded appeared, absent reappeared);
  rollback on manifest-update failure; backup-name collision
  bumping.
- [`internal/orchestraupdate/uninstall_test.go`](../../../internal/orchestraupdate/uninstall_test.go)
  — a real home required; no-link no-op; managed-link recognition;
  non-link state and damaged-bundle refusals; the move with its
  sidecar; preflight changes aborting with zero writes; reserve
  failures leaving the link untouched.
- [`internal/installmanifest/manifest_test.go`](../../../internal/installmanifest/manifest_test.go)
  — strict decoding, oversize and non-regular refusals, the empty
  agents array, encode round-trips, record removal, path joining,
  and the fixed-ID helpers.
- The installer side is covered too:
  [`internal/opencodeinstall/install_test.go`](../../../internal/opencodeinstall/install_test.go),
  [`internal/opencodeinstall/update_test.go`](../../../internal/opencodeinstall/update_test.go),
  and
  [`internal/claudeinstall/install_test.go`](../../../internal/claudeinstall/install_test.go)
  pin the manifest writes themselves, including the refusals to
  overwrite a foreign or hostile manifest.

## History

This page's earlier draft (same date) specified the commands before
any existed, with open questions; the implementation resolved them
as follows:

- **Recognition (draft's blocking question 1):** the install
  manifest — created and updated by `install opencode`,
  `install claude`, and `models opencode`, never guessed from
  templates
  ([`internal/opencodeinstall/install.go`](../../../internal/opencodeinstall/install.go):1411-1497;
  [`internal/opencodeinstall/update.go`](../../../internal/opencodeinstall/update.go):403-473;
  [`internal/claudeinstall/install.go`](../../../internal/claudeinstall/install.go):2381-2457).
  Legacy installs without a manifest are refused, with the
  explicit not-harmless-reinstall warning above.
- **Backup namespace (question 2):** `<root>/.orchestra/backups/uninstall/`
  for the harnesses, `~/.local/share/orchestra/backups/uninstall/`
  for the link — not the draft's `.agentsync-backups` sketch.
- **Dangling `default_agent` (question 3):** warn only; the config
  is never rewritten.
- **Bundle reclamation (question 4):** still out of scope — bundles
  are kept and the report says so plainly.
- **Cancellation exit code (question 5):** 0.
- **An agents-wide command (question 6):** not built; three
  explicit single-target commands.
- **Non-interactive execution (question 7):** refused by default; no
  flag was added.

## Related

- [index.md](index.md) — the command map and shared conventions.
- [install.md](install.md) and [models.md](models.md) — the
  installs that write the manifest uninstall attributes through.
- [update.md](update.md) — the updater whose link recognition
  `uninstall cli` reuses.
- [interactions/interactive.md](interactions/interactive.md)
  — the menu flow that reaches these handlers with a huh confirm.
- [`../../design/source-of-truth.md`](../../design/source-of-truth.md)
  — where a doc and the code seem to disagree, code wins per that
  map.
