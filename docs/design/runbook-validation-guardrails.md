---
type: Architecture Note
title: Runbook validation guardrails (proposed, not implemented)
description: >-
  A proposed design for an agent to trigger a Make-target-mediated,
  optional-script validation against a local, uncommitted .env file,
  requiring enforced OS-level isolation and enforced network-egress
  mediation as hard prerequisites rather than optional hardening, after
  council and security review found same-UID execution and unmediated
  egress insufficient. Records the residual risks those reviews raised
  (mutable post-approval inputs, forgeable approval signals, env-key
  execution control, and secret exfiltration by the validated code itself
  through its own permitted channels) and what remains unresolved.
tags: [agent-kit, runbooks, env-validation, secrets, isolation, egress, proposed]
status: draft
---

# Runbook validation guardrails (proposed, not implemented)

## Scope and status

Nothing in agent-kit today reads a Markdown runbook or a `.env` file.
`agentsync validate` checks only `agentsync.yaml`, `AGENTS.base.md`,
`roles/`, `skills/`, and `hooks.yaml` ([Source of
truth](source-of-truth.md)); its hook schema accepts exactly four `run`
values — `make fmt`, `make lint`, `make test`, `make changed`
(`internal/kit/kit.go` `MakeCommands`) — or an in-kit script path, and
checks none of their bodies. **A runbook-triggered validation target
(e.g. `make validate-staging-config`) is not one of those four and is not
validated, authorized, or inspected by anything that exists today.** This
document does not claim otherwise anywhere below.

This is design intent only — no registry, approval mechanism, runner, or
authorization format exists in this repository. It also does not specify
a host-native hook schema or how a runbook run would be triggered (slash
command, IDE action, CI step); that stays out of scope, as in [Tools as
code](tools-as-code.md) and [Rollout and acceptance
gates](rollout-and-acceptance-gates.md).

This revision follows a council and security review of the prior draft.
Three councillors and a paladin reviewer concurred on a specific set of
gaps in that draft; their findings are folded into "Threat model" below
rather than summarized away, and the user resolved two of them into hard
requirements: **enforced OS-level isolation** and **enforced network
egress mediation**, both refuse-if-absent, not best-effort.

## The legitimate use case this protects

A developer validates a change against real, environment-backed
configuration (e.g. a staging endpoint) using a local, uncommitted `.env`
file. **The goal is that the agent is never intentionally shown the
credential values** — not an absolute claim that no value can ever reach
it by any path. The agent should be able to report "validation passed" or
"validation failed" without the design routing values to it
directly. Remaining leakage is possible through channels the run is
otherwise allowed to use — an allowlisted write, an allowlisted network
destination, or the result/status channel itself, if the validated code
embeds a value there — and is not eliminated by this design; see Threat
model #7 and #9.

## Control flow: agent → Make target → optional script

The only execution path this design authorizes is: an agent (or hook)
invokes a Make target; that target's recipe may itself run an
implementation script directly — this is ordinary Make usage, not a
further restriction on the target's own recipe. What the kit's Make-only
convention restricts is the *agent's* (and future hook's) own invocation,
not what a target's recipe is allowed to do internally: **an agent or
runbook hook never invokes a script directly** — it only invokes `make
<target>`. Today's `hooks.yaml` also accepts script paths and does not
inspect their bodies; this proposal does not change that existing schema.
It applies the Make-only convention to future runbook-triggered execution.

A runbook's Markdown body is read by the agent as explanation only — what
is being checked, why, what pass/fail means — the same free-form-prose
category as role bodies ([Composition model](composition-model.md) §1).
It is never parsed as a command list or executed.

## An authorization mapping is required; its format is not decided

Running a runbook-named target at all requires *some* runner-held mapping
from (repo, target, profile) to what is permitted — at minimum the
target's Make closure identity, allowed env profile, and egress/write
policy (see "What an approval must bind" below). **A separate, small,
reviewed structured declaration file is one possible strategy for
expressing that mapping — not a user-confirmed requirement.** Nothing
below depends on that specific shape existing; an implementation could
express the same mapping a different way. What is required is that the
mapping exists, is runner-authorized, and is not agent-writable — not that
it takes any particular file form.

