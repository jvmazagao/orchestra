#!/usr/bin/env bash
# package_orchestra.sh — opt-in packaging for the "orchestra" release
# layout: an `orchestra` executable (built from ./cmd/agentsync) sitting
# next to a `kit/` directory, so the assembled bundle is self-contained
# and can be taken anywhere together.
#
# This file is SOURCE CODE, not a build hook: no Make target, no Bazel
# rule, and no hook invokes it. It runs in exactly two ways:
#   1. locally — when YOU type the command yourself (the normal
#      development path; --dev exists for it);
#   2. in CI — when the GitHub Actions workflow
#      (.github/workflows/orchestra-release.yml) invokes it, in
#      --release mode with --targets all, after a human publishes a
#      GitHub Release via the UI with a version tag (v1.2.3-style:
#      "v" followed by a digit). Publishing that Release in the UI —
#      not pushing a tag — is what triggers the workflow.
# In BOTH cases this script only ASSEMBLES artifacts under --out: it
# still never publishes or installs anything (see the safety contract
# below). Publishing is a separate step OUTSIDE this script — the
# workflow's own steps in CI, your manual upload locally; never
# here.
#
# Produced layout, all under --out (default: dist/, which .gitignore
# excludes):
#
#   dist/staging/orchestra-<version>-<goos>-<goarch>/
#     orchestra                       <- built from ./cmd/agentsync
#     kit/agentsync.yaml
#     kit/AGENTS.base.md
#     kit/hooks.yaml
#     kit/LICENSE
#     kit/roles/*.md                  <- depth-1 *.md files only
#     kit/skills/**                   <- the whole tree, as-is,
#                                         including project-docs/references
#                                         and no-ai-slop's eval.md/LICENSE
#     kit/plugins/opencode-subagent-sidebar/tui.tsx
#     SHA256SUMS                      <- sha256 of every packaged file
#   dist/orchestra-<version>-<goos>-<goarch>.tar.gz
#   dist/orchestra-<version>-SHA256SUMS       <- sha256 of every tarball
#
# Usage (works from any cwd; paths resolve from the script's location):
#
#   bash scripts/package_orchestra.sh --dev
#   bash scripts/package_orchestra.sh --dev --version scratch-1
#   bash scripts/package_orchestra.sh --dev --targets darwin/arm64
#   bash scripts/package_orchestra.sh --release --version v1.2.3 \
#       --targets all
#   bash scripts/package_orchestra.sh --release --version v1.2.3 \
#       --targets darwin/arm64,linux/amd64
#
# Modes (exactly one is required):
#   --dev       development packaging: a dirty git tree is allowed (and
#               warned about); --version defaults to "dev"; --targets
#               defaults to the host pair.
#   --release   release packaging: a CLEAN git tree is REQUIRED — any
#               modified or untracked file aborts BEFORE anything is
#               written; --version and --targets are required; release
#               binaries additionally get -s -w on top of -trimpath.
#               This is the mode the CI workflow
#               (.github/workflows/orchestra-release.yml) runs
#               (--targets all) after a human publishes a GitHub
#               Release via the UI with a version tag; you can also
#               run it yourself locally.
#
# Targets (--targets LIST, comma-separated; "all" = the four cross pairs):
#   local  darwin/amd64  darwin/arm64  linux/amd64  linux/arm64  all
#
# Version injection: the version is passed to the build as
#   go build -ldflags "-X main.version=<version>"
# for package main in ./cmd/agentsync (the `version` string variable
# being introduced there). Until that variable exists, the Go linker
# ignores the flag and the build still succeeds.
#
# Safety contract (enforced below, not just promised):
#   * Opt-in only: no mode flag given => usage printed, exit 2, nothing
#     written.
#   * Fail closed BEFORE writing: every refusal — missing or symlinked
#     source, secret-looking filename, invalid version charset, unsafe
#     --out, dirty tree in release mode, or a requested output path
#     (staging directory, tarball, checksum file) that already exists —
#     is collected in read-only preflight passes that run entirely
#     before the first write under --out.
#   * Never deletes or overwrites outputs: this script contains no rm.
#     A pre-existing staging directory, tarball, or checksum file —
#     including one that is a (possibly dangling) symlink — aborts the
#     run with the exact path and a manual action; you move it aside
#     yourself, or rerun with a different --version/--out.
#   * Explicit sources only, no broad wildcards: the kit is copied from
#     fixed, named paths; the only glob is roles/*.md, scoped to depth 1
#     and filtered to regular files.
#   * Symlinks abort: every packaged source path, and everything under
#     roles/ and skills/, must be real; staging is scanned again after
#     copying. Symlinks are never packaged and never followed.
#   * No secret-looking filename is packaged (.env*, *.pem, *.key,
#     id_rsa*, id_ed25519*, id_ecdsa*, *.p12, *.pfx, *.kdbx under
#     roles/ or skills/); hits are refused and listed for your manual
#     review, never deleted.
#   * No shell injection: --version is charset-validated
#     ([A-Za-z0-9][A-Za-z0-9._+-]{0,63}) before it is used anywhere;
#     targets come from a fixed allowlist; nothing is eval'd; every
#     expansion is quoted. Fixed, space-free name lists are the only
#     deliberate unquoted word splits in this file.
#   * Never publishes, never installs: no curl/wget/gh/git push, no
#     sudo, no writes outside --out (the Go build cache aside), and no
#     PATH edits — the ending summary PRINTS manual next steps for you
#     to run yourself, or not.
#   * The only commands run are: git (read-only status/rev-parse/tag
#     queries), go build (executed in the repository root, where
#     go.mod lives), mkdir, cp, find, tar, and a sha256 tool (sha256sum
#     / shasum / openssl — first found). NEVER run by this script:
#     bazel, make, gofmt, go vet, go test, npm, rm, or any network
#     command.
#
# Exit codes:
#   0    packaged as planned
#   1    refused for safety, or failed (repository sources were never
#        modified; partial, disposable output may remain under --out)
#   2    usage error

