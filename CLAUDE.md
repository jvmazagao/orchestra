# CLAUDE.md

Project-scoped instructions for Claude Code sessions in the `agent-kit`
repository. This file stays lean on purpose: it points at documents
instead of copying them, and every reference below is plain text —
no at-sign file imports — read just-in-time, only when the task
touches what the document describes.

## Operator boundary (hard rule)

The user runs all validation — Bazel, Gazelle, Make, formatting, lint,
tests. Agents make code changes only, then hand off and stop.

- Never run `bazel` in any form (build, test, run, query, gazelle,
  format, lint) and never any wrapper, script, or subagent that
  invokes it.
- Never run this repo's Make targets (`make fmt`, `make lint`,
  `make test`, `make changed`) or any formatter, linter, or test
  directly.
- This supersedes `AGENTS.base.md`'s "Verification" section for this
  project: the kit template tells agents to run the Make targets
  themselves — here, only the user does.
- Instead, suggest the exact commands for the user to run — e.g.
  `make changed` (fmt-check + vet + test) or
  `go run ./cmd/agentsync validate` — and never execute them or
  claim verification you did not run.
- The one user-approved exception to the rules above: GitHub
  Actions CI — and only the pull-request workflow
  `.github/workflows/pr-checker.yml` — may run exactly
  `make changed` and `go run ./cmd/agentsync validate`, on pull
  requests only. That is a machine executor, not an agent
  permission: agents in this session and every future one still
  never run validation, and never run the workflow, a Make target,
  or any script as a proxy for the validation they must not run
  themselves.

## Just-in-time references

- `README.md` — what is implemented today, the `orchestra` CLI, exact
  validation semantics, and the Limits and Roadmap sections. Read
  before changing code, scripts, or workflow files.
- `docs/design/index.md` — map of the design-notes bundle: concepts,
  rationale, and proposed-versus-built. Documentation only — nothing
  in it is auto-loaded, and it is never an authority over code.
- `docs/design/source-of-truth.md` — when a doc and the code seem to
  disagree, this maps each fact to the file that is actually
  authoritative (`internal/kit/kit.go`, `schemas/README.md`,
  `cmd/agentsync/main.go`). That file wins.
- `docs/opencode-global-install.md` — only when touching the OpenCode
  installer (`internal/opencodeinstall`) or its CLI surface.
- `docs/claude-code-global-install.md` — only when touching the Claude
  Code installer (`internal/claudeinstall`) or its CLI surface.
- `docs/design/coding-policy-reconciliation.md` — only for
  coding-policy questions about how kit guidance relates to a repo's
  own `AGENTS.md`/`CLAUDE.md`; proposed, not implemented — a draft,
  never a rule.

## Not claimed here

- No auto-loading: nothing here assumes any tool automatically reads
  the referenced docs.
- No packaging: nothing here asserts that an installer or harness
  ships, reads, or bundles this file.
