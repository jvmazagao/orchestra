---
type: Reference
title: help and version — the orchestra help and version commands
description: >-
  The orchestra version, help, -h, and --help commands and what a
  bare orchestra invocation opens: what each prints, the exit
  codes, and why the usage text is the authoritative command
  surface.
tags: [orchestra, cli, help, version]
---

# help and version

`orchestra version` · `orchestra help` / `-h` / `--help` · `orchestra` (bare)

## version

- Prints `orchestra <version>` to stdout and exits 0.
- A local build reports `dev`; release builds inject the tag at build
  time with `-ldflags "-X main.version=<tag>"`.
- Any extra argument is a usage error (exit 2).

Source: [`main.go`](../../../cmd/agentsync/main.go):660-665 (the
dispatch case), :699 (the `version` variable), :126-128 (the usage
line).

## help

- `orchestra help`, `orchestra -h`, and `orchestra --help` print the
  full usage text to stdout and exit 0.
- Running `orchestra` with **no arguments** opens the interactive
  menu — the exact same menu `orchestra interactive` opens, with no
  new automatic action: nothing runs until it is chosen and
  confirmed there. Without an interactive terminal (stdin or stdout
  not a TTY) the run fails closed with exit 1, not a usage error —
  the menu's contract is
  [interactions/interactive.md](interactions/interactive.md).
- An **unknown command** prints an error naming the supported
  commands — `validate, install, interactive, models, plugin,
  uninstall, update, version` — then the usage text to stderr, and
  exits 2.

The usage text is the authoritative command surface — one text,
printed by every path that prints it, living at
[`main.go`](../../../cmd/agentsync/main.go):68-641.

This page documents only the top-level help behavior; nothing here
claims how `--help` behaves inside individual subcommands.

Source: [`main.go`](../../../cmd/agentsync/main.go):643-689.

## Related

- [index.md](index.md) — the command map and shared conventions.
