# CLAUDE.md

Project instructions for the orchestra repository: a shared agent
kit for OpenCode V2 and Claude Code, with authored roles, starter
skills, schema validation, and opt-in installers. The kit defines
behavioral workflows; it is not a runtime scheduler.

## Instruction scope

Follow the applicable instruction hierarchy and the environment's
effective permissions. This file does not grant tool permissions or
override higher-priority instructions.

If instructions conflict, identify the conflict and report it before
the affected action. Never use a subagent, script, or workflow to
bypass a restriction.

These instructions are local to this repository. A harness may load
them according to its own rules; the repository's installers do not
package or synchronize this file.

## Sources of truth

Use current source to establish implemented behavior:

- `cmd/agentsync/main.go` — CLI commands, arguments, and exit codes.
- `internal/kit/kit.go` and `schemas/README.md` — kit validation,
  schemas, and supported enumerations.
- `Makefile`, scripts, and workflow definitions — declared checks
  and automation.

`docs/design/source-of-truth.md` maps additional facts to their
authoritative sources. Documentation describes implementation;
design proposals do not establish implemented behavior.

If source and documentation disagree, report the discrepancy.
Do not silently expand the task to resolve unrelated differences.

## Read just in time

Read relevant references before editing; do not load the entire
documentation tree for every task.

- Overview and usage: `README.md`.
- Development, checks, packaging, and releases:
  `docs/contributing.md`.
- CLI contracts: `docs/cli/features/`.
- Kit content and role guidance: `schemas/README.md`,
  `AGENTS.base.md`, and the relevant files under `roles/` or `skills/`.
- OpenCode installer: `docs/opencode-global-install.md`.
- Claude Code installer: `docs/claude-code-global-install.md`.
- Bootstrap and release installation: `docs/install.md`.
- Architecture rationale and proposal status: `docs/design/index.md`.

`docs/design/coding-policy-reconciliation.md` is a proposal, not an
effective coding policy. References here are plain paths, not imports
or guarantees of automatic loading.

## Editing discipline

- Read before editing and prefer the smallest complete change.
- Preserve existing work from other tasks and sessions.
- Keep edits within the agreed scope. Ask before broadening it.
- Reuse established patterns and dependencies where appropriate.
- Update affected tests and user-facing contracts when behavior changes.
- Avoid unrelated cleanup, reformatting, and dependency changes.
- Do not read or modify secrets, `.env`, or credential files without
  explicit approval. `.env.example` is safe to read.
- Do not commit, push, tag, publish, release, install, update, or
  uninstall software without an explicit request covering the action.

## Validation

Validation is not implicitly authorized by an implementation request.

In the composed role workflow, only the validator executes checks.
Maestro coordinates and reviews; implementation roles do not run
checks or use scripts as a proxy for validation.

After implementation and integration review, the validator:

1. Discovers the repository's declared checks relevant to the task.
2. Presents one exact list of commands, their coverage, and relevant
   side effects.
3. Obtains the user's approval before execution.
4. Runs only approved checks that effective instructions and runtime
   permissions allow.
5. Reports each result with command, exit status, and evidence.

Approval of the list does not bypass permission prompts or stricter
per-call approval requirements.

If execution is reserved to the user, provide the exact commands and
mark them not-checked until user-provided results are available.

Distinguish checks from changes: formatter writes and other mutations
require explicit approval. Network access, real installation, and
changes outside the checkout require separate scope and consent.

Use `docs/contributing.md` and the actual check definitions to choose
commands. Do not assume `make changed` covers standalone Python or
shell suites under `scripts/`.

CI configuration describes machine execution, not agent permission.
Do not trigger a workflow as a substitute for an unapproved check.

## Reporting

Keep progress updates and final reports concise.

State:
- What changed.
- What was checked by execution and by whom.
- What failed or remains not-checked.
- Relevant risks, blockers, and manual verification still needed.

Separate textual review from executed validation. Never claim that
reading code proves compilation, test success, runtime behavior, or
an unchanged diff.