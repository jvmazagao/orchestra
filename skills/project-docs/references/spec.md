# Type: Spec (feature specification)

## Location
`/docs/specs/<feature>/NNN-<slug>.md`

- A **feature** is a user-visible capability in kebab-case: `webhook-retries`, `delivery-dashboard`.
- Specs are numbered with three digits **within their feature**, starting at `001`. A later spec in the same feature extends or replaces an earlier one.
- Refer to a spec as `<feature>/<NNN>`, e.g. `webhook-retries/001`.

```text
docs/specs/
  index.md
  webhook-retries/
    index.md
    001-backoff.md
    002-manual-redelivery.md
```

## Frontmatter
Common fields, plus:

```yaml
x-designdoc-spec-state: proposed   # proposed | approved | in-progress | shipped | dropped
x-designdoc-feature: webhook-retries
x-designdoc-ticket: <ticket id or URL, if any>
x-designdoc-adrs: [/docs/adr/consumer-usage/002-sqs-sns-consumers.md]   # ADRs this spec opened or depends on
x-designdoc-supersedes: /docs/specs/webhook-retries/001-backoff.md     # when replacing a spec
```

Lifecycle mapping to OKF `status`: proposed → `draft`; approved, in-progress, shipped → `stable`; dropped or replaced → `deprecated` (+ `superseded_by` when replaced).

## Template

````markdown
---
type: Spec
title: "webhook-retries/001. Exponential backoff"
description: Failed deliveries are retried with exponential backoff for up to 24 hours.
tags: [spec, webhook-retries]
status: draft
x-designdoc-spec-state: proposed
x-designdoc-feature: webhook-retries
x-designdoc-ticket: <id>
generated: { by: <agent>/<version>, at: <RFC 3339> }
sources: [...]
---

# Problem
Who has the problem, what happens today, why it matters now. Evidence if any.

# Users and use cases
Short scenarios written with glossary terms.

# Requirements
| ID | Requirement | Priority |
|---|---|---|
| REQ-001 | A failed Delivery is retried with exponential backoff, starting at 1 minute | must |
| REQ-002 | Retries stop after 24 hours and the Delivery is marked failed | must |

# Out of scope

# Design impact
How the feature fits the current premise, linking the design documents it relies on.
If it needs to change the premise (new component, table, consumer or convention), list the ADRs it opens.
No premise change is made here.

# Contracts
APIs, events and payloads added or changed, with examples.

# Acceptance criteria
Given/when/then per requirement. Each one becomes a behavior eval.

| REQ | Criterion | Eval |
|---|---|---|
| REQ-001 | Given a failed Delivery, when the retry runs, then the next attempt is scheduled at 1, 2, 4… minutes | missing |

# Rollout
Feature flag, migration, monitoring, how to turn it off.

# Open questions
````

## Indexes

`/docs/specs/index.md`, one bullet per feature with its state:
```markdown
# Features
* [Webhook retries](/docs/specs/webhook-retries/index.md) - Automatic and manual redelivery of failed webhooks. State: in-progress.
```

`/docs/specs/<feature>/index.md`, specs oldest first:
```markdown
# Specs
* [001. Exponential backoff](/docs/specs/webhook-retries/001-backoff.md) - Shipped.
* [002. Manual redelivery](/docs/specs/webhook-retries/002-manual-redelivery.md) - Proposed.
```

## Rules
- A spec never changes the design premise. If the feature needs a premise change, open an ADR in the right topic and list it in `x-designdoc-adrs`; implementation waits until the ADR is accepted.
- Use only glossary terms. A new term is added to the glossary in the same change, with the spec in its changelog row.
- Every `REQ-` has an acceptance criterion and a row in the coverage matrix of `/docs/design/evals.md`.
- Update `x-designdoc-spec-state` as the feature moves; each move to `shipped` or `dropped` gets a log entry.

## On approval
1. Set `status: stable`, `x-designdoc-spec-state: approved`, add the `human:` verification.
2. Add `REQ-` rows to the coverage matrix.
3. If it supersedes a spec, deprecate that spec with `superseded_by`.
4. Update the feature index and `/docs/specs/index.md`.
5. Log entry: **Spec**. Later: **Shipped** when acceptance evals pass in production code, **Dropped** if abandoned.

## Checklist
- [ ] Every requirement has an ID, a priority, an acceptance criterion and an eval row.
- [ ] Design impact lists every ADR needed; none of the premise is changed here.
- [ ] Only glossary terms are used.
- [ ] Feature index and specs index are updated.
