#!/usr/bin/env bash
# stage_visual_explainer.sh — opt-in, read-only staging of the official
# nicobailon/visual-explainer repository at a PINNED commit under dist/,
# for INSPECTION ONLY. Nothing upstream is installed, built, or run.
#
# Pin (the hard guarantee):
#   commit 147ecdc8c5a096f1ddd6319db8be9ee7f6ee9821
#   annotated tag v0.16.0, verified to resolve to that commit when the
#   tag is present in the clone (a mismatch is fatal)
# Upstream: https://github.com/nicobailon/visual-explainer
# Destination (fixed, unique, gitignored — see .gitignore lines 16-18):
#   dist/visual-explainer-v0.16.0/
#
# This file is SOURCE CODE, not a build hook: no Make target, no Bazel
# rule, and no hook invokes it. It runs in exactly one way: locally,
# when YOU type the command yourself. No agent or automated step ever
# runs it.
#
# What it does, in order:
#   1. Preflight: refuses to run if the destination exists in any form
#      (never overwrites — not even an empty directory or a symlink).
#   2. One git clone of the GitHub remote — the ONLY network access.
#   3. Detached checkout of the exact pinned commit.
#   4. Verifies the staged HEAD equals the full 40-hex pinned SHA.
#   5. Verifies tag v0.16.0 resolves to the pinned commit when the tag
#      is present: a mismatch is fatal, a missing tag is a warning
#      only (the commit pin above is the hard guarantee).
#   6. Verifies these files exist in the staged tree:
#      LICENSE, plugins/visual-explainer/SKILL.md,
#      plugins/visual-explainer/kit/render.mjs,
#      plugins/visual-explainer/kit/vendor/PELE-LICENSE.
#   7. Makes every staged FILE read-only (directories stay writable so
#      the staged tree remains a plain 'rm -rf' to remove later) and
#      prints the path. The staged tree keeps its .git directory, so
#      the pin can be re-verified afterwards with read-only git
#      commands.
#
# Safety contract (enforced below, not just promised):
#   * Writes only under dist/visual-explainer-v0.16.0/. It never copies
#     anything into skills/, never modifies any other repository file,
#     and never touches anything outside the repository.
#   * Never installs, builds, or executes upstream code: no Node, no
#     npm, no browser, no Bazel, no Gazelle, no Make, no tests, no
#     formatters, no linters.
#   * Single network access: one git clone of the GitHub remote; no
#     other host is contacted, no submodules are initialized, and
#     GIT_TERMINAL_PROMPT=0 keeps git from ever prompting.
#   * The only rm in this file is the failure cleanup, and it can only
#     ever delete the destination path THIS RUN created: preflight
#     proved that path did not exist before the run started.
#   * Every expansion is quoted; every git failure is caught and
#     reported with its exit status.
#
# Usage (no chmod needed; works from any cwd — the repo root is
# derived from this script's own location):
#
#   bash scripts/stage_visual_explainer.sh
#
# Remove the staged copy later with:
#
#   rm -rf dist/visual-explainer-v0.16.0
#
# Exit codes:
#   0    staged and verified
#   1    refused for safety, or failed (repository files are never
#        modified; the partial staging directory this run created is
#        removed automatically)

[ -n "${BASH_VERSION:-}" ] || {
    echo "stage_visual_explainer: run me under bash, e.g. bash scripts/stage_visual_explainer.sh" >&2
    exit 1
}
set -Eeuo pipefail

PROG="${0##*/}"

readonly REMOTE_URL="https://github.com/nicobailon/visual-explainer.git"
readonly PINNED_COMMIT="147ecdc8c5a096f1ddd6319db8be9ee7f6ee9821"
readonly PINNED_TAG="v0.16.0"
readonly DEST_NAME="visual-explainer-v0.16.0"

die() {
    echo "$PROG: $*" >&2
    exit 1
}

warn() {
    echo "$PROG: warning: $*" >&2
}

note() {
    echo "$PROG: $*"
}

# Resolve the repository root from this script's own location, so the
# script works from any cwd. Physical paths (pwd -P) so symlinked
# checkout paths cannot smuggle a symlink into the root.
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd -P)"

if [ ! -e "${REPO_ROOT}/.git" ]; then
    die "cannot locate the repository root: ${REPO_ROOT} has no .git; this script must live inside the agent-kit repository"
fi

DIST_DIR="${REPO_ROOT}/dist"
DEST_DIR="${DIST_DIR}/${DEST_NAME}"

# Preflight sanity: no unexpected arguments, the pin must be a full
# lowercase 40-hex SHA, and git must be available — all before anything
# is written anywhere.
[ "$#" -eq 0 ] || die "this script takes no arguments"

case "${PINNED_COMMIT}" in
    *[!0-9a-f]* | "")
        die "internal error: PINNED_COMMIT must be a lowercase hex SHA"
        ;;
esac
[ "${#PINNED_COMMIT}" -eq 40 ] ||
    die "internal error: PINNED_COMMIT must be a full 40-character SHA"

command -v git >/dev/null 2>&1 ||
    die "git is required but was not found in PATH"

