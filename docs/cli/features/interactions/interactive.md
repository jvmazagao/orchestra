---
type: Reference
title: interactive — the orchestra interactive menu
description: >-
  The orchestra interactive menu — the `orchestra interactive`
  command and a bare `orchestra`: the guided menu over install,
  models, uninstall, and update, its terminal requirements and
  TERM=dumb refusal, the starter-skills question both install flows
  ask, the plan-confirm-apply ordering, and the exact scoped
  cancellation semantics.
tags: [orchestra, cli, interactive, huh, reference]
---

# interactive

`orchestra interactive` · `orchestra` (bare)

Implemented in the current source of this repository — a
description of the checkout, not a claim about any released
version. The library behind the prompts is Charm Huh v2
(`charm.land/huh/v2 v2.0.3`), recorded in
[library-decision.md](library-decision.md).

## Contract

- **Two entry points, one menu.** Both the explicit `orchestra
  interactive` command and a bare `orchestra` open the exact same
  menu: main normalizes an empty argument list to the interactive
  call, so nothing differs below dispatch
  ([`main.go`](../../../../cmd/agentsync/main.go):643-689). The
  bare form adds no automatic action — nothing runs until a flow is
  chosen, previewed, and confirmed in the menu.
- **No arguments of its own.** The menu takes none: an argument
  after `interactive` is a usage error, exit 2
  ([`cmd/agentsync/interactive.go`](../../../../cmd/agentsync/interactive.go):38-45),
  and a bare `orchestra` given any argument dispatches to that
  command instead of opening the menu.
- **A terminal is required — input and output.** Both stdin and
  stdout must be character devices (the standard
  `os.ModeCharDevice` check — a device check, not a proof of a
  true TTY, and no stronger claim is made here). Without one, the
  run refuses before any form renders — "orchestra: the
  interactive menu requires an interactive terminal (stdin/stdout
  is not a TTY); use orchestra --help to see the non-interactive
  command forms" — and exits 1 (:46-49).
