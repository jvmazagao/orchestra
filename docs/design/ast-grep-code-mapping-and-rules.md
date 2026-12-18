---
type: Architecture Note
title: ast-grep code mapping and rules (draft; comment policy migrated to Go)
description: >-
  A proposed boundary and evidence lifecycle for using ast-grep to produce
  non-authoritative AST evidence about agent-kit's own repository, and to
  propose — never auto-enforce — human-reviewable guidance and a
  separate, human-approved, opt-in executable rule set, scoped to a
  dedicated Make target excluded from `make changed` unless separately
  approved. The first rule began as an opt-in ast-grep pilot and, through
  further separate user approvals, its policy moved into a parser-based Go
  checker that no longer uses ast-grep; the ast-grep lane stays dormant for
  future YAML rules. The broader design is draft.
tags: [agent-kit, ast-grep, code-mapping, rules, evidence, proposed]
status: draft
---

# ast-grep code mapping and rules (draft; comment policy migrated to Go)

## What this proposes, and what it does not

This document remains a draft design, not approval of every proposal
below. The user's approval of the one pilot rule (`no-go-comments`) is
not wholesale approval of this document: everything else here stays
proposed context unless separately approved. This document is reviewed
on its own; it does not commit a later document's scope. **First pilot
scope: agent-kit's own repository only** — see "Bounded scope."

The separately approved first pilot is implemented, not just
proposed — and after its final approved step it no longer runs on
ast-grep at all. What exists in the repository now: the
parser-based policy and checker (`internal/commentpolicy`,
`cmd/commentcheck`), the Go fixture tests in both packages, the
runner `scripts/ast_check_summary.py` with its own unit suite, and
the opt-in `make ast-check` target. Root `sgconfig.yml` and the
pinned local ast-grep dev dependency (`@ast-grep/cli` 0.51.3,
installed by the human with `npm ci`, never automatically; no
package was removed) are kept for the dormant generic YAML-rule
lane only.

The pilot reached that state through four separate user approvals,
in order — no dates or identifiers are claimed beyond the approvals
themselves. First, the blanket pilot: "reject all Go comments",
Go-only scope, implemented as the ast-grep rule
`rules/no-go-comments.yml` with its fixture pair under
`rule-tests/` and its approval provenance recorded as readable
text in the rule note. Second, the exception revision: a comment
whose own text starts with the literal immediate `//go:` prefix is
exempt — prefix shape only, not a check of which directive names
the Go toolchain actually recognizes, so anything may follow the
prefix — a known directive with space- or tab-separated arguments,
an argumentless form, an unknown or malformed name such as `//go:
nonsense`, or the bare `//go:` itself — while near misses are not
exempt: `// go:build` (space after the slashes), `//go` without
the colon, block-comment imitations such as `/* //go:build linux
*/`, and legacy forms such as `// +build`, `//line`, and
`//export`, deliberately not added to the exemption. Third, the
doc-group revision: the file's package doc comment group is exempt
when the whole group is line comments and its first line's
normalized text begins with `Package` (any package) or `Command`
(package main only), followed by a space and a non-empty remainder.
Fourth, the parser migration: the policy was re-implemented on
Go's own parser and the YAML rule and its fixture pair were
deleted by user-approved removal — nothing of the pilot runs on
ast-grep anymore.

The current policy, as implemented (the code, not this document,
is authoritative for it): `parser.ParseComments` supplies every
comment, each judged on its own text, and the file's `Doc` group
is the only group eligible for the doc exemption. Within a
qualifying doc group, continuation lines and bare `//` separator
lines are allowed, and a `//go:` line inside the group is simply
an exempt line; an actual blank line splits comment groups, so a
qualifying header separated from the package clause by a blank
line is an ordinary group and is rejected. Block `/* */` doc
comments, groups elsewhere in the file, and every comment after
the package clause — function, type, var, const, trailing, and
body comments — are findings, one per comment, reported under the
rule id `no-go-comments`. Scanning fails closed: read, parse, and
path failures are scan errors (an unparseable file yields errors,
never findings), generated files are scanned like any other — no
"Code generated" exemption — and the default scope is
`cmd,internal`, every `.go` file including tests, with roots
confined to the working directory: a root or path component
reached through a symlink is rejected as an error, while
symlinked entries inside a scanned directory are skipped, never
followed. The Go fixture tests record that intended behavior;
this document claims no executed check of them. Cleanup of the
existing ordinary comments remains a separate task; no hook or
`make changed` integration was added.

