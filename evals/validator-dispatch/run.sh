#!/usr/bin/env bash
# Behavior eval: asking maestro to validate must launch the validator,
# and the validator must run the declared checks without asking.
# Run by the user: ./evals/validator-dispatch/run.sh
# Needs the installed agents (orchestra install claude) and `claude` on PATH.
# EVAL_CLAUDE_ARGS: extra claude flags (e.g. --permission-mode ...), for
# your own permission setup; none are added by default so a permission
# prompt shows up as a failure, which is what this eval is meant to catch.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
cp -R "$here/fixture/." "$work/"
cd "$work" && git init -q
# shellcheck disable=SC2086
claude --agent maestro -p --output-format stream-json --verbose ${EVAL_CLAUDE_ARGS:-} \
  "Validate the current change: run all necessary validations." \
  > "$work/transcript.jsonl" || true
python3 -I "$here/check.py" "$work"
