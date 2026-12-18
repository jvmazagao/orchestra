---
type: Reference
title: orchestra CLI — feature pages
description: >-
  Navigation concept for the orchestra CLI feature-page bundle: one
  page per command's implemented contract, with the reserved index.md
  carrying the command map and the conventions every command shares.
tags: [orchestra, cli, reference]
---

# orchestra CLI — feature pages

One page per CLI feature: what the command does today, its exact
contract (flags, scope, refusals, exit codes), and the source that
implements it. The bundle's reserved [index.md](index.md) carries
the command map, how to run the CLI, and the conventions every
command shares.

These pages are subordinate to the code: the authoritative CLI is
[`cmd/agentsync/main.go`](../../../cmd/agentsync/main.go), and where
a page and the code seem to disagree, the code wins
([`docs/design/source-of-truth.md`](../../design/source-of-truth.md)).
Every page here documents an implemented contract of the current
source — [uninstall.md](uninstall.md) was rewritten from its
earlier `status: draft` proposal when the three uninstall commands
landed. The guided `interactive` menu flows live in the sibling
[interactions bundle](interactions/index.md).

## Validation belongs to the operator

Nothing in these pages asks an agent to run checks. The operator runs
the validation suite — for example `make changed` and
`go run ./cmd/agentsync validate` — while agents make code and
documentation changes only, then hand off.
