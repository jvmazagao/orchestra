# agent-kit — Phase 1 Make targets.
#
# These targets are the canonical verification entry points for this kit.
# Agent and hook automation must call these targets instead of ad-hoc
# commands. Agents now exist in this repo (the root-local
# .opencode/agents/ harness and a load-only demo under examples/); the
# hooks.yaml schema is validated but inert in Phase 1, and no hook runs yet.

GO ?= go
PACKAGES := ./...

.DEFAULT_GOAL := changed
.PHONY: fmt lint test changed ast-check

# Pinned local ast-grep CLI, installed via `npm ci` from package-lock.json.
# ast-grep 0.51.3's `sg` alias re-execs `ast-grep` via PATH and fails when run
# as ./node_modules/.bin/sg, so the primary binary name is used instead.
AST_GREP ?= ./node_modules/.bin/ast-grep

## fmt: format every Go source file in the module (writes in place).
fmt:
	$(GO) fmt $(PACKAGES)

## lint: static analysis of the module via go vet.
lint:
	$(GO) vet $(PACKAGES)

## test: run the full Go test suite.
test:
	$(GO) test $(PACKAGES)

## changed: full verification pass to run after making changes.
## The repo is under git now, but this pass still checks the whole module;
## scoping it to changed files would change the target's contract and is
## left for an explicit, separately approved change. Fails if any file
## needs gofmt.
changed: lint test
	@out="$$(gofmt -l .)"; \
	if [ -n "$$out" ]; then \
	  echo "gofmt needed in:"; echo "$$out"; exit 1; \
	fi

## ast-check: opt-in policy checks (NOT part of `changed`).
## The comment policy runs as Go: the fixture tests for
## internal/commentpolicy and cmd/commentcheck, then a read-only scan of
## the kit's Go sources in cmd/ and internal/ via
## `go run ./cmd/commentcheck`. A generic ast-grep lane also runs when
## YAML rule files exist under rules/ (pinned local CLI: run `npm ci`
## first); with no rule files it is skipped explicitly and npm is not
## required. The scan still reports existing Go comments as violations;
## cleaning them up is a separate task.
ast-check:
	@python3 scripts/ast_check_summary.py --ast-grep "$(AST_GREP)" --go "$(GO)"$(if $(AST_CHECK_REPORT), --report "$(AST_CHECK_REPORT)")
