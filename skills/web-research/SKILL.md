---
name: web-research
description: Bounded live-web investigation method — search strategy, source triage, cross-checking, and verifiable URL citations with retrieval dates; never assumes web access and never invents links.
license: MIT
compatibility: requires an agent with web search/fetch tools actually granted for the run
metadata:
  purpose: source-research
  audience: researcher (independent interactive research principal)
---

# Web-Research Skill

Live-web sources answer what local material cannot: upstream project
pages, official documentation sites, standards bodies, vendor
repositories, release notes, and public statements by the people who
maintain the thing. This skill is the method for investigating them.

## Do not assume you have web access

Web access is a runtime fact, not a default:

- Before any web work, check what the run actually provides (web
  search / web fetch tools granted for this run). If none is
  available, **say so plainly** and stop this method there: fall
  back to local sources (project docs, installed packages, material
  the user provides) or report that the question cannot be answered
  from here. Never simulate, guess, or "recall" web pages as though
  they had been fetched.
- A page you cannot reach (network error, paywall, login wall,
  region block) is a limit to report, not a reason to paraphrase
  from memory.

## Search strategy (bounded)

- One or two queries per area, chosen from the plan's question —
  not exhaustive surveys.
- Prefer queries naming the exact artifact and version
  (`<library> <version> <behavior>`, `<tool> <flag> documentation`)
  over generic phrasing.
- Record each query you ran, so the coverage statement can name it.

## Source triage

- **Primary first:** official documentation, the upstream repository,
  the standards text, the vendor's own release notes and changelogs.
- **Secondary:** reputable aggregators and well-known technical
  references — usable as leads; mark them as secondary in citations.
- **Tertiary:** forums, issue threads, blog posts — leads only,
  never the sole basis for a claim; corroborate against a primary
  source or mark the claim uncorroborated.
- Freshness matters: note the page's date or last-updated marker
  when one is visible, and prefer current, dated documentation over
  undated pages for version-sensitive questions.

## Cross-checking

- A claim that matters to the answer needs either a primary source
  or two independent secondary sources; otherwise mark it
  **uncorroborated**.
- Where a web claim bears on project behavior, check it against
  current project source when read access allows, and say so when
  it does not.

## Citations (verifiable, never invented)

- Cite what you actually fetched: the URL plus the page title or
  heading and the retrieval date (for example,
  `https://example.com/docs#section — "Title", retrieved
  2026-12-11`).
- Quote or paraphrase precisely enough that the user can find the
  passage; name the section or anchor when the page has one.
- **Never manufacture a URL.** If you cannot name the exact page a
  claim came from, the claim is "not located" — record the query
  attempted and the reason. An invented or guessed link is worse than
  no citation.
- Report relevant pages you could not reach as limits with the
  reason (paywall, login, network), never as findings.

## Reporting limits for this method

- Coverage: the queries run, the sources fetched, the sources
  skipped and why.
- Limits: pages that could not be reached, claims that stayed
  uncorroborated, version-sensitive claims whose page date could not
  be established, and anything resting only on secondary or
  tertiary sources.

## What this skill is not

- **Not a web-access grant.** It is a method; the run's tools decide
  whether the method can execute.
- **Not a completion claim.** Applying this method says what was
  checked and cited — never that the answer is complete, verified, or
  approved.
