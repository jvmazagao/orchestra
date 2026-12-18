---
type: Architecture Note
title: Interactions — Charm Huh selected for the guided flows (implemented in current source)
description: >-
  Records the library decision for the guided interactive flows in
  the orchestra CLI — Charm Huh, user-approved at v2 (charm.land/
  huh/v2 v2.0.3) together with the Go minimum bump to 1.25.8 — and
  distinguishes the selected choice, the implemented current
  source, and what remains unverified: no validation run has been
  executed, and none is claimed.
tags: [orchestra, cli, interactions, library-decision]
status: draft
---

# Interactions — library decision

**Status: Draft — decision record. Selected and implemented; not verified.**
**Date: 2026-12-17.**

Three states are deliberately kept apart on this page:

1. **Selected.** The user approved **Charm Huh v2** — module
   `charm.land/huh/v2`, version `v2.0.3` — as the direct dependency
   for the guided flows, together with raising the module's Go
   minimum from the old `go 1.22` baseline to **`go 1.25.8`**. The
   choice is decided; it is not open for this page to revisit.
2. **Implemented.** The current source of this repository carries
   the dependency and the flows:
   [`go.mod`](../../../../go.mod) declares `go 1.25.8` (:3) and
   `charm.land/huh/v2 v2.0.3` as a direct requirement (:5-9, with
   `github.com/tidwall/jsonc` and `gopkg.in/yaml.v3`); the wrapper
   is [`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go)
   and the menu is
   [`cmd/agentsync/interactive.go`](../../../../cmd/agentsync/interactive.go).
   A description of the checkout, not a claim about any released
   version.
3. **Unverified.** No validation has been executed for this page —
   tests are authored and the operator owns every run. The page
   stays `status: draft` until that lands, and no "verified" field
   is asserted anywhere in this bundle.

## 1. Problem

Interaction was hard to discover. Model prompting in
[`cmd/agentsync/main.go`](../../../../cmd/agentsync/main.go) was
plain `bufio` question-and-answer — numbered list or typed listed
ID, no default inherited — with a single stdin character-device
check, and no menu, no back-stepping, no guided path for anyone who
did not already know the commands. (The original note's line
citations predate the current file; the plain-prompt collector is
`promptModelChoices` at :1330-1373 today, and the direct commands
still use it unchanged.)

## 2. Decision

Adopt **Charm Huh** as a direct dependency for the guided flows:
the `orchestra interactive` entry point uses it for menus,
multiselects, searchable selects, and confirmations that collect
intent before anything runs. Direct Bubble Tea was ruled out — its
state/render model serves persistent full-screen apps, out of
scope here. **Existing explicit commands are retained, not
replaced** — and that is how it landed: the direct commands keep
their plain prompts, and the menu runs the same Go handler cores
the commands run, never a subprocess
([`cmd/agentsync/interactive.go`](../../../../cmd/agentsync/interactive.go):3-17).

### Go minimum

The adoption required raising the module's Go minimum. The user
approved the bump explicitly; the local authority for what this
module now requires is
[`go.mod`](../../../../go.mod) (`go 1.25.8`, :3). The upstream
reference for what the huh release itself declares is the official
tag's module file —
`https://github.com/charmbracelet/huh/blob/v2.0.3/go.mod` — cited
here as a reference for the operator's own review; **no network
access was used while writing this page, and nothing here claims
that URL's contents were fetched or checked**.

## 3. Alternatives considered

- **Keep the existing `bufio` prompts.** Rejected as the primary
  guided surface: navigation and discovery were the problem. The
  prompts survive untouched inside the direct commands, where they
  remain the documented UX.
- **Direct Bubble Tea.** Rejected: a state-and-render loop for
  persistent full-screen apps, out of scope. Huh's dependency tree
  does bring Bubble Tea (and Lip Gloss) transitively — visible in
  `go.mod`'s indirect block — so "no direct Bubble Tea" was never
  "no Charm module ever reaches `go.sum`".
- **Lip Gloss directly.** Rejected: styling alone solves neither
  discovery nor navigation.

## 4. What the decision does not change

- Existing explicit commands and flags stay as they are. At the
  time of this decision the menu was a separate, explicit-only
  entry and a bare `orchestra` exited 2 — that part is
  **superseded in the current checkout**: a bare `orchestra` now
  opens the exact same menu, which main normalizes to the same
  interactive call
  ([`main.go`](../../../../cmd/agentsync/main.go):643-689). No
  automatic action comes with it — nothing runs until it is chosen
  and confirmed in the menu — and the explicit commands and flags
  themselves are untouched.
- Model semantics are untouched: no implicit default, no inherited
  model, anywhere — the menu asks or keeps, never assumes.
- `install claude` stays noninteractive — every generated agent
  keeps `model: inherit` — and the menu's Claude flow adds no
  prompts to it.
- `--dry-run` keeps meaning "interactive preview … writes nothing"
  in the direct commands; the menu's flows reuse the backends'
  own dry-run passes rather than inventing new preview semantics.
- No new flags were introduced for any of this; the menu takes no
  arguments at all.

## 5. Architecture as built

- The UI collects intent and options only; planning and execution
  stay in the shared backend cores the direct commands already run
  — no subprocess/shell wrapping, one rule set for command and
  menu ([`interactive.go`](../../../../cmd/agentsync/interactive.go):115-140,
  :183-185, :209-211, :235-237, :250-254, :273).
- Preview performs no writes; operations run only after an
  explicit confirmation.
- Cancel before execution: nothing changed by the cancelled
  operation. Cancel mid-mutation: the backend rolls back
  best-effort; no global transaction is claimed.
- TTY detection covers input **and** output (stdin and stdout
  character-device checks, :46-49); a `TERM=dumb` terminal is
  refused explicitly before any form renders — huh's accessible
  mode is never silently enabled
  ([`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go):77-92).
  Keyboard-accessible and screen-reader behavior is **not**
  guaranteed; no accessibility claim is made anywhere in this
  bundle.
- The UI never logs secrets — plans and errors report paths and
  reasons, never file contents.

## 6. Scope (as built)

- `orchestra interactive` is the guided entry; the menu offers
  install, models, uninstall, update, and exit. `validate` and
  `plugin` have no interactive form and stay direct-command-only
  ([`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go):94-97).
- `update` needs the network and has no dry run; the menu asks one
  explicit network confirmation and invents no preview
  ([`interactive.go`](../../../../cmd/agentsync/interactive.go):260-274).
- `uninstall` is implemented and executable from both the direct
  commands and the menu
  ([features/uninstall.md](../../features/uninstall.md)).

## 7. Requirements matrix

| Area | Direct command (evidence) | Menu flow (evidence) |
| --- | --- | --- |
| install opencode | prompts only NEW agents, plain reads ([`main.go`](../../../../cmd/agentsync/main.go):1196-1211) | multiselect of new agents + searchable per-agent select; all-or-cancel ([`interactive.go`](../../../../cmd/agentsync/interactive.go):284-311) |
| install claude | noninteractive, `model: inherit` | plan → confirm → apply, no prompts ([`interactive.go`](../../../../cmd/agentsync/interactive.go):171-186) |
| models opencode | prompts all seven, no defaults ([`main.go`](../../../../cmd/agentsync/main.go):1184-1193) | choose a subset; the rest keep their own file's model; one map feeds preview and apply ([`interactive.go`](../../../../cmd/agentsync/interactive.go):321-347, :371-385) |
| update | network required; no dry-run | one network confirm, then the exact command core ([`interactive.go`](../../../../cmd/agentsync/interactive.go):264-274) |
| uninstall | three single-target commands, literal `yes` ([features/uninstall.md](../../features/uninstall.md)) | same handlers, huh confirm ([`interactive.go`](../../../../cmd/agentsync/interactive.go):243-258) |
| `--yes` | not supported anywhere | not introduced |

## 8. Non-goals

- A full-screen persistent dashboard (out of scope).
- Any dependency migration beyond the one approved addition;
  `go.mod` and `go.sum` changes are limited to the huh adoption and
  its transitive requirements.
- Any accessibility or screen-reader guarantee.

## 9. huh v2 API surfaces used (from this repository's source)

The exact huh API this kit calls, cited from the wrapper — evidence
of what the integration actually uses, not external documentation
claims:

- `huh.NewForm` / `huh.NewGroup` with `WithInput`/`WithOutput`
  ([`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go):84);
  `huh.ErrUserAborted` mapped to the package's `ErrCancelled`
  (:86-87).
- `huh.NewSelect[string]` — the menu, the install environment, the
  uninstall target, and each per-agent model select
  (:100-110, :117-124, :131-139, :213-217), each with `Title`,
  `Options`, `Value`, and `Height`.
- `huh.NewMultiSelect[string]` with `Filterable` — the agent
  multiselects (:156-161).
- `huh.NewConfirm` with `Affirmative`/`Negative` — the apply and
  update confirms (:225-229, :237-241).
- `huh.NewOption` throughout for label/value pairs.

## 10. Acceptance and validation (user-run — nothing was executed)

Tests are **authored, not run**: no agent executed any check for
this page, and none of what follows is a pass claim.

- [`internal/terminalui/ui_test.go`](../../../../internal/terminalui/ui_test.go)
  — TERM=dumb refusal, ctrl-c → cancelled, keep-current option
  ordering, empty-ID no-op, print seams.
- [`cmd/agentsync/interactive_test.go`](../../../../cmd/agentsync/interactive_test.go)
  — the merge that pins "unchosen means keep", the fail-closed
  partial selection, the models-requires-all-installed rule, review
  rendering, the menu-abort exit mapping, the huh confirm adapter,
  the no-argument and no-TTY refusals, the plan→confirm→apply
  ordering with zero writes on decline or cancel, and the one
  shared models map across preview and apply.
- Operator-owned runs: `make changed`, `go run ./cmd/agentsync
  validate`, and `go mod tidy`/`make fmt` housekeeping.

This page stays `status: draft` until the operator's validation
run lands; the doc lifecycle does not invent a verified field.

## 11. Residual risks and open questions

- **Upstream API drift.** The integration is pinned at `v2.0.3`;
  any future bump re-opens the compatibility review against that
  tag's own module file.
- **Non-TTY and accessibility.** Behavior when input or output is
  not a usable terminal is fail-closed by design (refusal, not
  half-working rendering); keyboard-accessible and plain-text modes
  are not guaranteed. The character-device check is not a proof of
  a true TTY, and no stronger claim is made.
- **Menu scope.** Whether the menu ever grows flows for `validate`
  or `plugin` (both fine non-interactively today) is a future
  decision, not proposed here.

## 12. Evidence

Paths relative to this note:

- [`go.mod`](../../../../go.mod) — :3 `go 1.25.8`; :5-9 direct
  requirements: `charm.land/huh/v2 v2.0.3`,
  `github.com/tidwall/jsonc`, `gopkg.in/yaml.v3`; indirect Charm
  tree (bubbles, bubbletea, lipgloss) at :11-35.
- [`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go)
  — the huh wrapper: seams, cancellation mapping, TERM=dumb
  refusal, every prompt surface.
- [`cmd/agentsync/interactive.go`](../../../../cmd/agentsync/interactive.go)
  — the menu, the flows, the plan→confirm→apply skeleton.
- [`cmd/agentsync/main.go`](../../../../cmd/agentsync/main.go) —
  the direct commands' unchanged plain prompts (:1345-1388) and
  the dispatch, now carrying the bare-menu normalization
  (:643-689).
- Upstream reference (not fetched, not verified here):
  `https://github.com/charmbracelet/huh/blob/v2.0.3/go.mod`.
- Related: [features index](../../features/index.md),
  [uninstall](../../features/uninstall.md),
  [interactive](interactive.md),
  [model-selection](model-selection.md),
  [design index](../../../design/index.md).