[ -n "${BASH_VERSION:-}" ] || {
    echo "package_orchestra: run me under bash, e.g. bash scripts/package_orchestra.sh" >&2
    exit 1
}
set -Eeuo pipefail

PROG="${0##*/}"

trap 'echo "$PROG: FAILED near line $LINENO — repository source files are never modified by this script; only the output directory (plus the Go build cache) is written; partial output there may need manual cleanup" >&2' ERR

# Resolve the repository root from this script's own location, so the
# script works from any cwd. Physical paths (pwd -P) so symlinked
# checkout paths cannot smuggle a symlink into the root.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd -P)"

readonly BIN_NAME="orchestra"
readonly MAIN_PKG_DIR="cmd/agentsync"
readonly VERSION_VAR="main.version"
readonly KIT_TOP_FILES="agentsync.yaml AGENTS.base.md hooks.yaml LICENSE"
readonly KIT_SKILLS_REQUIRED="skills/project-docs/references"
readonly KIT_PLUGIN_FILE="plugins/opencode-subagent-sidebar/tui.tsx"
readonly DEFAULT_OUT_DIR="dist"
readonly CROSS_TARGETS="darwin/amd64 darwin/arm64 linux/amd64 linux/arm64"

MODE=""
VERSION=""
TARGETS_RAW=""
TARGETS_FINAL=""
OUT_DIR="$DEFAULT_OUT_DIR"
OUT_ROOT=""
DO_TARBALL=1
DO_CHECKSUMS=1
SHA_TOOL=""
HOST_GOOS=""
HOST_GOARCH=""
GIT_HEAD=""
TARBALLS=""
STAGES=""
REASONS=()

die() {
    echo "$PROG: $*" >&2
    exit 1
}

die_usage() {
    echo "$PROG: $*" >&2
    exit 2
}

warn() {
    echo "$PROG: warning: $*" >&2
}

add_reason() {
    REASONS+=("$1")
}

fail_if_reasons() {
    if [ "${#REASONS[@]}" -eq 0 ]; then
        return 0
    fi
    echo "$PROG: refusing to package — ${#REASONS[@]} reason(s); nothing was written:" >&2
    local r
    for r in "${REASONS[@]}"; do
        printf '  - %s\n' "$r" >&2
    done
    exit 1
}