## User-settled requirements

- **Registry**: per-user, central, **runner-owned**, maps repo/profile to
  `.env` **paths only** (never values), and is not committed to any
  repository. **The agent process cannot read the registry** — this is an
  access-boundary property enforced by OS-level isolation (below), not a
  convention the agent is merely asked to respect.
- **Per-run approval, issued through a channel the agent does not
  control.** Registration alone never authorizes a run. The approval
  record itself must originate somewhere the agent cannot write to or
  forge — a boolean field an agent could simply assert (e.g.
  `approved: true`) is explicitly rejected as approval evidence; see
  "Threat model" and "Sample placeholders."
- **Validation is local, read-only, defined as an explicit policy** — see
  "Local read-only as policy" below, not inferred from HTTP verbs or
  command names.
- **Credentials are dedicated and read-only by user attestation**, which
  this design cannot verify against the issuing service's actual
  permission model (unchanged from the prior draft).
- **Only Make targets are invoked by agents or hooks** — reaffirmed, not
  reopened, in this revision (see "Control flow" above for what this does
  and does not restrict).
- **ENFORCED ISOLATION (user-chosen this revision).** The runner that can
  see `.env` content and launch the subprocess must run under a separate
  OS identity (distinct uid/gid, or an equivalent sandbox boundary —
  container, VM, or comparable confinement) that the agent's own process
  does not share. **Refuse to operate at all if the host cannot provide
  this boundary** — there is no degraded or best-effort mode.
- **ENFORCED NETWORK EGRESS (user-chosen this revision).** Direct network
  egress from the validated subprocess must be blocked at the host/network
  layer by default; any permitted request must pass through a mediating
  point that enforces the approval's destination allowlist. **Refuse to
  operate if no such enforcement mechanism exists** on the host — an
  in-process check that merely inspects a URL string before the process
  itself opens the socket does not satisfy this.

## Why same-UID execution does not satisfy "enforced isolation"

All three councillors and the paladin reviewer agreed on this point
without dissent: a runner process sharing the agent's own OS user
identity has no enforced boundary between them regardless of process
separation — either process can read the other's readable files,
inspect `/proc` (or equivalent) for the other's environment and open file
descriptors on many hosts, and nothing stops the agent process from simply
opening the registry or `.env` path itself if it is readable by that
shared identity. "Separate process" is not "separate boundary." This
design therefore requires the runner's isolation to be identity-level
(distinct uid/gid) or confinement-level (sandbox/container/VM) — not
merely architectural separation within one identity.

**A distinct uid alone is also insufficient if the agent's own process
retains privileged reach that reaches across that identity boundary** —
root, a capability that permits reading another uid's files or memory
(e.g. `CAP_SYS_PTRACE`, `CAP_DAC_OVERRIDE`), an ambient sudo grant, or
an equivalent elevated privilege the agent's process holds. Denying the
agent access to the registry and `.env` content therefore requires both
**file permissions scoped to the runner's distinct identity** *and*
**runtime confinement that actually bounds the agent process's own
privilege** (no unconstrained root, no capability or sandbox-escape path
that lets it reach across the uid boundary) — permissions alone, without
confining what the agent process itself is allowed to do, do not
establish the boundary this design requires.

## What an approval must bind

A single approval binds all of the following *together*, as one unit —
not as independent fields checked in isolation:

- **The registry mapping identity it authorizes** — a runner-held
  reference to the specific registry entry (repo + profile) this approval
  covers. **The approval itself, and any record of it the agent can see,
  never contains the `.env` path or any value** — only an opaque
  reference the runner resolves internally against its own registry. The
  agent-visible approval record is identity-and-reference only.
- **Repo identity**, resolved to an **immutable snapshot** — a specific
  commit/content state, not "whatever is currently checked out," since a
  working tree can change between approval and execution.