# Never overwrite: refuse if the destination exists in any form.
if [ -e "${DEST_DIR}" ] || [ -L "${DEST_DIR}" ]; then
    die "destination already exists, refusing to overwrite: ${DEST_DIR}
To re-stage, remove it first: rm -rf '${DEST_DIR}'"
fi

# Failure cleanup: because preflight proved the destination did not
# exist before this run, the rm below can only ever delete what THIS
# run created. It never touches pre-existing operator data.
STAGED_OK=0
cleanup() {
    if [ "${STAGED_OK}" -eq 0 ] && { [ -e "${DEST_DIR}" ] || [ -L "${DEST_DIR}" ]; }; then
        if rm -rf "${DEST_DIR}"; then
            echo "$PROG: removed the partial staging directory this run had created: ${DEST_DIR}" >&2
        else
            echo "$PROG: warning: could not remove the partial staging directory: ${DEST_DIR}" >&2
        fi
    fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'echo "$PROG: FAILED near line $LINENO — repository files are never modified by this script; only ${DEST_DIR} is written, and the partial copy there is removed automatically" >&2' ERR

# Fetch: a single clone of the GitHub remote — the only network access.
export GIT_TERMINAL_PROMPT=0

note "repository root: ${REPO_ROOT}"
note "cloning ${REMOTE_URL}"
note "destination: ${DEST_DIR}"

mkdir -p "${DIST_DIR}" || die "cannot create ${DIST_DIR}"

git clone "${REMOTE_URL}" "${DEST_DIR}" ||
    die "git clone failed (exit $?); check network access to github.com"

# Detached checkout of the exact pinned commit.
git -C "${DEST_DIR}" checkout --detach "${PINNED_COMMIT}" ||
    die "git checkout of pinned commit ${PINNED_COMMIT} failed (exit $?); the commit may not be reachable from the cloned refs"

# Hard guarantee: the staged HEAD must equal the full pinned SHA.
HEAD_SHA="$(git -C "${DEST_DIR}" rev-parse HEAD)" ||
    die "git rev-parse HEAD failed (exit $?)"
if [ "${HEAD_SHA}" != "${PINNED_COMMIT}" ]; then
    die "staged HEAD is ${HEAD_SHA}, expected the pinned commit ${PINNED_COMMIT}"
fi
note "OK: staged HEAD matches the pinned commit ${PINNED_COMMIT}"

# Corroboration: the annotated tag must resolve to the same commit when
# it is present in the clone.
TAG_REF="refs/tags/${PINNED_TAG}"
if git -C "${DEST_DIR}" rev-parse --verify --quiet "${TAG_REF}^{commit}" >/dev/null 2>&1; then
    TAG_COMMIT="$(git -C "${DEST_DIR}" rev-parse "${TAG_REF}^{commit}")" ||
        die "git rev-parse ${TAG_REF} failed (exit $?)"
    if [ "${TAG_COMMIT}" != "${PINNED_COMMIT}" ]; then
        die "tag ${PINNED_TAG} resolves to ${TAG_COMMIT}, not the pinned commit ${PINNED_COMMIT}"
    fi
    TAG_TYPE="$(git -C "${DEST_DIR}" cat-file -t "${TAG_REF}")" ||
        die "git cat-file -t ${TAG_REF} failed (exit $?)"
    TAG_OBJECT="$(git -C "${DEST_DIR}" rev-parse "${TAG_REF}")" ||
        die "git rev-parse ${TAG_REF} failed (exit $?)"
    if [ "${TAG_TYPE}" = "tag" ]; then
        note "OK: annotated tag object ${TAG_OBJECT} (${PINNED_TAG}) resolves to the pinned commit"
    else
        warn "tag ${PINNED_TAG} is not an annotated tag object (git cat-file -t says '${TAG_TYPE}') but does resolve to the pinned commit"
    fi
else
    warn "tag ${PINNED_TAG} is not present in the clone; tag verification was not feasible, continuing on the commit pin alone"
fi

# Required files must be present in the staged tree.
REQUIRED_FILES=(
    "LICENSE"
    "plugins/visual-explainer/SKILL.md"
    "plugins/visual-explainer/kit/render.mjs"
    "plugins/visual-explainer/kit/vendor/PELE-LICENSE"
)

for rel_path in "${REQUIRED_FILES[@]}"; do
    if [ ! -f "${DEST_DIR}/${rel_path}" ]; then
        die "required file missing from the staged tree: ${DEST_DIR}/${rel_path}"
    fi
    note "OK: present: ${rel_path}"
done

# Read-only for inspection: files become non-writable; directories stay
# writable so removing the staged tree later stays a plain 'rm -rf'.
find "${DEST_DIR}" -type f -exec chmod a-w {} + ||
    die "could not make the staged files read-only (exit $?)"

STAGED_OK=1

echo
note "staged for read-only inspection: ${DEST_DIR}"
note "the pinned source was fetched but NOT installed, NOT built, and NOT executed"
note "dist/ is gitignored (.gitignore lines 16-18), so 'git status' stays clean"
note "inspect, for example: git -C '${DEST_DIR}' show --stat HEAD"
note "remove later with: rm -rf '${DEST_DIR}'"
