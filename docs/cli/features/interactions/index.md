---
okf_version: "0.2"
---

# CLI interactions

Documentation-only notes for the guided interactive surface of the
`orchestra` CLI. Nothing here is auto-loaded: no tool, role, skill,
hook, or harness reads these notes, and they change no code,
configuration, or behavior. Each page describes the current source
of this repository at its last update — a description of the
checkout, not a guarantee about any released version.

- [Library decision: Charm Huh for the guided flows](library-decision.md)
  — the selected design choice, **user-approved and implemented in
  the current source**: `go.mod` pins `charm.land/huh/v2 v2.0.3`
  with `go 1.25.8`. Kept at `status: draft` until the operator's
  validation run lands; nothing here is marked verified.
- [interactive](interactive.md) — the `orchestra interactive` menu:
  its contract, the stdin/stdout terminal requirement, the
  TERM=dumb refusal, the starter-skills multiselect both install
  flows ask, and the scoped cancellation semantics.
- [model-selection](model-selection.md) — how a model gets chosen,
  in the direct commands and in the menu: the exact prompts,
  cases, shortcuts, and limits.

The direct commands are unchanged by all of this: they keep their
plain prompts. The menu itself is reached both ways in the current
checkout — the explicit `orchestra interactive` command and a bare
`orchestra`, which main normalizes to the same call
([`cmd/agentsync/main.go`](../../../../cmd/agentsync/main.go):643-689)
— and the bare form adds no automatic action: nothing runs until it
is chosen and confirmed in the menu.

Related: [features index](../../features/index.md) ·
[uninstall](../../features/uninstall.md) ·
[design index](../../../design/index.md)