usage() {
    cat <<'EOF'
package_orchestra.sh — opt-in packaging of the orchestra release
layout: an `orchestra` binary (built from ./cmd/agentsync) next to a
kit/ directory. Nothing is installed, published, or added to PATH.

usage:
  bash scripts/package_orchestra.sh --dev    [--version V] [--targets LIST]
                                       [--out DIR] [--skip-tarball]
                                       [--skip-checksums]
  bash scripts/package_orchestra.sh --release --version V --targets LIST
                                       [--out DIR] [--skip-tarball]
                                       [--skip-checksums]

modes (exactly one required):
  --dev       local development packaging: a dirty git tree is allowed
              (warned); --version defaults to "dev", --targets to
              "local"
  --release   release packaging: a CLEAN git tree is required (the run
              aborts BEFORE writing anything); --version and --targets
              are required; the binary is additionally stripped
              (-s -w) over -trimpath; the mode the CI workflow
              (.github/workflows/orchestra-release.yml) runs
              (--targets all) after a human publishes a GitHub
              Release via the UI with a version tag — and one you can
              run yourself locally too

options:
  --version V       version string injected via -ldflags
                    "-X main.version=V"; charset: letters, digits,
                    '.', '_', '-', '+' (max 64 chars)
  --targets LIST   comma-separated from: local, all, darwin/amd64,
                    darwin/arm64, linux/amd64, linux/arm64 ("all"
                    expands to the four cross pairs); REQUIRED for
                    --release
  --out DIR         output root (default: dist/, relative to the repo
                    root); must not be /, your home, or the repo root;
                    a relative DIR may not climb out of the repo or
                    pass through a symlink; pre-existing outputs abort
                    the run — nothing is ever deleted or overwritten
  --skip-tarball   assemble staging directories only; write no tarballs
  --skip-checksums write no SHA256SUMS files (not recommended for
                    release)
  -h, --help        print this usage

outputs (under --out):
  staging/orchestra-<v>-<goos>-<goarch>/   the assembled package:
      orchestra                            binary from ./cmd/agentsync
      kit/agentsync.yaml, kit/AGENTS.base.md, kit/hooks.yaml, kit/LICENSE
      kit/roles/*.md                       depth-1 role files
      kit/skills/**                        whole tree, incl.
                                           project-docs/references and
                                           no-ai-slop's eval.md/LICENSE
      kit/plugins/opencode-subagent-sidebar/tui.tsx
      SHA256SUMS                           checksums of the above
  orchestra-<v>-<goos>-<goarch>.tar.gz      one per target (unless
                                           skipped)
  orchestra-<v>-SHA256SUMS                  checksums of every tarball

exit codes: 0 packaged; 1 refused for safety or failed; 2 usage error

This script never runs bazel, make, gofmt, go vet, go test, npm, or any
network command; it never publishes or installs anything. It runs when
you invoke it yourself (local development) or when the CI workflow
(.github/workflows/orchestra-release.yml) invokes it, in --release mode
with --targets all, after a human publishes a GitHub Release via the UI
with a version tag (release packaging); either way it only builds and
assembles artifacts, and does not publish them. Publishing is a
separate step — yours manually, or the workflow's own steps in CI;
never this script.
EOF
}

version_is_safe() {
    local re='^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$'
    [[ "$VERSION" =~ $re ]]
}

target_is_valid() {
    case "$1" in
        local|all|darwin/amd64|darwin/arm64|linux/amd64|linux/arm64) return 0 ;;
    esac
    return 1
}

validate_and_expand_targets() {
    case "$TARGETS_RAW" in
        *,,*|,*|*,)
            die_usage "empty item in --targets '$TARGETS_RAW'"
            ;;
    esac
    local parts expanded=" " t c
    IFS=',' read -r -a parts <<<"$TARGETS_RAW"
    for t in "${parts[@]}"; do
        if ! target_is_valid "$t"; then
            die_usage "invalid target '$t'; allowed: local, all, darwin/amd64, darwin/arm64, linux/amd64, linux/arm64"
        fi
        if [ "$t" = "all" ]; then
            for c in $CROSS_TARGETS; do
                case "$expanded" in
                    *" $c "*) ;;
                    *) expanded="$expanded$c " ;;
                esac
            done
        else
            case "$expanded" in
                *" $t "*) ;;
                *) expanded="$expanded$t " ;;
            esac
        fi
    done
    TARGETS_FINAL="$expanded"
}

# normalize_rel_out lexically resolves a RELATIVE --out against
# REPO_ROOT: "." components are dropped, ".." pops one component, and
# ".." at the top of the stack is refused — the path can never climb
# out of the repository. Each surviving component that already exists
# must be a real directory; a symlinked component (dangling or not) or
# a non-directory is refused, so no later write can be redirected
# through a link. Path components cannot contain "/", so the
# slash-joined accumulator below is lossless even for names with
# spaces. On success OUT_ROOT is set to "$REPO_ROOT/$rel" (or to
# REPO_ROOT when everything cancels out). On refusal OUT_ROOT stays
# empty and a reason is recorded. The function ALWAYS returns 0 — like
# every other refusal here, it must flow through add_reason and the
# fail_if_reasons list, and a nonzero return under set -e would abort
# the script before that list could be printed.
normalize_rel_out() {
    local raw="$OUT_DIR" parts comp rel="" walk seg cur
    case "$raw" in
        *$'\n'*|*$'\r'*)
            add_reason "refusing --out '$raw': it contains a line break"
            return 0
            ;;
    esac
    IFS='/' read -r -a parts <<<"$raw"
    if [ "${#parts[@]}" -eq 0 ]; then
        add_reason "refusing --out '$raw': it resolves to no path component"
        return 0
    fi
    for comp in "${parts[@]}"; do
        case "$comp" in
            ""|".") ;;
            "..")
                if [ -z "$rel" ]; then
                    add_reason "refusing --out '$raw': '..' would climb out of the repository — keep the output inside the checkout, or pass an absolute path you explicitly want"
                    return 0
                fi
                case "$rel" in
                    */*) rel="${rel%/*}" ;;
                    *)   rel="" ;;
                esac
                ;;
            *)
                if [ -z "$rel" ]; then
                    rel="$comp"
                else
                    rel="$rel/$comp"
                fi
                ;;
        esac
    done
    if [ -z "$rel" ]; then
        OUT_ROOT="$REPO_ROOT"
        return 0
    fi
    cur="$REPO_ROOT"
    walk="$rel"
    while [ -n "$walk" ]; do
        seg="${walk%%/*}"
        if [ "$walk" = "$seg" ]; then
            walk=""
        else
            walk="${walk#*/}"
        fi
        cur="$cur/$seg"
        if [ -L "$cur" ]; then
            add_reason "refusing --out '$raw': '$cur' is a symbolic link — outputs are never written through symlinks; remove or rename the link by hand, or pass the real path"
            return 0
        fi
        if [ -e "$cur" ] && [ ! -d "$cur" ]; then
            add_reason "refusing --out '$raw': '$cur' exists but is not a directory; inspect it by hand and rerun"
            return 0
        fi
    done
    OUT_ROOT="$REPO_ROOT/$rel"
}