- **The full Make closure the target can reach** — the Makefile, the
  named target's recipe, any script it calls, and the dependency code that
  script or recipe loads — **content-addressed** (hashed) as part of the
  approval, not merely named by path. **If this closure cannot be
  confidently enumerated** (dynamic requires, package managers resolving
  versions at run time, interpreted languages pulling in code the hash
  cannot see ahead of time), **the run must instead execute from a
  trusted immutable image or filesystem snapshot pinned by the
  approval, or the run is refused.** Whichever path applies, execution
  happens from **the same pinned bytes the approval references** — the
  hashed closure's actual content, or the pinned image/snapshot itself —
  never by re-opening the working tree's current files at run time and
  trusting that they still match. A content hash recorded without either
  full closure enumeration, or an immutable image/snapshot actually
  executed from, is not treated as sufficient on its own — this design
  makes no unsound claim that hashing alone, divorced from executing the
  hashed bytes themselves, defeats a mutable-input or TOCTOU attack (see
  "Threat model").
- **Filesystem-write policy** — the workspace-write allowlist (see "Local
  read-only, defined as policy" below), bound into the same approval as
  the snapshot and closure above, not a separately granted permission.
- **Env profile mapping** (profile name, not path or values) — resolved
  through the registry-mapping reference above, never carried in the
  approval as a path.
- **Target, working directory, timeout, and an explicit egress policy**
  (destination allowlist plus a reference to the enforcement mechanism
  that applies it — see "Enforced network egress" above).
- **Issuance through the non-agent-controlled channel** named above. An
  approval's binding fields are compared exactly against the run's actual
  parameters; any mismatch aborts rather than being reconciled.

## `.env` and registry access

- **Runner-owned, not agent-readable.** Both the registry and any `.env`
  path it names are owned by the runner's separate OS identity, with no
  group/world access. Denying the agent read access requires **both**
  this permission scoping **and** the runtime confinement described in
  "Why same-UID execution does not satisfy 'enforced isolation'" above —
  file permissions by themselves do not deny access to an agent process
  holding root, a privilege-escalation path, or a capability that
  bypasses ordinary permission checks. Neither property substitutes for
  the other.
- **fd-based open, no symlink-follow, ownership/ACL-checked.** The file is
  opened using an `O_NOFOLLOW`-equivalent open (or by opening a specific
  file descriptor and verifying its identity, not by re-resolving a path
  string), and its ownership/ACL is confirmed to match the runner identity
  with no group/world access, before any content is read. This closes most
  of the symlink-substitution race the prior draft only checked
  lexically — not all of it: a sufficiently timed swap between stat and
  open on some filesystems remains a residual TOCTOU risk this design does
  not claim to fully eliminate.
- **Parsed as data, never sourced or evaluated** — unchanged from the
  prior draft: no shell interpretation of the file's content.
- **Env key allowlist, enforced.** Only variable **names** explicitly
  allowlisted for the approved target are placed into the subprocess
  environment. Names capable of altering loader or interpreter behavior —
  `PATH`, `LD_PRELOAD`, `LD_LIBRARY_PATH`, `DYLD_INSERT_LIBRARIES`,
  `NODE_OPTIONS`, `PYTHONPATH`, `BASH_ENV`, and others not listed here —
  are denied unless individually allowlisted with a stated reason; an
  unlisted key present in the `.env` file causes that key to be dropped,
  not silently passed through. This is new relative to the prior draft,
  which parsed-as-data but did not restrict which keys could reach the
  subprocess.
- **Minimal, explicit subprocess environment** — built from an explicit
  base plus only the allowlisted keys, never the invoking process's
  ambient environment.

## Local read-only, defined as policy

"Read-only" is not inferred from an HTTP verb, a CLI subcommand name, or a
credential's label — none of those reliably indicate absence of side
effects in general. Instead:

- **Filesystem**: the subprocess is denied all writes by default except to
  paths explicitly allowlisted in the approval as workspace output (e.g.
  a scratch/log directory). A target that needs writes outside that
  allowlist must have them added explicitly to the approval, or the run is
  refused.
- **Network**: governed entirely by the egress policy's destination
  allowlist and enforcement mechanism (above) — not by assuming any
  particular verb or operation is inherently safe.
- **Credential scope**: remains an attested claim about the credential
  itself, never something this design verifies against the issuing
  service (unchanged limit from the prior draft).

## Result channel: minimal status to the agent, raw diagnostics human-only

The agent receives a minimal structured status only — an outcome (e.g.
pass/fail), the target and profile names it already knew, and elapsed
time. **Raw stdout/stderr or other diagnostic text is not returned to the
agent by default.** It is written where only a human can choose to review
it directly, outside the agent's own channel — an explicit, human-opt-in
step, not a redaction pass applied before handing the text to the agent.
This bounds, but does not close, the result-channel exfiltration path
named in "Threat model" below.

## Threat model

Findings below reflect unanimous council/paladin agreement on the prior
draft; each is either addressed by a requirement above or stated as an
acknowledged, unresolved residual risk — never silently dropped.

1. **Same-UID execution is not a boundary.** Addressed: "enforced
   isolation" above is now a refuse-if-absent prerequisite, not optional
   hardening.
2. **Arbitrary Make recipes and scripts; the validator does not inspect
   script bodies.** `internal/kit/validate.go` checks only that a hook
   `run` value is one of four fixed strings or an existing path — it
   never reads what a script or target actually does. This proposal does
   not claim otherwise; closure hashing (above) constrains *which* code
   can run under an approval, not *what that code is permitted to do*
   once it runs with the credential.
3. **Mutable post-approval inputs / TOCTOU.** Partially addressed by
   closure content-hashing or an immutable image requirement (above);
   **not fully eliminated** — a host without atomic check-then-open
   guarantees across its whole filesystem can still exhibit a narrow race
   window. Stated as a residual risk, not resolved.
4. **Env keys can control execution.** Addressed by the env key allowlist
   above; residual risk is an incomplete or mis-scoped allowlist, which
   this document does not claim to prevent by design.
5. **Symlink/TOCTOU on `.env` or registry paths.** Addressed by fd-based
   open and ownership/ACL checks above; same atomicity caveat as #3.
6. **Forgeable `approval_verified`-style flags.** Addressed by requiring
   issuance through a channel the agent cannot write to or forge; a
   self-asserted boolean is explicitly rejected as evidence (see "Sample
   placeholders").
7. **No absolute no-secret-exposure guarantee.** Stated directly: nothing
   in this design claims `.env` values can *never* reach an output the
   agent or a log eventually surfaces. Redaction and the minimal-status
   result channel reduce exposure; they do not guarantee its absence.
8. **Egress is not observable or preventable without confinement.**
   Addressed by making enforced network egress mediation a hard
   prerequisite rather than a documented convention — see "ENFORCED
   NETWORK EGRESS" above.
9. **The subprocess itself can exfiltrate secrets through its own
   permitted channels.** This is the residual risk no mechanism here
   closes: once code from the repo runs with real credential values in
   its environment, it can embed those values into a file it is
   explicitly allowlisted to write, a request to a destination the egress
   policy explicitly permits, or its own result/diagnostic output. OS
   isolation and egress mediation bound *where* such output could go
   (only allowlisted paths and destinations); neither inspects *content*
   for embedded secrets within a channel the policy already permits.
   Intentionally malicious or compromised target code operating entirely
   inside its granted permissions is not detected by this design.
10. **Registry, approval, or log material committed into a repository.**
    Unchanged from the prior draft: any such artifact found in a
    repository's tracked tree is treated as a violation of this design's
    premise.

## Isolation and egress: what is required, and what is still not claimed

- **Isolation**: the runner operates under a distinct OS identity or
  equivalent sandbox boundary the agent's process does not share; the
  agent cannot read the registry, any `.env` path, or the subprocess's
  environment or open file descriptors. If a host cannot provide this,
  the feature refuses to operate on that host — not degrades.
- **Egress**: the subprocess's network path has no default route to the
  open internet; permitted requests are forced through a mediating
  enforcement point (a network-namespace/firewall boundary plus a
  destination allowlist, or an equivalent host-level mechanism) that
  blocks anything outside the approval's allowlist at the network layer,
  not inside application code. If no such mechanism exists, the feature
  refuses to operate.
- **What this still does not claim**: neither requirement is described as
  an absolute security guarantee. A sufficiently privileged host
  compromise, a sandbox/container escape vulnerability, or secret
  exfiltration through a channel the policy itself permits (threat #9
  above) are not prevented by isolation or egress mediation alone. This
  design states what boundary is required and refuses to proceed without
  it; it does not claim the boundary is unbreakable.

## Feasibility gates — all must hold, or the run is refused

- **Gate A — Isolation available.** The host can provide a separate OS
  identity or equivalent sandbox boundary between the runner and the
  agent. Otherwise: refuse the feature entirely, not just this run.
- **Gate B — Egress mediation available.** The host can enforce a
  default-deny, allowlist-mediated egress path at the network layer.
  Otherwise: refuse the feature entirely.
- **Gate C — Registry/`.env` ownership and confinement verified.** The
  path resolves (via fd, not re-resolved string) to a file owned by the
  runner identity with no group/world access, **and** the agent process's
  own runtime privilege is confined such that it cannot bypass that
  ownership boundary (no unconstrained root, no capability or escape path
  reaching across the identity boundary — see "Why same-UID execution
  does not satisfy 'enforced isolation'" above). Otherwise: refuse this
  registry entry.
- **Gate D — Closure resolvable and executed from pinned bytes.** The
  target's full Make closure is content-hashable and execution actually
  runs the hashed bytes (not a re-opened working tree), **or** execution
  occurs from a trusted immutable image/snapshot the approval pins.
  Otherwise: refuse this run.
- **Gate E — Approval authentic and exact.** The approval was issued
  through the non-agent-controlled channel and its bound fields match the
  run's actual parameters exactly. Otherwise: refuse this run.
- **Gate F — Env allowlist defined and enforced.** A key allowlist exists
  for the target, and the constructed subprocess environment contains no
  key outside it. Otherwise: refuse this run.

## Proposed acceptance criteria

- Gates A–F all hold before any subprocess is launched; any one failing
  refuses the run (or the whole feature, for A/B) rather than degrading.
- The runner does not intentionally send `.env` values or raw diagnostic
  text to the agent by default — only a minimal structured status is
  returned; raw output remains in a separate human-only review channel.
  This is not a no-leak guarantee against malicious validated code or a
  covert status channel (Threat model #7 and #9).
- No approval is accepted as valid unless it was issued through the
  non-agent-controlled channel; no agent-settable field substitutes for
  that issuance.
- The subprocess's environment contains only explicitly allowlisted keys;
  its filesystem writes are confined to the approval's workspace
  allowlist; its network egress is confined to the approval's destination
  allowlist, enforced outside the application.
- No registry entry, approval record, closure hash, or diagnostic log is
  ever written into a repository's tracked files.
- Every claim this document makes about isolation or egress is scoped to
  "required and refuse-if-absent," never to "guaranteed unbreakable."

## Negative acceptance tests (falsifiable)

Each test below names a concrete, checkable condition and the required
refusal — not a general prose assertion:

1. Runner and agent share one OS identity (no uid/sandbox separation) →
   feature refuses to initialize on that host.
2. Host has no enforceable default-deny egress mechanism available to the
   runner → feature refuses to initialize on that host.
3. `.env` path, opened via fd with `O_NOFOLLOW`-equivalent semantics,
   is group- or world-readable, or owned by an identity other than the
   runner → registration/use of that path is refused.
4. Make closure for the approved target cannot be fully content-hashed and
   no immutable image/snapshot is pinned by the approval, **or** the
   hashed closure exists but execution would read the current working
   tree instead of the pinned bytes → run refused.
5. Approval record was not produced by the designated non-agent channel
   (e.g. it is a field the agent process itself wrote) → run refused.
6. Constructed subprocess environment contains a key not on the target's
   allowlist (e.g. `.env` defines `LD_PRELOAD` and it is not individually
   allowlisted) → that key is dropped and, if dropping breaks a required
   dependency the approval assumed, the run is refused rather than run
   degraded.
7. Subprocess attempts a filesystem write outside the approval's
   workspace allowlist → write refused by the isolation boundary, run
   reported as failed, not partially succeeded.
8. Subprocess attempts a network connection to a destination outside the
   egress policy's allowlist → connection refused at the mediation layer,
   run reported as failed.
9. Approval's bound registry-mapping reference, pinned snapshot/closure,
   filesystem-write policy, target, working directory, timeout, or egress
   policy does not exactly match the run's actual parameters → run
   refused, not reconciled to the approval.
10. Registry, approval record, closure hash, or raw diagnostic log is
    found inside a repository's tracked files → treated as a violation of
    this design's premise, flagged, not treated as an acceptable location.

## Sample placeholders (illustrative only — no secrets, no real paths)

Shapes only; format is unresolved (see "Unresolved"). The registry entry
below is runner-internal — the agent never sees it, not even in redacted
form; it is shown only to illustrate what the runner-held mapping
contains. The approval below is the only record ever agent-visible, and
it carries a registry-mapping *reference*, never the `.env` path itself.
There is no agent-settable boolean approval field — approval is a
reference the non-agent channel issues, not a flag this sample implies an
agent could set itself.

```
# Illustrative registry entry — runner-internal only; never shown to the
# agent, in full or redacted form.
registry_ref: reg-EXAMPLE-NOT-REAL
repo: example-org/example-repo
profile: staging-readonly
env_path: /var/example-runner-home/envs/example-repo/staging-readonly.env
```

```
# Illustrative per-run approval — the only record the agent can see.
# Issuance mechanism (signing, token format, storage) is unresolved;
# this shows bound fields only. No .env path or value appears here.
registry_ref: reg-EXAMPLE-NOT-REAL
repo_commit: 4f1c2ad-EXAMPLE-NOT-REAL
target: make validate-staging-config
closure_hash: sha256-EXAMPLE-NOT-REAL
execute_from: pinned-snapshot-EXAMPLE-NOT-REAL
profile: staging-readonly
workspace_write_allowlist: [/var/example-runner-home/work/example-repo/scratch]
working_dir: /var/example-runner-home/work/example-repo
timeout_seconds: 120
egress_allowlist: [https://staging.example.invalid/health]
issued_by_channel: EXAMPLE-NON-AGENT-CHANNEL-REFERENCE
```

Every identifier above is an obvious placeholder; none of this document's
examples read, or were produced from, any real `.env` file, repository,
or credential.

## Unresolved

- **Registry/approval concrete format, storage, and issuance/signing
  mechanism** — including how a non-agent channel actually produces and
  authenticates an approval reference.
- **Which specific OS/sandbox primitive satisfies "enforced isolation"**
  on a given host (uid separation, container, VM, or other confinement) —
  this document fixes the requirement, not the primitive.
- **Which specific mechanism satisfies "enforced network egress"** per
  host (network namespace plus proxy, firewall rule, or another
  host-level control).
- **What counts as a "fully enumerable" Make closure** for a given
  language/ecosystem, and the immutable-image/snapshot format used when
  it is not.
- **The env key allowlist's default contents**, if any, versus requiring
  every key to be individually justified.
- **Retention policy** for approvals, closure hashes, and diagnostic logs.
- **The workspace-write allowlist's concrete format.**
- **Relationship to `hooks.yaml`'s existing event taxonomy, and any
  host-native hook schema** — deliberately unspecified here, as before.
- **Sequencing against the phase gates** in [Rollout and acceptance
  gates](rollout-and-acceptance-gates.md) — no phase is claimed.

See [Decisions](decisions.md) for this layer tracked alongside agent-kit's
other open questions.
