---
name: docs-research
description: Official-documentation investigation method — locate the authoritative copy, pin it to the installed version, quote with exact location, and report version drift; local docs first, never invents doc links or anchors.
license: MIT
compatibility: requires read/search tools; online documentation additionally requires web tools actually granted for the run
metadata:
  purpose: source-research
  audience: researcher (independent interactive research principal)
---

# Docs-Research Skill

Official documentation — manuals, API references, READMEs, man pages,
package-shipped docs, standards documents — is the source of record
for how a tool or library is meant to behave. This skill is the
method for finding and citing it.

## Locate the authoritative copy (local first)

- Check what the run can reach, in order: documentation shipped
  inside the project or repo; docs installed with the tool or
  package (`docs/`, man pages, packaged `README`s); material the
  user provides; and only then the official documentation site —
  a step that needs web tools actually granted for this run, never
  assumed. When web tools are absent, say so plainly and work from
  the local and user-provided copies alone.
- Prefer the copy pinned to the environment in question over a
  generic online copy: the manual installed with that version beats
  the latest online manual when they may differ.
- Name the copy you used in every citation.

## Pin the version

- Establish the installed version first (read-only inspection, with
  explicit user approval where a command is needed): lockfiles,
  version files, `--version` output, or the user's statement.
- Documentation for a different version is a lead, not an answer:
  cite it only with an explicit version-drift note, and prefer
  finding the matching version's docs.
- When the installed version cannot be established, say so —
  findings then carry "version unconfirmed".

## Quote with location

- Cite precisely enough to be found again: file path and line for
  local docs; page, section, or heading for online docs, with the
  retrieval date.
- Quote or paraphrase the exact passage — not a remembered gist.
- **Never invent a documentation link or section number.** If the
  passage cannot be located, the finding is "not located" with the
  query attempted and the reason; a plausible-looking fabricated
  anchor is a manufactured citation.

## Reconcile docs with source

- Where documentation bears on project behavior and read access
  allows, check the claim against current project source (file:line)
  and report agreement or divergence.
- Documentation and source disagreeing is a finding: report both
  citations and the disagreement; do not silently pick a side.

## Reporting limits for this method

- Coverage: which docs were consulted (local, installed, online) and
  which were skipped, and why.
- Limits: version drift, unreachable or missing documentation,
  sections that could not be located, and any doc whose authority
  could not be established (unofficial mirror, undated copy).

## What this skill is not

- **Not a substitute for the docs themselves.** It is a method for
  finding and citing them.
- **Not a completeness claim.** Applying it says what was consulted —
  never that the documentation was exhausted or the answer verified.
