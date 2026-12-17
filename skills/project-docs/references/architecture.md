# Type: Architecture

## Location
`/docs/design/architecture.md`. Listed in `/docs/index.md`.

## Frontmatter
Common fields only. Set `resource` to the main source folder (e.g. `/internal`).

## Template

````markdown
# Context
```mermaid
flowchart LR
  Producer --> Project --> Store[(DB)]
```

# Layers and dependency rules
```text
cmd/             -> composition root only
internal/api/    -> may import: app
internal/app/    -> may import: domain, ports
internal/domain/ -> imports nothing internal
internal/infra/  -> implements ports; may import: domain, ports
```

| Rule ID | Rule | Eval |
|---|---|---|
| ARCH-001 | `domain` imports no other internal package | [layers_test.go](/evals/arch/layers_test.go) |

# Key flows
One sequence diagram per important flow.

# Open questions

# Changelog
| Date | ADR | Change |
|---|---|---|
````

## Adapting to the project kind
- **Library**: replace *Context* with the public API surface and its stability guarantees (what is public, what is internal, versioning policy).
- **CLI**: commands, inputs and outputs, exit codes.
- **Docs project**: the document structure and who maintains each part.

## Rules
- Every structural rule gets an `ARCH-` ID and a row in the coverage matrix of `/docs/design/evals.md`.
- Every component in a diagram maps to a real path, cited in `sources`.
- Changes after the first approval happen only through an ADR (`fold` mode). The changelog row links the ADR.

## Checklist
- [ ] Context diagram and dependency rules reflect the code as it is, with sources.
- [ ] Every `ARCH-` rule has an eval row (even if `missing`).
- [ ] Mermaid syntax is valid.
