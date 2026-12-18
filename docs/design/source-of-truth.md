---
type: Reference
title: Source of truth - which files are authoritative for which facts
description: >-
  A map from agent-kit facts to the file that is authoritative for them,
  so this documentation bundle and the schema/README reference never
  silently disagree.
tags: [agent-kit, source-of-truth, reference]
---

# Source of truth

This bundle describes *why* agent-kit is shaped the way it is; it is not
the authoritative statement of *what* any schema, rule, or enumeration is.
That authority lives in the files below. When this bundle and one of
these files appear to disagree, the file listed here wins, and this
bundle should be corrected.

| Fact | Authoritative file |
| --- | --- |
| Canonical tool names (`read`, `search`, `shell`, `edit`, `web`) | `internal/kit/kit.go` (`CanonicalTools`), mirrored in `schemas/README.md` |
| Canonical tiers (`maestro`, `fast`, `strong`) | `internal/kit/kit.go` (`Tiers`), mirrored in `schemas/README.md` |
| Canonical hook events | `internal/kit/kit.go` (`HookEvents`), mirrored in `schemas/README.md` |
| Allowed hook `run` values (Make targets) | `internal/kit/kit.go` (`MakeCommands`), enforced in `internal/kit/validate.go` |
| `agentsync.yaml` schema and validation rules | `schemas/README.md` (§ "agentsync.yaml"), enforced in `internal/kit/validate.go` (`validateAgentSync`, `validateTargets`) |
| `roles/<name>.md` schema and validation rules | `schemas/README.md` (§ "roles/\<name\>.md"), enforced in `internal/kit/validate.go` (`validateRole`) |
| `skills/<name>/SKILL.md` schema and validation rules | `schemas/README.md` (§ "skills/\<name\>/SKILL.md"), enforced in `internal/kit/validate.go` (`validateSkill`) |
| `hooks.yaml` schema and validation rules | `schemas/README.md` (§ "hooks.yaml"), enforced in `internal/kit/validate.go` (`validateHooks`) |
| Path traversal guard behavior | `internal/kit/kit.go` (`safeJoin`) |
| CLI commands and exit codes | `cmd/agentsync/main.go` |
| What is and is not implemented in the current phase | `docs/contributing.md` (implementation status and architecture — documentation, subordinate to the code it describes) |
| OKF v0.2 structural rules this bundle itself follows | the [OKF SPEC.md](https://github.com/GoogleCloudPlatform/open-knowledge-format/blob/main/SPEC.md) |

## Why this matters for a bundle that documents a moving target

agent-kit's Phase 1 schema and validator are implemented and can change
independently of this documentation bundle's publication. Rather than
re-deriving every rule from first principles in each design note, the
other documents in this bundle cite the specific file and, where useful,
the specific function that enforces a rule, so a reader can check current
behavior directly against `internal/kit` rather than trusting a paraphrase
that might have drifted. This document exists to make that citation
discipline explicit and collect it in one place, rather than leaving a
reader to infer which file is authoritative from scattered references.

## Scope limit

This table lists files that define current, implemented behavior. It does
not list a source of truth for proposed, unimplemented material — a
tool-adapter interface, a Phase 2 generator, or a monorepo overlay
mechanism — because no such authoritative file exists yet. Those remain
proposals tracked in [Decisions](decisions.md) until they are built,
at which point this table should gain new rows pointing at whatever code
or configuration becomes authoritative for them.