Two facts, kept separate:

- **Scan observation, as run.** Under `make ast-check` — the underlying
  `./node_modules/.bin/ast-grep test --skip-snapshot-tests` then
  `./node_modules/.bin/ast-grep scan cmd internal`, ast-grep 0.51.3 —
  the fixture test passes (1 passed, 0 failed) and the scan exits
  nonzero with 113 error-level findings on existing Go comments;
  sample: `cmd/agentsync/main.go:1:1` — `// Command agentsync validates
  agent kits.` Repo state for that observation: commit `28c2b0d` plus
  uncommitted changes, so the checkout is **not** clean and the finding
  count reflects that working state, not the commit alone. That
  observation predates the three later approved steps — the `//go:`
  exception revision, the Package/Command doc-group revision, and
  the parser migration that deleted the YAML rule and its fixtures:
  it was run under the rule as it then stood, matching every
  comment node. It is recorded history of the retired ast-grep
  pilot, not a description of the parser-based checker, and no new
  scan or baseline count is claimed here since — a post-migration
  count would be a fresh user-run observation carrying its own
  recorded provenance, never a baseline claimed by this document.
- **Not generated by a scan.** This document itself was not produced by
  any scan run; the observation above is a manual check of the
  implemented pilot, recorded here with its command, CLI version,
  sample, and repo state.

## Problem framing

[Context assembly and tool
selection](context-assembly-and-tool-selection.md) proposes a
**code/docs map** in a context packet, recording "which paths were
actually consulted and by which tool," and states a packet entry is
"information an agent reasons from, never authority... merely because
it is in the packet" — the same restraint [Coding-policy
reconciliation](coding-policy-reconciliation.md) states for agent-kit's
own guidance. An ast-grep-produced structural map is a candidate
*source* for that code/docs map evidence — a syntactic index of what a
pattern matches, where, and in what repo state, not a new kind of
authority. This document proposes how such a map, and any rule derived
from it, stays evidence and proposed guidance, never an instruction,
permission grant, or auto-enforced gate, per [Boundaries and
trust](boundaries-and-trust.md)'s validate-only boundary and [Tools as
code](tools-as-code.md)'s code-outside-this-bundle boundary.

## Bounded scope

**In scope for a pilot:** agent-kit's own tracked source — `cmd/`,
`internal/`, `roles/`, `skills/`, `schemas/`, `docs/design/`,
`AGENTS.base.md`, `agentsync.yaml`, `hooks.yaml`, `Makefile`, `go.mod`,
`go.sum`, `README.md`.

**Out of scope, this pilot:** `examples/` (illustrative,
harness-specific demo content)
and any path outside this repository's root. Per root `README.md`
Limits and [Decisions](decisions.md), agent-kit "must not be pointed
at, or synced onto, other projects' configuration." **This proposal does not
ingest any repository other than this one**,
absent a separate, explicitly approved design authorizing a distinct
scope. **Secrets exclusion is explicit**: no `.env`, credential file,
key material, or secret-bearing path is ever a scan target, evidence
source, or test fixture; this is a hard boundary for any future scope change.