- **`TERM=dumb` is refused explicitly.** The huh library ships an
  accessible non-TUI mode; this kit never silently enables it — a
  `TERM=dumb` terminal gets an explicit refusal pointing at the
  non-interactive command forms, a deliberate fail-closed choice
  over half-working rendering
  ([`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go):77-92).
- **The menu.** Exactly the flows that have an interactive form:
  **install, models, uninstall, update, evaluate, exit** ([evaluate](../evaluate.md)
  only reads and reports). `validate` and
  `plugin` have none — their non-interactive commands are the
  documented way to run them (:94-112).
- **Same handlers, no subprocess.** Every flow runs the same Go
  handler cores the direct commands run — the shared setup and
  core functions `main.go` defines — so a menu run and a command
  run cannot drift in behavior, and no flow gains new write
  powers ([`interactive.go`](../../../../cmd/agentsync/interactive.go):3-17,
  :49-73; [`main.go`](../../../../cmd/agentsync/main.go):622-625).

## The flow skeleton: plan → confirm → apply

Every writing flow crosses the same seam
([`interactive.go`](../../../../cmd/agentsync/interactive.go):109-128):

1. **Preview.** The backend's own dry-run pass writes nothing. The
   install flows print only a count of agents and skills, any
   skipped item and the warnings; the models flow prints its
   changes. The full install plan is the direct command's
   `--dry-run`.
2. **Confirm.** A huh `Apply these changes?` confirm (Apply /
   Cancel). A decline is a clean exit 0.
3. **Apply.** Only an accepted confirm runs the real pass — and
   the backends re-derive and re-check their own plans from the
   world at that point, exactly as they do for the direct
   commands.

For the OpenCode install and models flows, the model choices are
collected **once** and the same map feeds both the preview and the
apply — the user is never asked to select anything twice
(:130-140). Both install flows also collect the starter-skill
selection **once**, before the plan — an explicit selection that
feeds the dry-run preview and the real pass unchanged
([`interactive.go`](../../../../cmd/agentsync/interactive.go):381-426,
:428-450). Update has no dry run and the flow invents none: one
explicit network confirmation, then the exact `update` core, its
phases rendered as a spinner and its result as the quiet summary
(:255-292).

## Cancellation — scoped, stated exactly

A ctrl-c or escape at **any** prompt surfaces as the UI's
cancelled signal and ends the **current operation** cleanly: exit
0, a cancellation line, and none of *that* operation's writes. The
line makes exactly this scoped claim and no more: *operations
already completed earlier in the session keep their changes* — a
menu session that applied an install and then cancels the uninstall
has still applied the install (:76-94; usage text
[`main.go`](../../../../cmd/agentsync/main.go):626-632). Declining
an apply confirm is the same clean exit.

## The flows

- **install** — pick the harness first (:173-188).
  - Both flows ask the **starter-skills question** once, after any
    model prompts: the mandatory context-task is printed as
    required above the rows and is never a toggle, every other
    starter skill is a row carrying its own description, and the
    three research skills are ONE row. A saved selection
    prepopulates the rows; with none saved nothing is preselected
    and a notice names the kept-but-not-enabled state of any skill
    already on disk — an empty answer is a real answer,
    context-task alone, and a saved state that cannot be read
    fails closed before the form ever renders (:381-395). The same
    explicit selection feeds the preview and the apply. The direct
    commands never prompt for skills — `--skills` on either
    install command parses a value and stays non-interactive,
    Claude included.
  - *OpenCode:* only the **new** agents (existing files keep their
    own models and are never offered) are offered in a multiselect;
    an empty selection cancels; a partial one fails closed naming
    the unchosen agents — every new agent needs an explicit model
    (:308-343). Each chosen agent gets a searchable model select,
    the review lines print, then plan → confirm → apply with the
    same models and the same skills selection (:222-244).
  - *Claude:* the starter-skills question, then plan → confirm →
    apply — no model prompts at all; every generated agent carries
    `model: inherit` (:190-212).
- **models** — requires all seven agents installed (an agent with
  no installed model fails closed, pointing at `install` first,
  :321-326). A multiselect asks which agents' models change;
  every unchosen agent keeps the model in its own file — including
  a model that no longer appears in the harness's current catalog
  listing. Each chosen agent's select offers a keep-current option
  first, then the catalog. The merged map prints as review lines
  and feeds one preview and one apply (:321-347, :371-405,
  :220-238). Exact UX: [model-selection.md](model-selection.md).
- **uninstall** — pick the target (opencode, claude, cli), then
  the same plan → confirm → apply as the direct commands, with the
  huh confirm in place of the typed `yes` (:243-258, :142-152).
  The contract being applied is
  [features/uninstall.md](../../features/uninstall.md).
- **update** — one network confirmation, then the exact `update`
  core (:255-292). While it runs, the phases render as one
  indeterminate spinner line — *Checking for updates…*,
  *Downloading bundle…*, *Installing update…* — drawn with the Go
  standard library only
  ([`internal/terminalui/progress.go`](../../../../internal/terminalui/progress.go):113-184)
  and cleared before the result prints, so nothing interleaves. No
  technical log lines ever reach the menu: success is the quiet
  summary, and a failure is a friendly account that claims only
  what the core guarantees (a refusal changed nothing, an invalid
  kit installed nothing, a prior version is never deleted) and
  points at `orchestra update --verbose` for the diagnosis — the
  menu's one mention of that flag (:294-318). Declining the
  confirm prints the cancellation line through the same writer
  (:264-272).

## Fail-closed posture

Every flow fails closed rather than guessing: a model catalog
that cannot be listed or parsed is an error, an empty catalog is
refused
([`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go):200-207),
a saved starter-skill selection that cannot be read or validated
fails closed before the skills form ever renders
([`cmd/agentsync/interactive.go`](../../../../cmd/agentsync/interactive.go):381-395),
and operational failures exit 1. Nothing interactive ever writes
before its confirm.

## Accessibility

**No guarantee is claimed.** The prompts are full-screen TUI
renders; no screen-reader, keyboard-accessibility, or plain-text
mode is promised, and the `TERM=dumb` refusal above is exactly
where a would-be degraded mode was declined in favor of failing
closed. The non-interactive command forms are the documented
fallback for every flow.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Completed, exited, or cancelled (the current operation wrote nothing) |
| 1 | Operational failure, or the stdin/stdout terminal requirement unmet |
| 2 | Usage error — any argument |

Both entry points share this table: a bare `orchestra` without an
interactive terminal exits 1, never a usage 2.

([`cmd/agentsync/interactive.go`](../../../../cmd/agentsync/interactive.go):16-17,
:37-76.)

## Related

- [model-selection.md](model-selection.md) — the model-choice UX in
  detail.
- [library-decision.md](library-decision.md) — why Charm Huh.
- [features index](../../features/index.md) — the direct commands'
  contracts; [uninstall](../../features/uninstall.md) for the
  uninstall target the menu shares.