# resolve_out validates --out BEFORE any write happens. Relative
# paths are lexically confined to the repository (no ".." escape, no
# symlinked component); an --out that is itself a symlink — dangling or
# not — is refused; an existing directory is normalized to its
# physical path (pwd -P); and the three obviously dangerous roots are
# refused.
resolve_out() {
    OUT_ROOT=""
    case "$OUT_DIR" in
        "") add_reason "--out must not be empty" ;;
        /*) OUT_ROOT="$OUT_DIR" ;;
        *)  normalize_rel_out "$OUT_DIR" ;;
    esac
    while [ -n "$OUT_ROOT" ] && [ "$OUT_ROOT" != "/" ] &&
          [ "${OUT_ROOT%/}" != "$OUT_ROOT" ]; do
        OUT_ROOT="${OUT_ROOT%/}"
    done
    if [ -n "$OUT_ROOT" ] && [ -L "$OUT_ROOT" ]; then
        add_reason "refusing --out '$OUT_DIR': it is a symbolic link — outputs are never written through symlinks; pass the real target path instead"
    elif [ -n "$OUT_ROOT" ] && [ -e "$OUT_ROOT" ] && [ ! -d "$OUT_ROOT" ]; then
        add_reason "refusing --out '$OUT_DIR': it exists but is not a directory; inspect it by hand and rerun"
    fi
    if [ -n "$OUT_ROOT" ] && [ -d "$OUT_ROOT" ]; then
        OUT_ROOT="$(cd "$OUT_ROOT" 2>/dev/null && pwd -P)" ||
            add_reason "cannot inspect the --out path '$OUT_DIR' (it exists but cannot be entered/resolved)"
    fi
    if [ "$OUT_ROOT" = "/" ]; then
        add_reason "refusing --out '/': the output directory must not be the filesystem root"
    fi
    if [ "$OUT_ROOT" = "$REPO_ROOT" ]; then
        add_reason "refusing an --out that is the repository root itself"
    fi
    if [ -n "${HOME:-}" ] && [ "$OUT_ROOT" = "$HOME" ]; then
        add_reason "refusing an --out that is your home directory"
    fi
}

# preflight collects EVERY refusal reason before the first write. It is
# entirely read-only.
preflight() {
    local f src found suspect bad_link

    # Toolchain.
    if ! command -v go >/dev/null 2>&1; then
        add_reason "the go toolchain was not found on PATH; the $BIN_NAME binary is built with go build"
    fi
    if [ ! -f "$REPO_ROOT/go.mod" ]; then
        add_reason "no go.mod at $REPO_ROOT — this script must sit inside the repository checkout (scripts/package_orchestra.sh)"
    fi
    found=0
    for src in "$REPO_ROOT/$MAIN_PKG_DIR"/*.go; do
        if [ -f "$src" ]; then
            found=1
            break
        fi
    done
    if [ "$found" -ne 1 ]; then
        add_reason "no .go files in $MAIN_PKG_DIR — nothing to build the $BIN_NAME binary from"
    fi

    # Checksum tool (unless skipped).
    if [ "$DO_CHECKSUMS" -eq 1 ]; then
        if command -v sha256sum >/dev/null 2>&1; then
            SHA_TOOL="sha256sum"
        elif command -v shasum >/dev/null 2>&1; then
            SHA_TOOL="shasum"
        elif command -v openssl >/dev/null 2>&1; then
            SHA_TOOL="openssl"
        else
            add_reason "no sha256 tool on PATH (need one of: sha256sum, shasum, openssl); pass --skip-checksums or install one"
        fi
    fi

    # Fixed kit files at the repository root.
    for f in $KIT_TOP_FILES; do
        if [ -L "$REPO_ROOT/$f" ]; then
            add_reason "$f is a symbolic link; refusing to package through it — replace it with a real file and rerun"
        elif [ ! -f "$REPO_ROOT/$f" ]; then
            add_reason "missing kit source file $f (expected at the repository root)"
        fi
    done

    # roles/
    if [ -L "$REPO_ROOT/roles" ]; then
        add_reason "roles/ is a symbolic link; refusing to package through it"
    elif [ ! -d "$REPO_ROOT/roles" ]; then
        add_reason "missing roles/ directory (expected at the repository root)"
    else
        found=0
        for src in "$REPO_ROOT"/roles/*.md; do
            if [ -f "$src" ]; then
                found=1
                break
            fi
        done
        if [ "$found" -ne 1 ]; then
            add_reason "roles/ holds no depth-1 *.md file; kit/roles would be empty"
        fi
    fi

    # skills/ (the whole tree is packaged as-is).
    if [ -L "$REPO_ROOT/skills" ]; then
        add_reason "skills/ is a symbolic link; refusing to package through it"
    elif [ ! -d "$REPO_ROOT/skills" ]; then
        add_reason "missing skills/ directory (expected at the repository root)"
    elif [ ! -e "$REPO_ROOT/$KIT_SKILLS_REQUIRED" ]; then
        add_reason "missing $KIT_SKILLS_REQUIRED (required by the packaging layout)"
    fi

    # plugins/ single file, with its ancestor chain.
    if [ -L "$REPO_ROOT/plugins" ]; then
        add_reason "plugins/ is a symbolic link; refusing to package through it"
    elif [ ! -d "$REPO_ROOT/plugins" ]; then
        add_reason "missing plugins/ directory (expected at the repository root)"
    elif [ -L "$REPO_ROOT/plugins/opencode-subagent-sidebar" ]; then
        add_reason "plugins/opencode-subagent-sidebar is a symbolic link; refusing to package through it"
    elif [ ! -d "$REPO_ROOT/plugins/opencode-subagent-sidebar" ]; then
        add_reason "missing plugins/opencode-subagent-sidebar directory"
    elif [ -L "$REPO_ROOT/$KIT_PLUGIN_FILE" ]; then
        add_reason "$KIT_PLUGIN_FILE is a symbolic link; refusing to package through it"
    elif [ ! -f "$REPO_ROOT/$KIT_PLUGIN_FILE" ]; then
        add_reason "missing plugin source $KIT_PLUGIN_FILE"
    fi

    # Whole-tree scans over the two directories copied recursively.
    # Read-only; any symlink or secret-looking filename is a refusal
    # that names the offending paths for manual handling.
    if [ -d "$REPO_ROOT/roles" ] && [ -d "$REPO_ROOT/skills" ]; then
        bad_link="$(find "$REPO_ROOT/roles" "$REPO_ROOT/skills" -type l -print)" ||
            add_reason "cannot scan roles/ and skills/ for symbolic links"
        if [ -n "$bad_link" ]; then
            add_reason "symbolic link(s) inside the packaged trees — symlinks are never packaged and never followed; remove or resolve them by hand and rerun:
$bad_link"
        fi
        suspect="$(find "$REPO_ROOT/roles" "$REPO_ROOT/skills" -type f \
            \( -name '.env' -o -name '.env.*' -o -name '*.pem' -o -name '*.key' \
            -o -name 'id_rsa*' -o -name 'id_ed25519*' -o -name 'id_ecdsa*' \
            -o -name '*.p12' -o -name '*.pfx' -o -name '*.kdbx' \) -print)" ||
            add_reason "cannot scan roles/ and skills/ for secret-looking filenames"
        if [ -n "$suspect" ]; then
            add_reason "secret-looking filename(s) inside the packaged trees — inspect these by hand; nothing was packaged and nothing was deleted:
$suspect"
        fi
    fi

    resolve_out
}

# host_pair resolves the local build pair and charset-checks both
# values before they are used inside file names.
host_pair() {
    local goos goarch
    goos="$(go env GOOS)" || die "cannot read 'go env GOOS'"
    goarch="$(go env GOARCH)" || die "cannot read 'go env GOARCH'"
    local re='^[a-z0-9]+$'
    [[ "$goos" =~ $re ]] || die "unexpected GOOS value from go env: '$goos'"
    [[ "$goarch" =~ $re ]] || die "unexpected GOARCH value from go env: '$goarch'"
    HOST_GOOS="$goos"
    HOST_GOARCH="$goarch"
}

# dev_out_warning notes (dev mode only) when the chosen output directory
# is not git-ignored, because that would dirty the tree for later
# release runs.
dev_out_warning() {
    command -v git >/dev/null 2>&1 || return 0
    git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1 || return 0
    if ! git -C "$REPO_ROOT" check-ignore -q "$OUT_ROOT/staging" 2>/dev/null; then
        warn "the output directory '$OUT_ROOT' is not covered by .gitignore; packaged files will show up as untracked in git, and a later --release run will refuse this dirty state"
    fi
}

# git_state_checks — release mode REQUIRES a clean tree and aborts
# BEFORE any write; dev mode only warns. All git usage here is
# read-only.
git_state_checks() {
    if [ "$MODE" = "release" ]; then
        if ! command -v git >/dev/null 2>&1; then
            die "release packaging requires git on PATH to prove the tree is clean; use --dev for a local build instead"
        fi
        if ! git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
            die "$REPO_ROOT is not a git work tree; release packaging refuses to continue (use --dev for a local build)"
        fi
        GIT_HEAD="$(git -C "$REPO_ROOT" rev-parse HEAD)" ||
            die "cannot resolve HEAD (empty repository?); release packaging refuses"
        local dirty
        dirty="$(git -C "$REPO_ROOT" status --porcelain)" ||
            die "git status failed; release packaging refuses to continue without it"
        if [ -n "$dirty" ]; then
            {
                echo "$PROG: refusing RELEASE packaging: the git tree is dirty."
                echo "$PROG: release artifacts must come from a clean, identifiable commit; nothing was written."
                echo "$PROG: git status --porcelain (first 20 entries):"
                printf '%s\n' "$dirty" | sed -n '1,20p'
            } >&2
            local n
            n="$(printf '%s\n' "$dirty" | wc -l | tr -d '[:space:]')"
            if [ "$n" -gt 20 ]; then
                echo "$PROG: ...and $((n - 20)) more; run 'git status' yourself for the full list" >&2
            fi
            echo "$PROG: commit or stash your work and rerun, or use --dev (a dirty tree is allowed there by design)" >&2
            exit 1
        fi
        if [ "${VERSION#v}" != "$VERSION" ]; then
            if ! git -C "$REPO_ROOT" tag --points-at HEAD 2>/dev/null | grep -Fxq "$VERSION"; then
                warn "no git tag '$VERSION' points at HEAD ($GIT_HEAD); continuing — informational only, not a refusal"
            fi
        fi
    else
        if command -v git >/dev/null 2>&1 &&
            git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
            if [ -n "$(git -C "$REPO_ROOT" status --porcelain)" ]; then
                warn "dev packaging on a DIRTY tree — allowed by design; a --release run would refuse this state"
            fi
            dev_out_warning
        fi
    fi
}

# check_output_collisions is the read-only fail-closed pass over every
# path this run intends to write. It runs after the version, targets,
# and host pair are resolved and BEFORE the first mkdir. Any existing
# staging directory, tarball, or checksum file — including one that is
# a symlink, even a dangling one ([ -e ] misses those; -L catches
# them) — is a refusal that names the exact path and the manual
# action. This script never deletes or overwrites outputs.
check_output_collisions() {
    local t goos goarch name stage tb agg seen=" "
    if [ -L "$OUT_ROOT/staging" ]; then
        add_reason "'$OUT_ROOT/staging' is a symbolic link — outputs are never written through symlinks; remove or rename it by hand and rerun"
    elif [ -e "$OUT_ROOT/staging" ] && [ ! -d "$OUT_ROOT/staging" ]; then
        add_reason "'$OUT_ROOT/staging' exists but is not a directory; inspect it by hand and rerun"
    fi
    for t in $TARGETS_FINAL; do
        if [ "$t" = "local" ]; then
            goos="$HOST_GOOS"
            goarch="$HOST_GOARCH"
        else
            goos="${t%/*}"
            goarch="${t#*/}"
        fi
        name="$BIN_NAME-$VERSION-$goos-$goarch"
        case "$seen" in
            *" $name "*) continue ;;
        esac
        seen="$seen$name "
        stage="$OUT_ROOT/staging/$name"
        if [ -e "$stage" ] || [ -L "$stage" ]; then
            add_reason "staging directory already exists: '$stage' — nothing was deleted or overwritten; move it aside yourself (e.g. mv '$stage' '${stage}.old'), or rerun with a different --version or --out"
        fi
        if [ "$DO_TARBALL" -eq 1 ]; then
            tb="$OUT_ROOT/$name.tar.gz"
            if [ -e "$tb" ] || [ -L "$tb" ]; then
                add_reason "tarball already exists: '$tb' — nothing was deleted or overwritten; move it aside yourself, or rerun with a different --version, --out, or --skip-tarball"
            fi
        fi
    done
    if [ "$DO_CHECKSUMS" -eq 1 ] && [ "$DO_TARBALL" -eq 1 ]; then
        agg="$OUT_ROOT/$BIN_NAME-$VERSION-SHA256SUMS"
        if [ -e "$agg" ] || [ -L "$agg" ]; then
            add_reason "checksum file already exists: '$agg' — nothing was deleted or overwritten; move it aside yourself, or rerun with a different --version, --out, or --skip-checksums"
        fi
    fi
}

