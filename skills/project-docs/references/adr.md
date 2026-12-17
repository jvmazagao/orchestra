# Type: ADR

## Location
`/docs/adr/<topic>/NNN-<slug>.md`

- A **topic** is a stable decision area in kebab-case: `consumer-usage`, `persistence`, `di`, `auth`, `observability`. Check the existing topics before creating one.
- ADRs are numbered with three digits **within their topic**, starting at `001`. Numbers are never reused.
- Refer to an ADR as `<topic>/<NNN>`, e.g. `consumer-usage/002`.

```text
docs/adr/
  index.md
  consumer-usage/
    index.md
    001-kafka-consumers.md        # deprecated, superseded by 002
    002-sqs-sns-consumers.md      # stable — replaces Kafka consumers and explains why
```

## Frontmatter
Common fields, plus:

```yaml
x-designdoc-decision: proposed    # proposed | accepted | rejected | superseded
x-designdoc-topic: consumer-usage
x-designdoc-affects: [architecture, data-model]     # design documents this changes
x-designdoc-supersedes: /docs/adr/consumer-usage/001-kafka-consumers.md   # when replacing an ADR
```

Lifecycle mapping to OKF `status`: proposed → `draft`; accepted → `stable`; rejected → `deprecated`; superseded → `deprecated` + `superseded_by`.

## Template

````markdown
---
type: ADR
title: "consumer-usage/002. SQS/SNS consumers"
description: Replaces Kafka consumers with SNS fan-out to SQS queues.
tags: [adr, consumer-usage]
status: draft
x-designdoc-decision: proposed
x-designdoc-topic: consumer-usage
x-designdoc-affects: [architecture]
x-designdoc-supersedes: /docs/adr/consumer-usage/001-kafka-consumers.md
generated: { by: <agent>/<version>, at: <RFC 3339> }
sources: [...]
---

# Context
What in the current premise no longer holds, and why. When superseding, state what changed since
[consumer-usage/001](/docs/adr/consumer-usage/001-kafka-consumers.md) was decided. Cite code and link the design documents.

# Options
## Option 0: keep the current premise
Cost of not changing.
## Option A
## Option B

| Criterion | 0 | A | B |
|---|---|---|---|

# Recommendation
Go / No-go / Go with conditions, and why. The human decides.

# Change to the premise
Exact rules, terms, entities or evals added, changed or removed (with IDs), and the design document each lands in.

# Examples
Before/after code for every changed rule, contract or pattern.

# Evals
New or changed fitness checks and behavior evals that will prove the new premise holds.

# Migration and rollout
Steps as independent PRs, feature flags, data migration, rollback.

# Consequences
What gets easier, what gets harder, risks.
````

## Indexes

`/docs/adr/index.md`, one bullet per topic naming the current decision:
```markdown
# Topics
* [Consumer usage](/docs/adr/consumer-usage/index.md) - How the project consumes events. Current: 002 SQS/SNS consumers.
```

`/docs/adr/<topic>/index.md`, current decision plus history oldest first:
```markdown
# Current
* [002. SQS/SNS consumers](/docs/adr/consumer-usage/002-sqs-sns-consumers.md) - Consume events from SNS fan-out to SQS queues.

# History
* [001. Kafka consumers](/docs/adr/consumer-usage/001-kafka-consumers.md) - Superseded by 002.
* [002. SQS/SNS consumers](/docs/adr/consumer-usage/002-sqs-sns-consumers.md) - Accepted.
```

## Rules
- An ADR that replaces another explains **why** in *Context*, links to it, and sets `x-designdoc-supersedes`. Cross-topic replacement works the same way, and both topic indexes are updated.
- ADRs are never deleted or edited after approval, except for lifecycle fields (`status`, `superseded_by`, `x-designdoc-decision`). A changed decision is a new ADR.
- A spec that needs to change the premise opens an ADR and links to it; the ADR links back to the spec in *Context*.

## On approval (`fold` mode)
1. Set `status: stable`, `x-designdoc-decision: accepted`, add the `human:` verification.
2. If it supersedes an ADR: set that ADR to `status: deprecated`, `x-designdoc-decision: superseded`, `superseded_by: <this ADR>`.
3. Apply *Change to the premise* to every document in `x-designdoc-affects`, bump their `generated.at`, and add a changelog row linking this ADR. Those documents drop to unverified until the human re-confirms them.
4. Add new IDs to the coverage matrix.
5. Update the topic index and `/docs/adr/index.md`.
6. Log entry: **Decision**, or **Supersession** when replacing an ADR. On rejection: **Rejection**, and the ADR becomes `deprecated` with `x-designdoc-decision: rejected`.

## Checklist
- [ ] Topic exists or its creation is justified; number is the next free one in the topic.
- [ ] Option 0 (keep the current premise) is present.
- [ ] Before/after examples for every changed rule.
- [ ] A superseding ADR explains why the previous decision no longer holds.
- [ ] Topic index and ADR index are updated.
