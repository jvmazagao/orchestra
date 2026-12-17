# Type: Project (README)

## Location
`/README.md`, at the repository root. One per repo.

## Frontmatter
Common fields, plus:

```yaml
x-designdoc-kind: service     # service | library | cli | worker | docs | monorepo | other
```

## Template

```markdown
---
type: Project
x-designdoc-kind: <kind>
title: <Project name>
description: <One sentence: what this project is.>
tags: [<domain>]
generated: { by: <agent>/<version>, at: <RFC 3339> }
---

# <Project name>

<2–4 sentences: what it is, for whom, and what it is not.>

## Responsibilities
- ...

## How to run / use
<commands, install instructions or an import example — whatever fits the kind>

## Documentation
- Design premise: [docs/index.md](/docs/index.md)
- Feature specs: [docs/specs/index.md](/docs/specs/index.md)
- Decision log: [docs/log.md](/docs/log.md)
```

## Rules
- Keep it short. No design detail: link to the design documents instead.
- "How to run / use" fits the kind: run commands for a service or worker, install and import for a library, usage for a CLI, reading order for a docs project.
- GitHub renders the frontmatter as a small table at the top; keep it to the fields above.

## Checklist
- [ ] `x-designdoc-kind` is set.
- [ ] Under ~300 words, no design detail.
- [ ] Links to the design index, specs index and log.