build_binary() {
    local goos="$1" goarch="$2" out="$3" flags
    flags="-X $VERSION_VAR=$VERSION"
    if [ "$MODE" = "release" ]; then
        flags="-s -w $flags"
    fi
    echo "$PROG:   building $BIN_NAME for $goos/$goarch (package ./$MAIN_PKG_DIR; CGO_ENABLED=0, -trimpath, -ldflags \"$flags\")"
    # go build resolves the module from its working directory: run from
    # an arbitrary cwd, the absolute package path falls outside the
    # caller's module (or outside any module) and the build fails or
    # misresolves. Execute it from REPO_ROOT — where go.mod lives — and
    # reference the package relatively. "$out" is absolute, so the cd
    # cannot move the binary. trap - ERR stops the subshell from
    # double-printing the generic failure banner; the || branch
    # reports the precise error exactly once.
    (
        trap - ERR
        cd "$REPO_ROOT" || exit 1
        GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 \
            go build -trimpath -ldflags "$flags" -o "$out" "./$MAIN_PKG_DIR"
    ) || die "go build failed for $goos/$goarch (package ./$MAIN_PKG_DIR, executed from the repository root $REPO_ROOT)"
}

# copy_kit assembles the package's kit/ from the fixed source list.
# Every source was existence- and symlink-checked in preflight; the
# roles glob is depth-1 and -f-filtered; skills/ is copied whole, as
# the layout requires.
copy_kit() {
    local stage="$1" f src
    for f in $KIT_TOP_FILES; do
        cp "$REPO_ROOT/$f" "$stage/kit/$f"
    done
    mkdir -p "$stage/kit/roles"
    for src in "$REPO_ROOT"/roles/*.md; do
        if [ -f "$src" ]; then
            cp "$src" "$stage/kit/roles/"
        fi
    done
    cp -R "$REPO_ROOT/skills" "$stage/kit/skills"
    mkdir -p "$stage/kit/plugins/opencode-subagent-sidebar"
    cp "$REPO_ROOT/$KIT_PLUGIN_FILE" "$stage/kit/plugins/opencode-subagent-sidebar/tui.tsx"
}

# post_copy_scan re-checks the assembled package for symlinks before it
# is tarred (defense in depth on top of the source-side scans).
post_copy_scan() {
    local stage="$1" bad
    bad="$(find "$stage" -type l -print)"
    if [ -n "$bad" ]; then
        die "symbolic link(s) found in the staged package — refusing to package or tar it:
$bad"
    fi
}

# append_sum writes one "<sha256>  <relpath>" line (the standard
# sha256sum/shassum -c format) to the given sums file, validating the
# hash shape before anything is written.
append_sum() {
    local file="$1" rel="$2" sums="$3" hash
    case "$SHA_TOOL" in
        sha256sum) hash="$(sha256sum "$file" | awk '{print $1}')" ;;
        shasum) hash="$(shasum -a 256 "$file" | awk '{print $1}')" ;;
        openssl) hash="$(openssl dgst -sha256 -r "$file" | awk '{print $1}')" ;;
        *) die "internal: sha256 tool not resolved" ;;
    esac
    if [ "${#hash}" -ne 64 ]; then
        die "unexpected sha256 output for $file (got ${#hash} characters, expected 64)"
    fi
    case "$hash" in
        *[!0-9a-f]*) die "unexpected sha256 output for $file: not lowercase hexadecimal" ;;
    esac
    printf '%s  %s\n' "$hash" "$rel" >>"$sums"
}

write_stage_sums() {
    local stage="$1" p
    : > "$stage/SHA256SUMS"
    while IFS= read -r -d '' p; do
        append_sum "$p" "${p#"$stage"/}" "$stage/SHA256SUMS"
    done < <(find "$stage" -type f ! -name 'SHA256SUMS' -print0)
    echo "$PROG:   checksums: $stage/SHA256SUMS"
}

write_dist_sums() {
    local agg="$OUT_ROOT/$BIN_NAME-$VERSION-SHA256SUMS" tb
    : > "$agg"
    while IFS= read -r tb; do
        [ -n "$tb" ] || continue
        append_sum "$tb" "${tb##*/}" "$agg"
    done <<<"$TARBALLS"
    echo "$PROG: tarball checksums: $agg"
}

