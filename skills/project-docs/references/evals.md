# Type: Playbook (evals)

## Location
`/docs/design/evals.md`. Listed in `/docs/index.md`.

This document teaches agents **how to write evals**. Its examples are the canonical patterns every agent copies, and its coverage matrix is the single list of everything that must be proven.

## Frontmatter
Common fields only. Set `resource` to the evals folder (e.g. `/evals`).

## Template

````markdown
# Fitness checks (architecture)
Automated checks that the code obeys the structural rules (`ARCH-`, `DI-` and other convention rules).

- Location: `/evals/arch/`
- Run: `go test ./evals/arch/...`
- Canonical example:
```go
// One complete fitness check, e.g. ARCH-001: load packages with
// golang.org/x/tools/go/packages and fail on forbidden imports.
```

# Behavior evals
Scenarios the project must pass, written in the ubiquitous language. They prove `DATA-` invariants and spec `REQ-` acceptance criteria.

- Location: next to the code (`*_test.go`) or `/evals/behavior/`
- Run: `go test ./...`
- Scenario format: table-driven, one row per scenario, scenario names use glossary terms.
- Canonical example:
```go
// One complete table-driven behavior eval
```

# Coverage matrix
| ID | Defined in | Eval | Status |
|---|---|---|---|
| ARCH-001 | [Architecture](/docs/design/architecture.md) | [layers_test.go](/evals/arch/layers_test.go) | automated |
| DI-002 | [Dependency Injection](/docs/design/dependency-injection.md) | review checklist | manual |
| REQ-001 | [webhook-retries/001](/docs/specs/webhook-retries/001-backoff.md) | — | missing |

# Changelog
| Date | ADR or spec | Change |
|---|---|---|
````

## Adapting to the stack
Use the repo's language and tools for the canonical examples. Useful starting points:
- Go: https://pkg.go.dev/golang.org/x/tools/go/packages, https://go.dev/wiki/TableDrivenTests
- Python: https://import-linter.readthedocs.io/

## Rules
- Status is exactly one of `automated`, `manual`, `missing`.
- Every ID defined anywhere in the bundle has exactly one row. Rows are added in the same change that defines the ID.
- Each eval kind has one complete, runnable canonical example.

## Checklist
- [ ] Every ID in architecture, data model, conventions and specs has a row.
- [ ] Canonical examples run as written.
- [ ] Run commands are correct for the repo.
