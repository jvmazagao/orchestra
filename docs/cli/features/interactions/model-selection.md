---
type: Reference
title: model-selection — how an orchestra agent gets its model
description: >-
  The model-choice surfaces of the orchestra CLI: the direct
  commands' plain prompts and the interactive menu's guided flows —
  the exact prompts, the real user-flow cases, the shortcuts, and
  the stated limits. OpenCode only; Claude Code carries model
  inherit.
tags: [orchestra, cli, models, interactive, reference]
---

# model-selection

Implemented in the current source of this repository — a
description of the checkout, not a claim about any released
version.

**Scope.** Model choice exists only on the OpenCode side:
`install opencode` and `models opencode`, direct or through the
[interactive menu](interactive.md). A Claude Code install is
non-interactive — every generated agent carries Claude Code's
documented `model: inherit`, and nothing enumerates or prompts a
model there ([features/install.md](../../features/install.md)).

**One rule everywhere:** no default or inherited model is ever
written. A new agent gets an explicit choice; an existing agent
keeps the valid model line already in its own file (the one field
an install preserves); an existing file without a valid model line
refuses the run rather than being silently overwritten.

## Where the choices come from

Both surfaces list models by running the installed harness's own
documented `opencode models` command — no undocumented flags, no
JSON mode. If the listing cannot be run or parsed, the run fails
closed; an empty catalog is refused
([`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go):200-207).
Only listed IDs are ever accepted — nothing lets a user type an
unlisted model ID through either surface.

## The direct commands (plain prompts, unchanged)

- **`models opencode --global`** prompts **all seven** fixed
  agents, every run — a deliberate model-only UX: since the only
  thing this command changes is the model line, every agent gets an
  explicit new choice. Each prompt shows the numbered catalog; you
  answer with a **list number or a listed ID**
  ([`cmd/agentsync/main.go`](../../../../cmd/agentsync/main.go):1184-1193,
  :1337-1394). An empty, out-of-range, or unlisted answer is
  rejected with the reason and re-asked; a ctrl-d aborts before
  any write.
- **`install opencode --global`** prompts **only the new agents**
  — the fixed roles whose global file does not exist. Every
  existing agent is announced with the model its own file keeps
  and never prompted; with nothing new, the run prompts nothing
  and works non-interactively (:1196-1211, :1316-1328).
- Both commands prompt the same way under `--dry-run` — a full
  interactive preview that writes nothing. A prompted run without
  an interactive terminal fails closed before any write (:1342-1344).

## The interactive menu (huh prompts)

- **install (OpenCode):** a **multiselect** of the new agents only
  — existing agents are not offered. Nothing is preselected. An
  empty selection cancels; a **partial selection fails closed**,
  naming the unchosen agents — every new agent needs an explicit
  model, so there is no "install some, skip some" path
  ([`cmd/agentsync/interactive.go`](../../../../cmd/agentsync/interactive.go):284-311).
  Each chosen agent then gets a **select** of the catalog.
- **models:** a **multiselect** of which agents' models change.
  Every **unchosen** agent keeps the model in its own file — a
  partial selection is a normal, supported outcome here, unlike
  install (:321-347). Each chosen agent's select offers a
  **keep-current option first**, then the catalog; the keep
  option's value is the current model, and a catalog entry equal
  to it simply appears with the same value
  ([`internal/terminalui/ui.go`](../../../../internal/terminalui/ui.go):186-198).
- **Shortcuts:** the multiselect and the model selects carry huh's
  built-in filtering — press **`/`** to search a long catalog by
  text (the model select's title says so; the agent multiselect is
  filterable the same way) (:156-161, :213-217). The prompts are
  full-screen TUI renders; see the accessibility note in
  [interactive.md](interactive.md).
- **One selection, one apply.** After the choices are collected,
  plain **review lines** print — every agent either `new — model
  X`, `keeps the model in its own file (X)`, or `A -> B`
  (:391-405) — then the backend's dry run prints the real plan,
  then the apply confirm. The **same map** feeds the preview and
  the real pass; nothing is ever asked twice (:130-140).

## Cases (the actual user flows)

1. **Fresh OpenCode install (no agents on disk).** Direct: seven
   prompts. Menu: multiselect all seven (or cancel), one select
   per agent, review, preview, apply.
2. **Partial state (some agents installed).** Only the missing
   agents are offered anywhere; each existing file keeps its own
   model and is announced, never prompted.
3. **Nothing new.** Install prompts nothing; the direct command
   completes non-interactively, and the menu proceeds with an
   empty map and no prompts.
4. **Models with all seven installed.** Direct: seven prompts.
   Menu: pick the subset to change; the rest keep their current
   models — **including a model that no longer appears in the
   current catalog listing**, because the kept value is the file's
   own model line, not a catalog member
   ([`interactive.go`](../../../../cmd/agentsync/interactive.go):371-385).
5. **Models when an agent is not installed.** The menu fails
   closed first, telling you to run an install (:321-326); the
   direct command fails at the backend's byte-exact recognition
   instead — either way nothing is written.
6. **Cancel anywhere.** A ctrl-c or escape at any menu prompt ends
   the current operation with exit 0 and zero writes from it; a
   declined apply confirm is the same clean exit. Earlier completed
   menu operations keep their changes — the scoped cancellation
   contract is [interactive.md](interactive.md)'s.
7. **Catalog fails or is empty.** Both surfaces fail closed; the
   menu's per-agent select refuses an empty catalog explicitly.

## Limits (stated exactly)

- No implicit default, no inherited model — anywhere.
- Unlisted model IDs cannot be submitted on either surface; the
  direct command rejects a typed ID that is not in the listing,
  and the menu's selects offer only listed options plus
  keep-current.
- **No capability or tier ranking.** The CLI neither orders nor
  recommends models — the catalog renders in the `opencode models`
  listing's own order, and no hardcoded preference exists
  anywhere in this code.
- Non-TTY prompted runs fail closed; `TERM=dumb` is refused; the
  character-device check is a device check, not a true-TTY proof.
- The catalog depends on the installed `opencode` binary being
  runnable at that moment; a model chosen earlier that later
  vanishes from the catalog still keeps its place in an installed
  file — recognition compares bytes, not the catalog.

## Related

- [features/models.md](../../features/models.md) — the direct
  command's full contract.
- [features/install.md](../../features/install.md) — who gets
  prompted at install time, and why.
- [interactive.md](interactive.md) — the menu these flows live in.
