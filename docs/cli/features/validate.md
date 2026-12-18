---
type: Reference
title: validate — the orchestra validate command
description: >-
  The read-only orchestra validate command: what it checks, the --kit
  resolution rules shared by every kit-sourced command, and its output
  and exit codes.
tags: [orchestra, cli, validate]
---

# validate

`orchestra validate [--kit path]`

Checks that a kit's schemas and cross-references are complete and
consistent. **Read-only** — nothing is written anywhere.

## Contract

- **Flags:** `--kit path` only. Any positional argument is a usage
  error (exit 2).
- **Kit resolution** — the `--kit` default, shared by every
  kit-sourced command
  ([`main.go`](../../../cmd/agentsync/main.go):106-126, :637-720):
  1. An explicit `--kit` always wins and never falls back: it must
     name an existing directory.
  2. Otherwise the packaged kit beside the executable's real path
     (symlinks resolved): a real, non-symlink `kit/` directory holding
     a regular `kit/agentsync.yaml` marker.
  3. A `kit/` that exists but is invalid — symlinked, a
     non-directory, or a missing/non-regular marker — fails closed
     with a repair hint; it never silently falls back.
  4. Otherwise the current directory, only when it is itself a kit
     root (a regular `agentsync.yaml`).
  5. Anything else is a clear error naming `--kit`. No upward, home,
     or registry search is ever performed.

## Output and exit codes

| Case | Output | Exit |
|---|---|---|
| Valid kit | `OK: <root> is a valid agent kit` (stdout) | 0 |
| Invalid kit | `invalid kit: … (N problems)` + one line per problem (stderr) | 1 |
| Kit source cannot be resolved | error naming `--kit` (stderr) | 2 |
| Extra argument / bad usage | error + usage (stderr) | 2 |

([`main.go`](../../../cmd/agentsync/main.go):722-747)

## Examples

From a repository checkout (the checkout root is a kit root):

```sh
go run ./cmd/agentsync validate
```

Against an explicit kit:

```sh
orchestra validate --kit path/to/kit
```

## Related

- [install.md](install.md) — every install re-validates the kit
  first; an invalid kit installs nothing.
- [index.md](index.md) — shared conventions and the command map.
