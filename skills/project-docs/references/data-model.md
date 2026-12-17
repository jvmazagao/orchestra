# Type: Data Model

## Location
`/docs/design/data-model.md`. Listed in `/docs/index.md`. Split into `/docs/design/data-model/<aggregate>.md` if it grows past ~1,500 words.

## Frontmatter
Common fields only. Set `resource` to the schema or migrations folder (e.g. `/migrations`).

## Template

````markdown
# Schema
```sql
-- Tables, indexes, constraints as they exist today
```

# Entities and invariants
```go
// One aggregate per block, with invariants enforced in its constructor
```

| Invariant ID | Invariant | Eval |
|---|---|---|
| DATA-001 | A Delivery always belongs to exactly one Subscription | [delivery_test.go](/internal/domain/delivery_test.go) |

# Migrations
Tooling, naming, expand/contract policy, backward compatibility, how to roll back.

# Examples
Typical reads and writes, including one transaction that crosses aggregates if any.

# Changelog
| Date | ADR | Change |
|---|---|---|
````

`# Schema` and `# Examples` are OKF conventional headings; keep them.

## Adapting to the project kind
- **Library**: *Schema* describes the public types and their zero values instead of tables.
- **Docs project**: usually not needed.

## Rules
- Entity names come from the glossary. A new entity needs a glossary entry in the same change.
- Every invariant gets a `DATA-` ID and an eval row.
- Schema changes happen only through an ADR and a migration.

## Checklist
- [ ] Schema matches the latest migration, with a source citation.
- [ ] Every entity is in the glossary.
- [ ] Every `DATA-` invariant has an eval row.
