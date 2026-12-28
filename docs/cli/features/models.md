---
type: Reference
title: models — the orchestra models command
description: >-
  The orchestra models command: how it changes only the model
  frontmatter line of the eight installed OpenCode agents, its
  byte-exact recognition and refusal rules, its recomposition under
  the saved starter-skill selection, and its exit codes.
tags: [orchestra, cli, models, opencode]
---

# models

`orchestra models opencode --global [--kit path] [--dry-run]`

Changes **only the `model` frontmatter line** of the eight installed
OpenCode agents — the global config, skills, and every other file are
untouched. `--global` is required; `opencode` is the only target
(there is no `models claude`, and no Claude Code model selection is
included: Claude installs are non-interactive with
`model: inherit`).

## Contract

- **Prompts all eight fixed agents, every run.** A deliberate
  model-only UX: since the only thing this command changes is the
  model line, every agent gets an explicit new choice. Prompts happen
  even under `--dry-run` — a full interactive preview that writes
  nothing — and require an interactive terminal; non-interactive input
  fails closed before any write. Choices come from the documented
  `opencode models` listing (pick by list number or ID); empty,
  placeholder, or malformed choices are rejected, and a listing that
  cannot be run or parsed fails closed.
- **Recomposes under the saved selection — never re-enables.** The
  byte-proof composes each agent under the same starter-skill
  selection the install resolved — the saved selection state, or
  the legacy full catalog when no state exists — so it never
  re-enables an unselected skill and never writes the selection
  state; a state that exists but cannot be read or validated
  refuses the run. There is no `--skills` flag here — reconfigure
  by rerunning [install](install.md) with one.
  ([`internal/opencodeinstall/update.go`](../../../internal/opencodeinstall/update.go):79-84,
  :114-121)
- **Byte-exact recognition.** Each of the eight
  `<root>/agents/<id>.md` files must still be exactly what this
  installer composed from the kit under the file's own model. An
  agent that is missing (run `install opencode` first), was edited
  by hand or by another tool, or drifted because the kit changed
  since install refuses the whole run — regenerate by cleaning up
  and reinstalling instead. A symlinked global root or agents
  directory is likewise refused.
- **The install manifest is refreshed.** Because the run has
  proven every agent file byte-identical to what this kit
  composes, it records all eight agents' final bytes in
  `<root>/.orchestra/install-manifest.json` — seeding an absent
  manifest whole, moving a changed agent's record to its new hash
  in the same run that writes the file, and refusing to overwrite
  a foreign or unreadable manifest, exactly as the installer does
  ([`internal/opencodeinstall/update.go`](../../../internal/opencodeinstall/update.go):403-473).
- **Writes.** Each changed file gets a unique timestamped backup
  first, then the new content is written atomically and verified; on
  any failure everything is rolled back, restoring originals most
  recent first, and a backup whose restore fails is kept and named.
  Unchanged agents are not rewritten.

## In the interactive menu

The direct command above is unchanged: plain prompts, all eight
agents, every run. The `models` flow of `orchestra interactive`
collects the same kind of map through huh prompts instead: it asks
**which** agents' models change (a multiselect over the eight),
offers each chosen agent the listed catalog with a keep-current
option first, and merges every unchosen agent's own file model into
the map — so a partial selection means "the rest keep their
current models", not a refusal. The resolved map prints as review
lines, the backend's dry run prints the real plan, and the same
map feeds the preview and the real pass — nothing is selected
twice. An agent with no installed model fails closed first,
pointing at `install`. The exact flow, its cases, and its limits:
[interactions/model-selection.md](interactions/model-selection.md).

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Success — including a clean dry-run preview and a nothing-to-change run |
| 1 | Refusal or failure: missing/edited/drifted agent, unsafe environment or anchors, an invalid saved selection, non-interactive prompt, write failure rolled back |
| 2 | Usage error, unknown target, or a kit source that cannot be resolved |

Source: [`main.go`](../../../cmd/agentsync/main.go):1131 (runModels),
:1248 (the shared install/models seam), :1410 (promptModelChoices);
the backend:
[`internal/opencodeinstall/update.go`](../../../internal/opencodeinstall/update.go):90
(RunModelsUpdate — recognition and the refusal on drift), :114-121
(the selection recomposition). Apply, rollback, and the manifest
refresh live in the same file.

## Example

From a terminal:

```sh
orchestra models opencode --global --dry-run   # answer eight prompts, review the preview
orchestra models opencode --global             # answer again, apply
```

## Related

- [install.md](install.md) — install first; existing agents keep
  their model line through reinstalls, and only new agents are
  prompted there.
- [uninstall.md](uninstall.md) — the reverse surface: moves the
  manifest-recorded agent files into backups, never deletes.
- [interactions/model-selection.md](interactions/model-selection.md)
  — the guided model-choice flows the interactive menu adds over
  this same backend.
