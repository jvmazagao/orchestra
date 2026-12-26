---
type: Feature
---

# orchestra evaluate

`orchestra evaluate [--project name] [--since YYYY-MM-DD] [--max-over percent]`

Reads the Claude Code transcripts under `~/.claude/projects` and prints, per
agent and for the main session: runs, requests, the share of requests over
100k prompt tokens, and estimated USD at API list price. It writes nothing and
uses no network. A model with no price is counted as `unpriced` and left out
of the USD.

The builder eval passes when at most `--max-over` percent (default 10) of
builder's requests are over 100k.

Exit codes: 0 pass; 1 fail or read error; 2 no builder requests, or usage
error.

The interactive menu's `evaluate` entry runs the same report for a chosen
period.

Source and price table: `internal/spend/spend.go`; flags:
`cmd/agentsync/evaluate.go`.