summary() {
    echo
    echo "$PROG: done. This script did NOT install anything, did NOT publish"
    echo "$PROG: anything, and did NOT touch your PATH. All output lives in:"
    echo "$PROG:   $OUT_ROOT"
    local s tb
    while IFS= read -r s; do
        [ -n "$s" ] || continue
        echo "$PROG: package : $s"
    done <<<"$STAGES"
    while IFS= read -r tb; do
        [ -n "$tb" ] || continue
        echo "$PROG: tarball : $tb"
    done <<<"$TARBALLS"
    if [ "$DO_CHECKSUMS" -eq 1 ] && [ "$DO_TARBALL" -eq 1 ] && [ -n "$TARBALLS" ]; then
        echo "$PROG: sums    : $OUT_ROOT/$BIN_NAME-$VERSION-SHA256SUMS"
    fi
    echo
    echo "Manual next steps (yours to run, only if you want them):"
    if [ "$DO_CHECKSUMS" -eq 1 ]; then
        case "$SHA_TOOL" in
            sha256sum)
                echo "  verify tarballs:        cd \"$OUT_ROOT\" && sha256sum -c $BIN_NAME-$VERSION-SHA256SUMS"
                echo "  verify a package:       cd \"<package dir>\" && sha256sum -c SHA256SUMS"
                ;;
            shasum)
                echo "  verify tarballs:        cd \"$OUT_ROOT\" && shasum -a 256 -c $BIN_NAME-$VERSION-SHA256SUMS"
                echo "  verify a package:       cd \"<package dir>\" && shasum -a 256 -c SHA256SUMS"
                ;;
            openssl)
                echo "  hashes are listed in $OUT_ROOT/$BIN_NAME-$VERSION-SHA256SUMS and in each"
                echo "  package's SHA256SUMS; compare with: openssl dgst -sha256 <file>"
                ;;
        esac
    fi
    echo "  try the binary:        \"<package dir>/$BIN_NAME\" --help"
    echo "  install locally:       copy or extract a package directory wherever you want"
    echo "                          (e.g. tar -xzf <tarball> -C ~/opt); keep $BIN_NAME and kit/"
    echo "                          adjacent wherever you put them; adding the directory to"
    echo "                          PATH is your own manual decision"
    echo "  publish:               upload the tarballs (and the SHA256SUMS file) to a GitHub"
    echo "                          Release yourself; this script never publishes"
}

