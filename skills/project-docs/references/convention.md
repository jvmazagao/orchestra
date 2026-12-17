# Type: Convention

## Location
`/docs/design/<name>.md`, one file per convention: `dependency-injection.md`, `error-handling.md`, `logging.md`, `testing.md`. Listed in `/docs/index.md`.

## Frontmatter
Common fields, plus:

```yaml
x-designdoc-rule-prefix: DI     # ID prefix of the rules in this convention
```

## Template (dependency injection shown)

````markdown
# Scope
What this convention governs and what it does not.

# Rules
| Rule ID | Rule | Eval |
|---|---|---|
| DI-001 | Dependencies are passed through constructors; no package-level globals | [di_test.go](/evals/arch/di_test.go) |
| DI-002 | Interfaces are declared by the consumer package, not the implementer | manual |
| DI-003 | All wiring happens in the composition root (`/cmd/<app>/main.go`) | [di_test.go](/evals/arch/di_test.go) |
| DI-004 | No `init()` with side effects; no service locator | [di_test.go](/evals/arch/di_test.go) |

# Composition root
Where wiring lives, lifetimes (singleton per process, per request), shutdown order.

# Examples
```go
// Canonical constructor receiving interfaces
```
```go
// Its wiring in the composition root
```

# Anti-examples
```go
// What a violation looks like, and which rule it breaks
```

# Changelog
| Date | ADR | Change |
|---|---|---|
````

## Rules
- One convention per file; each has its own ID prefix.
- Every rule has an example or an anti-example, and an eval row.
- Changes after the first approval happen only through an ADR.

## Checklist
- [ ] ID prefix is unique across conventions.
- [ ] Every rule has an eval row and an example or anti-example.
- [ ] Examples compile in the repo's style.
