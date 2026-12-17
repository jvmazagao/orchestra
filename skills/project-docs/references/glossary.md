# Type: Glossary (ubiquitous language)

## Location
`/docs/design/ubiquitous-language.md`. Listed in `/docs/index.md`.

## Frontmatter
Common fields only.

## Template

````markdown
# Rule
LANG-001: code, docs, specs, tickets and agents use these terms and no synonyms.

# Terms
| Term | Meaning | Code representation | Do not call it |
|---|---|---|---|
| Delivery | One attempt to send a webhook event to a subscriber | `domain.Delivery` | "job", "send" |
| Subscription | A subscriber's registration to receive events of a type | `domain.Subscription` | "hook", "listener" |

# Relationships
```mermaid
erDiagram
  SUBSCRIPTION ||--o{ DELIVERY : receives
```

# Changelog
| Date | ADR or spec | Change |
|---|---|---|
````

## Rules
- Terms are sorted alphabetically.
- "Code representation" points to the real type or package; if the code uses a different name, report it in `check` mode instead of documenting the mismatch as correct.
- New terms can come from a spec or an ADR; the changelog row links it.
- A renamed term keeps a row with the old name in "Do not call it" of the new term.

## Checklist
- [ ] Every term maps to a real type, or is marked `[unverified]`.
- [ ] Every entity in the data model and every term used in specs is listed.
