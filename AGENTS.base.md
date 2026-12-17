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

- Run the checks named for the task — for this kit, the Makefile targets
  (`make fmt`, `make lint`, `make test`, or `make changed`) — and report their
  actual outcome.
- Never claim verification you did not run.

## Reporting

- State what changed, what was verified, and anything skipped or uncertain.