parse_args() {
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --dev|--release)
                if [ -n "$MODE" ]; then
                    die_usage "--dev and --release are mutually exclusive"
                fi
                MODE="${1#--}"
                ;;
            --version)
                [ "$#" -ge 2 ] || die_usage "--version requires a value"
                VERSION="$2"
                shift
                ;;
            --targets)
                [ "$#" -ge 2 ] || die_usage "--targets requires a value"
                TARGETS_RAW="$2"
                shift
                ;;
            --out)
                [ "$#" -ge 2 ] || die_usage "--out requires a value"
                OUT_DIR="$2"
                shift
                ;;
            --skip-tarball)
                DO_TARBALL=0
                ;;
            --skip-checksums)
                DO_CHECKSUMS=0
                ;;
            -h|--help)
                usage
                exit 0
                ;;
            *)
                die_usage "unknown argument '$1' (run with --help for usage)"
                ;;
        esac
        shift
    done
}

main() {
    parse_args "$@"
    if [ -z "$MODE" ]; then
        echo "$PROG: no mode given — nothing was written; pick one:" >&2
        usage >&2
        exit 2
    fi

    if [ -z "$VERSION" ]; then
        if [ "$MODE" = "release" ]; then
            die_usage "--release requires --version VERSION (for example: v1.2.3)"
        fi
        VERSION="dev"
    fi
    version_is_safe ||
        die_usage "invalid --version '$VERSION': start with a letter or digit; only letters, digits, '.', '_', '-', '+' allowed; at most 64 characters"

    if [ -z "$TARGETS_RAW" ]; then
        if [ "$MODE" = "release" ]; then
            die_usage "--release requires --targets LIST (for example: --targets all, or --targets darwin/arm64,linux/amd64)"
        fi
        TARGETS_RAW="local"
    fi
    validate_and_expand_targets

    preflight
    fail_if_reasons

    if [ "$MODE" = "release" ] && [ "$DO_CHECKSUMS" -eq 0 ]; then
        warn "release packaging WITHOUT checksums (--skip-checksums): tarball consumers will have nothing to verify"
    fi

    # Resolved only when needed; requires go, which preflight proved.
    case "$TARGETS_FINAL" in
        *" local "*) host_pair ;;
    esac

    git_state_checks

    # Read-only fail-closed pass over every intended output path; by
    # now the version, targets, and host pair are all resolved. The
    # second reasons check gates the first write below — a run never
    # deletes or overwrites, so existing outputs stop it here.
    check_output_collisions
    fail_if_reasons

    # The plan, printed before anything is written.
    local disp="$TARGETS_FINAL"
    disp="${disp# }"
    disp="${disp% }"
    echo "$PROG: mode     : $MODE"
    echo "$PROG: version  : $VERSION (injected via -ldflags \"-X $VERSION_VAR=$VERSION\")"
    echo "$PROG: targets  : $disp"
    echo "$PROG: output   : $OUT_ROOT"
    if [ "$MODE" = "release" ]; then
        echo "$PROG: clean tree verified at commit $GIT_HEAD"
    fi
    if [ "$DO_TARBALL" -eq 0 ]; then
        echo "$PROG: tarballs : skipped (--skip-tarball); staging directories only"
    fi
    if [ "$DO_CHECKSUMS" -eq 0 ]; then
        echo "$PROG: checksums: skipped (--skip-checksums)"
    fi
    echo

    # Writes start here; everything above was read-only, and the
    # collision preflight proved every path below absent (or refused
    # the run). Nothing here deletes or overwrites: this script
    # contains no rm, and each stage is written exactly once into a
    # path that did not exist when the run started.
    mkdir -p "$OUT_ROOT/staging"

    local t goos goarch name stage built=" "
    for t in $TARGETS_FINAL; do
        if [ "$t" = "local" ]; then
            goos="$HOST_GOOS"
            goarch="$HOST_GOARCH"
        else
            goos="${t%/*}"
            goarch="${t#*/}"
        fi
        name="$BIN_NAME-$VERSION-$goos-$goarch"
        stage="$OUT_ROOT/staging/$name"
        echo "$PROG: target $t -> $name"
        case "$built" in
            *" $name "*)
                echo "$PROG:   target $t resolves to the same pair as an earlier target ($name) — the identical package was just built; skipping the duplicate"
                continue
                ;;
        esac
        built="$built$name "
        if [ -e "$stage" ] || [ -L "$stage" ]; then
            die "internal refusal: '$stage' exists although the preflight proved it absent — something created it during this run; nothing was deleted or overwritten. Inspect it by hand and rerun"
        fi
        mkdir -p "$stage/kit"
        build_binary "$goos" "$goarch" "$stage/$BIN_NAME"
        copy_kit "$stage"
        post_copy_scan "$stage"
        if [ "$DO_CHECKSUMS" -eq 1 ]; then
            write_stage_sums "$stage"
        fi
        STAGES="$STAGES$stage
"
        if [ "$DO_TARBALL" -eq 1 ]; then
            tar -czf "$OUT_ROOT/$name.tar.gz" -C "$OUT_ROOT/staging" "$name"
            TARBALLS="$TARBALLS$OUT_ROOT/$name.tar.gz
"
            echo "$PROG:   tarball : $OUT_ROOT/$name.tar.gz"
        fi
    done

    if [ "$DO_CHECKSUMS" -eq 1 ] && [ "$DO_TARBALL" -eq 1 ] && [ -n "$TARBALLS" ]; then
        write_dist_sums
    fi

    summary
}

main "$@"
