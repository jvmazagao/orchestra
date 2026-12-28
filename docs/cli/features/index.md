---
okf_version: "0.2"
---

# orchestra CLI — feature pages

This bundle documents the `orchestra` CLI: one page per feature, what
the command does today, its exact contract (flags, scope, refusals,
exit codes), and the source that implements it. It follows the same
local OKF v0.2 bundle structure as the [design-notes
bundle](../../design/index.md): each page below is a concept file
with a `type` in its frontmatter, this file is the bundle's reserved
`index.md` (no frontmatter of its own beyond `okf_version`), and
[Source of truth](../../design/source-of-truth.md) records where the
authoritative statement of each fact lives.

**Scope.** This bundle is documentation only. Nothing here is
executed by anything, and no page in it claims to be loaded, parsed,
validated, or auto-read by any command, role, skill, or hook — each
page defers to the source it cites. Every **Implemented** entry in
the map below describes the current source of this repository at the
page's last update: a description of the checkout, not a guarantee
about any released version. The authoritative CLI is
[`cmd/agentsync/main.go`](../../../cmd/agentsync/main.go) — its usage
text (:68-639) and dispatch (:641-674) are the surface. These pages
are subordinate: where a page and the code seem to disagree, the
code wins. [README.md](README.md) is the bundle's navigation
concept, and every page in it documents an implemented contract of
the current source — [uninstall.md](uninstall.md) was rewritten from
its earlier draft specification when the uninstall commands landed.
The guided `interactive` menu and the model-selection flows it adds
are documented in the sibling [interactions
bundle](interactions/index.md).

## Running the CLI

- **Packaged build:** `orchestra <command> …` — the
  `~/.local/bin/orchestra` command link that `update` manages.
- **From a repository checkout:** `go run ./cmd/agentsync <command> …`
  — the checkout root is itself a kit root, so kit-sourced commands
  work with no `--kit`
  ([`main.go`](../../../cmd/agentsync/main.go):142-145).

## Command map

| Command | Status | Page |
|---|---|---|
| `orchestra validate [--kit path]` | Implemented | [validate.md](validate.md) |
| `orchestra install opencode --global` · `orchestra install claude --global` (each with `[--kit path] [--dry-run]`) | Implemented | [install.md](install.md) |
| `orchestra models opencode --global [--kit path] [--dry-run]` | Implemented | [models.md](models.md) |
| `orchestra plugin install opencode-subagent-sidebar --global [--kit path] [--dry-run]` | Implemented | [plugin.md](plugin.md) |
| `orchestra uninstall opencode --global [--dry-run]` · `orchestra uninstall claude --global [--dry-run]` · `orchestra uninstall cli [--dry-run]` | Implemented | [uninstall.md](uninstall.md) |
| `orchestra update` | Implemented | [update.md](update.md) |
| `orchestra evaluate [--project name] [--since date] [--max-over percent]` | Implemented | [evaluate.md](evaluate.md) |
| `orchestra interactive` · bare `orchestra` (the same menu) | Implemented | [interactive.md](interactions/interactive.md) |
| `orchestra version` · `orchestra help` / `-h` / `--help` | Implemented | [help-version.md](help-version.md) |

`uninstall` is three single-target commands and `interactive` is a
menu that runs the same Go handler cores the direct commands run —
neither surface invents a flag beyond `--global` and `--dry-run`
([`main.go`](../../../cmd/agentsync/main.go):184-196, :646-673).

## Conventions every command shares

- **Exit codes:** `0` success (no-ops, clean dry-run previews, and
  user cancellations included), `1` any failure or safety refusal,
  `2` usage error — including a kit source that cannot be resolved
  ([`main.go`](../../../cmd/agentsync/main.go):538-548). One
  documented exception: `install claude` is best-effort and may exit
  `0` on a **PARTIAL / INCOMPLETE** run, reported explicitly and
  never as complete — see [install.md](install.md).
- **Kit resolution (the `--kit` default):** an explicit `--kit` always
  wins and never falls back; otherwise the packaged `kit/` beside the
  executable's real path is used — and a present-but-invalid packaged
  kit fails closed instead of silently falling back; otherwise the
  current directory only when it is itself a kit root. No upward,
  home, or registry search is ever performed
  ([`main.go`](../../../cmd/agentsync/main.go):128-148, :692-804).
  Details: [validate.md](validate.md). The `uninstall` commands are
  the one deliberate exception: they never resolve a kit source at
  all — [uninstall.md](uninstall.md).
- **Fail closed, never clobber — scoped per command:** unknown files,
  symlinks where real directories are required, drift between
  planning and writing, and unsafe environments are refused
  untouched, naming the exact path and the manual action. `install
  opencode` refuses the whole run on any planned conflict; `install
  claude` instead skips an unsafe category (a symlinked or
  non-directory anchor, an uninspectable tree, a multiply-defined
  name) and can finish PARTIAL — see [install.md](install.md).
- **Backups before changes; best-effort rollback:** commands that
  replace a pre-existing file back it up first (unique timestamped
  names) and roll back from those backups on failure. Rollback is
  best-effort, not a guaranteed transaction: a backup whose restore
  fails is retained and named for manual recovery. `update` keeps
  every prior bundle instead of deleting anything.
- **Global-only scopes:** harness installs write user-global
  configuration only — project definitions may be inspected
  read-only for override warnings but are never changed, and the
  Claude installer never reads or writes `~/.claude/settings.json`.
