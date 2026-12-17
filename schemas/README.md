# Kit schemas (neutral reference)

This directory documents the schemas of every file an agent kit is made of.
The reference is deliberately **neutral**: it describes only kit-internal
semantics. It contains no harness-specific configuration, and `agentsync
validate` checks only what is documented here — passing validation says
nothing about whether any external harness would accept the kit.

Validation is **strict**: YAML files reject unknown fields, so every schema
below is closed.

## Canonical enumerations

| Concept     | Allowed values                                             |
| ----------- | ---------------------------------------------------------- |
| Tools       | `read`, `search`, `shell`, `edit`, `web`                   |
| Tiers       | `maestro`, `fast`, `strong`                               |
| Hook events | `after_edit`, `before_shell`, `before_finish`, `session_start` |

> **Naming change (breaking):** the top tier is `maestro`, renamed from
> `orchestrator`. This is a breaking change to the schema vocabulary:
> `orchestrator` is no longer accepted as a role `model_tier`, a tool's
> `tiers` entry, or a target tier key, and the shipped role file is
> `roles/maestro.md`. Kits that still use `orchestrator` as a tier fail
> validation until updated (role names themselves are not a closed set —
> only tier values are).

## agentsync.yaml

Maps tiers to tools, explicitly per tool, and declares optional targets.

```yaml
version: 1

tools:
  read:                 # tool name; must be one of the canonical tools
    tiers: [maestro, fast, strong]   # tiers allowed to use this tool

targets:                # optional; may be omitted entirely
  example-target:       # target name; must be kebab-case
    maestro:       # tier key; must be one of the canonical tiers
      enabled: false    # optional; defaults to false
      model: "REPLACE_WITH_INSTALLED_MODEL"
```

Rules:

- `version` is required and must be `1`.
- `tools` is required. Each key must be a canonical tool (subset allowed —
  an omitted tool is simply not granted to any tier). Each tool must list a
  **non-empty** set of tiers with no duplicates, and every tier must be one
  of the canonical tiers.
- `targets` is optional. Target names must be kebab-case; tier keys must be
  canonical tiers. For every **enabled** target tier:
  - `model` must be non-empty and must not be a placeholder (a string
    containing `PLACEHOLDER` or starting with `REPLACE_WITH`);
  - the tier must be granted by at least one tool in the `tools` mapping.
- `model` values are opaque strings. agent-kit does not know any harness's
  model IDs and never verifies them against an installed tool. Placeholders
  are only permitted on disabled entries, and exist purely to illustrate the
  schema.

## roles/&lt;name&gt;.md

One file per role, named after the role (kebab-case), with YAML frontmatter
followed by a markdown body.

```markdown
---
name: maestro
description: Plans work, delegates to fast and strong tiers, and verifies results.
model_tier: maestro
capabilities: [read, search, shell, web]
skills: []
---

# Maestro

Role instructions...
```

Rules:

- `name` is required, must be kebab-case, and must match the file name
  (`roles/<name>.md`).
- `description` is required and non-empty.
- `model_tier` is required and must be one of the canonical tiers.
- `capabilities` is required, non-empty, without duplicates, and every entry
  must be a canonical tool. (It is the role author's job to keep capabilities
  consistent with the tool mapping agentsync.yaml grants to that model_tier;
  Phase 1 does not cross-check the two.)
- `skills` is optional (defaults to none). Every entry must be kebab-case and
  must exist as `skills/<entry>/SKILL.md` inside the kit.
- A kit must define at least one role.

## skills/&lt;name&gt;/SKILL.md

One directory per skill, containing `SKILL.md` with frontmatter and a body,
following the Agent Skills standard fields. Skills are optional; a kit may
have none.

```markdown
---
name: my-skill
description: One-line description of what the skill does.
license: MIT
compatibility: requires agents with SKILL.md support
metadata:
  author: someone
---

Skill instructions...
```

Rules:

- `name` is required, must be kebab-case, and must equal the skill's
  directory name.
- `description` is required and non-empty.
- `license` is optional; when present it must be a non-empty string (e.g. an
  SPDX identifier).
- `compatibility` is optional; when present it must be a non-empty string
  describing compatibility constraints.
- `metadata` is optional; when present it must be a non-empty mapping of
  arbitrary keys and values.

## hooks.yaml

Optional in Phase 1 (a kit without the file is valid). When present, the file
is a **bare YAML list** of hooks; an empty hook list is written as `[]`.

```yaml
[]
```

Each entry has exactly three fields:

```yaml
- on: after_edit          # required; canonical hook event
  run: make fmt           # required; Make target command or kit script path
  blocking: true          # required boolean
```

Rules:

- `on` must be one of the canonical hook events.
- `run` is a command or script path, restricted to exactly one of:
  - a Make target command: exactly `make fmt`, `make lint`, `make test`, or
    `make changed` (matched as exact strings); or
  - a non-empty **relative** path to an existing script inside the kit
    (absolute paths and any `..` segment are rejected).

  Arbitrary shell strings (`sh -c ...`, `make fmt && ...`, `make <other
  target>`) are rejected. This restriction is intentional: the kit's user
  contract is that all agents and hooks only call Make targets, and scripts
  referenced by hooks in later phases must themselves call those targets.
- `blocking` must be present and a boolean. Its meaning (`true` = a failure
  blocks the triggering action, `false` = best effort) is documented for
  later phases; Phase 1 never executes hooks.
- The document must be a list, not a mapping; a null document is invalid —
  use `[]` for "no hooks". Unknown fields are rejected.

## AGENTS.base.md

Required. Neutral base instructions shared by every agent composed from the
kit. Must exist and be non-empty. It must not contain harness-specific
configuration.

## Shared conventions

- **kebab-case** means `^[a-z0-9]+(-[a-z0-9]+)*$`: lowercase letters and
  digits, single hyphens as separators, no leading or trailing hyphen.
- **Path safety**: every path coming from kit configuration (hook `run`
  script paths, role `skills` references) is resolved with a traversal
  guard — absolute paths, empty paths, and any `..` segment are rejected
  before the path is joined to the kit root. Make target commands
  (`make fmt`, `make lint`, `make test`, `make changed`) are matched as
  exact strings and never resolved as paths. The check is lexical;
  symlinks are not resolved.
- **Placeholders**: model values that contain `PLACEHOLDER` or start with
  `REPLACE_WITH` are treated as illustrative placeholders and are invalid on
  enabled target tiers.
