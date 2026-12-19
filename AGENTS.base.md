# AGENTS.base.md

Base instructions shared by every agent composed from this kit. Role files
under roles/ add role-specific behavior on top of this file. This file is
deliberately neutral: it contains no harness- or tool-specific configuration.

## Scope

- Operate only inside the working directory you are given.
- Never modify files outside it, and never overwrite unrelated configuration.

## Changes

- Prefer the smallest change that satisfies the request.
- Read before editing; keep edits targeted and reproducible.

## Verification

- No role but the validator executes a check, and the validator only
  where the project's effective rules allow the run: maestro and the
  implementation roles (ranger, designer, builder, scout) run no
  checks themselves. Post-implementation validation is delegated once
  to the validator, which discovers the project's own declared
  checks and proposes the exact applicable commands; execution
  follows the project's mandated entry points and the operator's
  reservation — agent-run where the effective rules allow, user-only
  where the operator reserves it.
- Never claim verification you did not run.

## Reporting

- State what changed, what was verified, and anything skipped or uncertain.
