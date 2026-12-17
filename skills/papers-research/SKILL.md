---
name: papers-research
description: Academic-literature investigation method — find papers, separate preprints from peer-reviewed venues, read claims against their own evidence, follow bounded citation chains, and cite only identifiers actually seen; never invents papers or links.
license: MIT
compatibility: requires an agent with web search/fetch tools actually granted for the run, or user-provided papers
metadata:
  purpose: source-research
  audience: researcher (independent interactive research principal)
---

# Papers-Research Skill

Academic papers answer questions the web's day-to-day sources cannot:
what is actually known, with what evidence, and with what limitations.
This skill is the method for investigating the literature without
overstating it.

## Do not assume you have web access

- Papers are usually reached through web tools. Check what the run
  actually provides first; when web tools are not granted for this
  run, say so plainly and work only from papers or excerpts the user
  provides — or report that the literature cannot be searched from
  here. Never "recall" papers as though they had been fetched.
- A paywalled paper you cannot open is a limit to report; abstracts
  and legitimately reachable preprint versions may support narrower
  claims — say exactly which version you read.

## Find candidate papers (bounded)

- One or two searches per area, anchored on the question's exact
  terms and known author or system names — not exhaustive surveys.
- Triage by relevance: title and abstract first; read deeper only
  when the abstract bears on the question.
- Prefer, in order: peer-reviewed venue versions, official preprint
  servers, author-hosted copies, then secondary indexes. Record
  which kind each source is.

## Read claims against evidence

- Separate what a paper **claims** from what it **shows**: the
  abstract's assertion, the experiment or proof behind it, the
  dataset or system scale, and the paper's own limitations section.
- A survey's summary of another paper's result is secondhand; go to
  the original when it matters, or mark the claim as secondhand.
- Note whether a finding is empirical (and at what scale) or
  theoretical, and whether the setting matches the user's question —
  a setting mismatch is a limit to report, not a dismissal.

## Citation chains

- Follow references backward from the most relevant paper when the
  question needs grounding (one or two hops, bounded), and note
  forward pointers (citing or follow-up work) when visible.
- A chain that dead-ends (unreachable, unidentifiable) is recorded
  as "not located" with the attempted hop — never extended by
  guesswork.

## Citations (verifiable, never invented)

- Cite each paper with what you actually saw: title, authors, venue
  or preprint server, year, and the identifier as printed on the
  page you read (DOI, arXiv ID, or publisher page) — plus the
  retrieval date for anything fetched online.
- **Never invent a paper, an identifier, or a link.** If you cannot
  name the exact source, the finding is "not located" with the
  query attempted and the reason. A fabricated citation is worse
  than an honest gap.

## Reporting limits for this method

- Coverage: the searches run, the papers opened (and which version
  of each), and the chains followed.
- Limits: paywalled or unreachable papers, claims resting only on
  abstracts, secondhand summaries not traced to originals, preprints
  not yet peer-reviewed (marked as such), and settings that do not
  match the user's question.

## What this skill is not

- **Not a literature-survey generator.** It answers a bounded
  question with cited evidence; it does not pretend to be
  exhaustive.
- **Not an endorsement.** Reporting a paper's claim is not asserting
  the claim is true — the citation lets the user judge.
