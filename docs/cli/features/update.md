---
type: Reference
title: update — the orchestra update command
description: >-
  The orchestra update command: how the CLI self-updates over anonymous
  public HTTPS with SHA256SUMS verification, the managed bundle and
  command-link layout, what is refused, and what update never touches.
tags: [orchestra, cli, update, self-update]
---

# update

`orchestra update` · `orchestra update --verbose`

Self-update of the CLI itself. Takes exactly one optional flag,
`--verbose`; still no version pin, no `--dry-run`, no `--kit` — and
it never resolves a kit source, so it works from a public checkout:

```sh
go run ./cmd/agentsync update
go run ./cmd/agentsync update --verbose
```

## What it does

- Installs the latest **stable** release of the public repository
  `github.com/jvmazagao/orchestra` over anonymous public HTTPS only:
  one GitHub API call (`releases/latest`), then exactly two release
  assets — the platform tarball and the release `SHA256SUMS`. No
  `gh`, no tokens, no authentication. The contract is the public
  repository; private repositories are unsupported, and failures are
  clear errors suggesting bootstrap or a manual download from the
  Releases page.
- **Supported platforms:** darwin/amd64, darwin/arm64, linux/amd64,
  linux/arm64 — anything else is refused with that exact list
  ([`internal/orchestraupdate/update.go`](../../../internal/orchestraupdate/update.go):228-258).
- **Download verification:** the tarball is verified against its
  same-release `SHA256SUMS` entry, extracted with the Go standard
  library only (symlinks, hardlinks, special entries, traversal
  paths, duplicates, and oversize entries are all refused), every
  extracted file is verified against the bundle's own staged
  `SHA256SUMS`, and the kit inside must pass validation. The
  downloaded binary is never executed. Checksums verify content;
  releases carry no signature, so no publisher authentication is
  performed.
- **Managed layout:** the bundle is published to
  `~/opt/orchestra-<tag>-<goos>-<goarch>/` with an exclusive reserve
  — anything already at that path is refused, never overwritten. The
  command link `~/.local/bin/orchestra` is created when absent; a
  recognized orchestra-managed link is switched by an atomic rename,
  rechecked immediately before and verified immediately after. This
  is documented best-effort, **not** compare-and-swap: the
  unclosable window between recheck and rename is accepted by
  operator decision, and no CAS guarantee is claimed.
- **Refused untouched (exit 1):** an unknown file or unrecognized
  symlink at the link path; a damaged prior bundle behind a
  recognized link — refused before any download, for every release;
  a different `orchestra` earlier on `PATH`.
- **The previous bundle is never deleted** — race-free tree deletion
  cannot be guaranteed with Go's standard-library path APIs. It is
  kept and reported; inspect the old directory yourself and remove it
  yourself once the new link is confirmed working. No shell
  configuration file is ever edited; when `~/.local/bin` is missing
  from `PATH`, the export line is printed for the user to add
  themselves.
- Same version already installed → `already up to date`, exit 0.
- **Quiet by default; `--verbose` adds the detail.** The default
  output is one short summary line — `orchestra <tag> installed` or
  `already up to date` — plus only the notes that need attention: a
  kept previous bundle (in a short actionable form), a missing
  `~/.local/bin` on `PATH` with its export line, and any other
  notice. `--verbose` adds the progress phases (`checking for
  updates...`, `downloading the release bundle...`, `installing
  the update...`), the installed paths, the command-link detail,
  and every notice in full. Errors keep their actionable refusal
  reasons in both modes; the interactive menu summarizes them
  instead — see
  [interactions/interactive.md](interactions/interactive.md).

## Scope boundary

`update` manages **only the CLI**: the bundle directory and the
command link. It does not touch the OpenCode or Claude Code agent
installs — the run's inputs are nothing but the home directory and
`PATH` ([`main.go`](../../../cmd/agentsync/main.go):877-880; under
`--verbose` it also carries a presentation-only phase callback).
After an update, installed agents are unchanged until `install` is
run again explicitly.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success, including already up to date |
| 1 | Any failure or safety refusal |
| 2 | Usage error — any argument beyond `--verbose` |

Source: [`main.go`](../../../cmd/agentsync/main.go):90,
:239-244, :623-635 (usage); :846-892 (updateFlags, runUpdate,
updateCore); link recognition:
[`internal/orchestraupdate/layout.go`](../../../internal/orchestraupdate/layout.go):109-137,
:182-209.

## Related

- [install.md](install.md) — updating the CLI does not update
  installed agents.
- [uninstall.md](uninstall.md) — `uninstall cli` is the implemented
  removal of the command link, reusing this command's link
  recognition; `update` itself never deletes bundles, and neither
  does `uninstall cli`.