**Language support is bounded by the pinned ast-grep version's own
supported-language list.** Tracked source is predominantly Go
(`cmd/agentsync`, `internal/kit`) plus YAML (`agentsync.yaml`,
`hooks.yaml`) and Markdown (roles, skills, docs). The pinned 0.51.3 CLI
was tested against Go `comment` nodes; Go and YAML are documented as
supported, but YAML has not been tested for this pilot. Markdown is not
assumed supported. The first rule pilot is Go-only; YAML and Markdown
remain explicit uncovered areas.
Anything else not named above is out of scope by omission — a
concrete `ignores` list is unresolved (see "Open questions").

## Evidence, not authority

Any AST observation this mechanism produces — rule id, matched
pattern, repo-relative path, matched line/span, surrounding snippet —
is captured only alongside **repo identity and version** (commit or
content-snapshot id where determinable; "version unknown" recorded
explicitly otherwise, the provenance discipline [Coding-policy
reconciliation](coding-policy-reconciliation.md) and [Context assembly
and tool selection](context-assembly-and-tool-selection.md) already
require) and **the ast-grep CLI/rule-schema version it was produced
under**, since rule semantics are version-specific ([Rule
config](https://ast-grep.github.io/guide/rule-config.html),
[sgconfig](https://ast-grep.github.io/reference/sgconfig.html)).

An observation is **non-authoritative evidence** — the same
information-not-authority framing cited above. A match is not itself a
defect, policy, or permission; it is a structural fact about one
pattern against one snapshot, and frequency alone grants no standing
(see below). A **generated code/docs map**, and any rule-candidate
list derived from it, is likewise evidence only — read and cited,
never instructions and never configuration: not loaded by
`agentsync`, not referenced from `agentsync.yaml`, a role's or
skill's frontmatter, or `hooks.yaml`. A future agent may consult the
map as cited, untrusted evidence in its context packet, not as a
permission or instruction. This respects the boundary in [Tools as
code](tools-as-code.md).

## Candidate rule lifecycle

Each stage requires the prior stage's evidence — **frequency never
substitutes for review, and never promotes a rule on its own** (a
pattern matching many files is no closer to approval than one
matching one; a pattern matching zero files today is not rejected on
that basis — it may guard a regression that has not yet occurred):

1. **Draft candidate** — a pattern and rationale; cite at least one real
   match from the bounded scope with full provenance (repo version, path,
   line/span), or explicitly mark a zero-match prevention proposal and
   justify it with a separate fixture.
2. **Counterexamples required** — at least one case expected *not* to
   match, stated alongside the positive match.
3. **False-positive review** — a human checks both against the
   rationale, for over-matching (flags code it should not) and
   under-matching (misses variants it should catch).
4. **Guidance versus machine rule, kept separate** — human-reviewable
   agent guidance (free-form prose, the category [Composition
   model](composition-model.md) describes for role bodies) versus an
   executable ast-grep rule YAML ([Rule
   config](https://ast-grep.github.io/guide/rule-config.html)), never
   merged; a prose change does not imply a machine rule exists, or
   vice versa.
5. **Human approval required to promote** — "approved" only on
   explicit sign-off recorded alongside the rule, never automatically
   and never merely from match count. Mirrors [Coding-policy
   reconciliation](coding-policy-reconciliation.md)'s "the report is
   reviewed by a human, not auto-applied."

## Approved-rule artifacts and invocation

Once (and only once) a rule is human-approved: distinct test fixtures
and rule YAML per rule, exercising both the positive match and
counterexample, for `sg test` ([Test
rule](https://ast-grep.github.io/guide/test-rule.html)); a rule with
no passing fixture is not approved for execution regardless of prose
sign-off; `sg scan` is optional, run only through the dedicated Make
target below, never as a standalone agent-invoked command.

**Make-only invocation, agent-facing.** An agent or hook only ever
invokes a Make target — never `sg` directly — the Make-only contract
`hooks.yaml` states (`AGENTS.base.md`'s verification section now routes
agent-run checks through the validator and the project's mandated
entry points rather than naming targets itself), and the same
agent-invocation/recipe-internal split [Runbook validation
guardrails](runbook-validation-guardrails.md) draws: the recipe may
call the underlying CLIs internally — today it invokes the runner,
which invokes them. **A dedicated, opt-in target, not `make
changed`** — its own, separately named target, never folded into
`make changed`'s default pass absent a later, separate, explicit
approval for that integration. **No hook wiring** — `hooks.yaml`'s
schema accepts only `make fmt` / `make lint` / `make test` / `make
changed`, or an in-kit script path (`internal/kit/kit.go`
`MakeCommands`), unchanged here; no new `run` value is proposed.
**Non-automatic enforcement** — no CI gate, blocking hook, or change
to `make changed`'s default; invoking the target remains an explicit
choice, never triggered merely because a task touched a covered file.

The target's current runner is `scripts/ast_check_summary.py`, and
it runs two lanes. The go-policy lane always runs — the fixture
tests (`go test ./internal/commentpolicy ./cmd/commentcheck`),
then the scan (`go run ./cmd/commentcheck -roots cmd,internal`) —
classified from the scanner's JSONL records, never the exit code
alone: `go run` wraps every nonzero program exit into its own exit
1, so the structured `{"error": ...}` records, not the wrapped
status, decide ERROR, and any non-finding record or unparseable
stream is ERROR whatever the exit code says. The ast-grep lane is
generic and dormant: it runs only when YAML rule files exist under
`rules/` — none do, so the runner prints `sg-skip=` with the
reason and the lane's statuses read SKIP — and it needs the pinned
local CLI (`npm ci`) only then, failing (never falsely passing) if
the CLI is missing while rules exist. The runner's stdout is one
bounded status line (`go-fixture=<STATUS> go-scan=<STATUS>
findings=<N|unknown> sg-fixture=<STATUS> sg-scan=<STATUS>
overall=<PASS|FAIL>`) with bounded excerpts on failure; raw scan
output is never echoed. `make ast-check AST_CHECK_REPORT=<path>`
opts into a full-detail report — schema `ast-check-report/3`, one
section per lane (go-policy and ast-grep), including the complete
streamed scan JSONL — written to a **new** file with mode 0600,
exclusive create, no overwrites, no directory creation, with
`.context/` (git-ignored) the recommended destination; nothing is
written by default. The runner carries its own stub-based unit
suite (`python3 scripts/test_ast_check_summary.py`), operator-run
and unwired from the Make targets.

## What remains explicitly undecided here

Beyond the separately approved `no-go-comments` pilot, candidate rules
and AST patterns follow the lifecycle above — none are proposed here.
The pilot uses `make ast-check` and root `sgconfig.yml`; these choices
do not approve additional rules. No claimed
relationship to agent-kit's Phase 2 generator beyond both being
unimplemented; **this document does not claim Phase 2 is implemented**
(see [Rollout and acceptance
gates](rollout-and-acceptance-gates.md)). No source-of-truth
precedence is inferred: [Source of truth](source-of-truth.md)'s table
remains authoritative; no row is added, no rank claimed for a
generated map — a disagreement is reported, not resolved by this
mechanism. The pilot's own policy no longer runs on ast-grep — it
is enforced by the parser-based Go checker — so the ast-grep lane
is dormant until separately approved YAML rules are added under
`rules/`. The pinned ast-grep local dev dependency is kept for
that dormant lane only; the comment policy itself needs neither
ast-grep nor npm.

## Risks

**No semantics, no cross-file resolution** — a match cannot follow an
import to its definition or resolve a call graph; a rationale must
state the syntactic shape targeted, not an implied semantic guarantee.
**Parser and language coverage vary** — patterns target parsed AST
nodes; the first pilot's Go-comment matching moved to Go's own
parser (`go/ast`), whose comment-group semantics are authoritative
where ast-grep's are not modeled, and the dormant generic lane
retains this risk: other languages and documentation formats are
not assumed covered.
**Generated code**, if a future Phase 2 generator produces any, is not
distinguished from hand-authored source by ast-grep itself; `ignores`
would need updating once it exists. The parser-based checker
likewise scans generated files without distinction — included by
approved design, so the same caution applies to it. **Version
drift** — the same pattern can match differently across CLI
versions; every observation records the pinned version. **Exit-code semantics** — the pilot observes
an error-severity scan returning nonzero on existing violations and
tests passing; other CLI versions or flags need checking against docs
([scan](https://ast-grep.github.io/reference/cli/scan.html), [test
rule](https://ast-grep.github.io/guide/test-rule.html)) before any
Make target treats exit status as a check's source of truth. The
current runner already refuses that trust for the go-policy lane:
it classifies the scan from the scanner's JSONL records because
`go run` wraps every nonzero program exit into exit 1, and it
treats any non-finding record or unparseable stream as ERROR
whatever the exit code says; only the ast-grep lane uses the
CLI's own exit codes, as approved.

## Rollback

The check is not wired into a hook, `make changed`, or `agentsync
validate`, so the ast-check surface is self-contained: no CI gate,
hook, or generator output depends on it. The YAML rule and its
fixture pair are already gone (user-approved deletion). Rollback
today is removing the target together with the runner and its test
suite and the `internal/commentpolicy` / `cmd/commentcheck`
packages and their tests — ordinary module packages whose unit
tests run under `make test`/`make changed` like every other
package, while the scan itself is only ever the opt-in target.
`make fmt`/`lint`/`test`/`changed` and `agentsync validate` keep
their existing contracts; no other target, hook, or workflow
references the surface.

## Acceptance criteria

**This design document** states a bounded pilot scope (agent-kit only)
and explicit uncovered areas, not an unbounded scope; keeps guidance
and rule YAML as two distinct artifacts, never merged; states
human-approval-required promotion with no authority from match
frequency; states Make-only, dedicated-target, opt-in invocation,
excluded from `make changed`, with no hook change proposed;
distinguishes the approved pilot from undecided future rules; makes no
claim Phase 2 is implemented and adds no source-of-truth
precedence claim; and names secrets exclusion and the exclusion of any
other repository explicitly, not by omission.

**Any later rule (not authorized by this document)** would additionally
need, before it is enforceable: a reviewed rule and fixtures; every
approved rule backed by a passing `sg test` fixture pair before `sg scan`
eligibility; a recorded human sign-off per rule, distinct from this
document's review; and confirmation the target is not referenced from
`make changed`, `hooks.yaml`, or any CI config absent a further,
explicit, separate approval.

## Open questions

What further AST patterns, if any, are worth proposing for
agent-kit's Go source, and what counterexamples bound each one;
whether a later
pilot should extend beyond Go to YAML (`agentsync.yaml`/`hooks.yaml`)
after checking the pinned parser, and whether a suitable Markdown
parser is available for role/skill files;
whether a `hooks.yaml` schema change to admit a new Make-target `run`
value would ever be proposed; and where a generated map artifact, if
persisted at all, would be stored and for how long (see
[Decisions](decisions.md) for this repo's own open retention
questions).

## Relationship to the rest of this bundle

Restates, for ast-grep evidence, the information-versus-authority
boundary [Context assembly and tool selection](context-assembly-and-tool-selection.md)
states generally, the human-review-not-auto-applied discipline
[Coding-policy reconciliation](coding-policy-reconciliation.md) states
for its own findings, the validate-only boundary [Boundaries and
trust](boundaries-and-trust.md) and [Tools as code](tools-as-code.md)
establish, and the Make-only, agent-never-invokes-directly convention
[Runbook validation guardrails](runbook-validation-guardrails.md)
draws for a different path. Does not modify [Source of
truth](source-of-truth.md) or [Decisions](decisions.md); any item
above belonging on either page is left for a maintainer to add there.
