#!/bin/sh
# install.sh — the orchestra bootstrap installer.
#
# Suggested one-liner (this file is designed to be piped straight to sh):
#   curl -qfsSL https://raw.githubusercontent.com/jvmazagao/orchestra/main/install.sh | sh
# For the technical trace instead of the quiet default:
#   curl -qfsSL https://raw.githubusercontent.com/jvmazagao/orchestra/main/install.sh | sh -s -- --verbose
#
# What it does, and just as deliberately what it does NOT do:
#   * Resolves the latest stable release of jvmazagao/orchestra WITHOUT
#     JSON: one HTTPS GET on github.com/<repo>/releases/latest with no
#     redirect following, reading the single Location header, which must
#     be exactly the tag URL .../releases/tag/<tag>; the tag must match
#     the charset internal/orchestraupdate/update.go enforces
#     (v then a digit, then [A-Za-z0-9._+-], at most 64 chars).
#   * Downloads the release SHA256SUMS manifest and the platform tarball
#     through a per-hop validated redirect chain: HTTPS only, the exact
#     asset-host allowlist from internal/orchestraupdate/release.go, no
#     credentials, no ports, at most 5 hops, bounded size and time.
#     curl is NEVER given -L; every hop is validated before it is
#     requested, and -q is the FIRST curl argument on every call so a
#     user .curlrc can never inject credentials or unsafe options
#     (proxy environment variables stay honored, as the Go client
#     honors them). Each curl call also runs inside a ulimit -f
#     subshell: a hard on-disk cap on every file it writes (the body
#     AND the -D headers file), because --max-filesize alone is not
#     enforced on chunked responses. The block count is computed for
#     the larger 1024-byte unit convention, so the during-stream cap
#     never exceeds the byte bound on either mainstream shell unit
#     (512- or 1024-byte blocks; conservatively 256 MiB for the
#     tarball where units are 512 bytes — matching the Go updater
#     archive bound — and 512 MiB where units are 1024).
#   * Verifies the tarball digest against the single unambiguous
#     manifest entry, computed by sha256sum (or shasum -a 256) — never
#     `<tool> -c` over untrusted manifest paths.
#   * Extracts EXACTLY ONE archive member — the orchestra binary — via
#     tar -xO (stdout) into a private 0700 mktemp directory. The full
#     archive is never unpacked to disk; the Go updater re-downloads,
#     re-verifies, and strictly re-extracts the whole bundle itself
#     (the duplicate download is accepted by design).
#   * Only then runs <candidate> update </dev/null> — forwarding
#     --verbose only when this script itself was invoked with it —
#     and propagates its exit code. Every global install decision —
#     HOME layout, an unknown existing CLI at ~/.local/bin/orchestra,
#     PATH shadowing, PATH advice — belongs to the Go updater
#     (orchestra update), and is never duplicated here. This script
#     itself never writes anything outside its own temporary
#     directory.
#
# Output: quiet by default — this script itself prints nothing on
# the success path; the updater it hands off to owns the user-facing
# summary and any PATH note. --verbose adds this script's technical
# trace (each bootstrapping, fetch, redirect, digest, and handoff
# step, plus the closing lines) and forwards --verbose to the updater
# for its full detail. Errors are never quieted: every refusal dies
# loudly on stderr with a nonzero exit.
#
# Trust model: integrity is the release own SHA256SUMS over anonymous
# public HTTPS — the same model the Go updater documents; no signature,
# no tokens, no authentication. Requires POSIX sh plus: curl, tar,
# mktemp, awk, grep, wc, tr, chmod, rm, uname, and a sha256 tool
# (sha256sum or shasum). No Go, no git, no jq, no Python, no root.
#
# Known accepted risk: a hostile archive could carry enormous
# non-candidate metadata; the tar listing passes below scan it
# unbounded in time. Nothing is extracted from those entries, and the
# Go updater bounds and re-validates the full bundle separately.
#
# Truncation guard for the piped invocation: the entire executable
# body sits inside ONE main() definition, and the single call
# `main "$@"` is the final source line. A shell must parse the
# complete function — closing brace included — before executing any
# line of it, so a source truncated anywhere before that final call
# cannot begin the install: a cut inside the body is a parse error
# (nonzero exit, nothing run), and the cuts that still parse —
# before main() { opens, or between the closing brace and the call —
# exit 0 with nothing run. Accepted, not detected. This guards
# truncation ONLY: it is not publisher authentication, and the
# suggested curl|sh pipeline has no pipefail — the feeding curl exit
# status is not observable from inside this script, so no claim is
# made that every network error is caught.

main() {
set -eu
umask 077

# ---- fixed identity and bounds -----------------------------------------

# repoOwner/repoName from internal/orchestraupdate/release.go: the only
# repository this installer ever talks to, anonymously.
repo_slug="jvmazagao/orchestra"
github_host="github.com"

# The exact per-hop asset-host allowlist (release.go defaultAssetHosts
# — github.com serves the official asset URLs; redirects land on a
# signed-URL host). Matched by string equality only, never by wildcard.
asset_host_1="github.com"
asset_host_2="objects.githubusercontent.com"
asset_host_3="release-assets.githubusercontent.com"

# Redirects: at most 5 hops, validated per hop (release.go maxRedirects).
max_redirects=5

# Byte bounds per response body and seconds per request: generous but
# finite. The sums bound mirrors the Go updater; the tarball bound is
# deliberately looser than the Go 256MiB bound — the Go updater
# re-downloads with its own tighter bounds anyway.
sums_max_bytes=1048576           # 1 MiB   release checksums manifest
tar_max_bytes=536870912         # 512 MiB platform tarball
page_max_bytes=2097152          # 2 MiB   latest-release response body
latest_max_secs=30              # metadata request (Go apiTimeout)
download_max_secs=300           # asset downloads (Go downloadTimeout)
connect_max_secs=15

# Extraction caps: ulimit -f bounds the member write at a bounded
# file-size limit whose platform block units vary (512- or 1024-byte
# blocks per ulimit unit: 64-128 MiB at the block count below). The
# deterministic bound is the size check after extraction: the final
# candidate is at most 128 MiB on every platform. The real orchestra
# binary is far smaller than any of these.
extract_fsize_blocks=131072
cand_max_bytes=134217728

# The release tag charset internal/orchestraupdate/update.go enforces
# (tagPattern): v, a digit, then only letters digits . _ - +, and at
# most 64 characters in total.
tag_pattern='^v[0-9][A-Za-z0-9._+-]{0,62}$'

die() {
    printf 'install.sh: %s\n' "$*" >&2
    exit 1
}

# log LINE: the installer's technical progress trace, printed only
# under --verbose. The quiet default prints nothing at all from this
# script on the success path — the updater owns the user-facing
# summary; curl is already silent, and every integrity or network
# failure still dies loudly through die() on stderr.
log() {
    [ "$verbose" -eq 1 ] || return 0
    printf 'install.sh: %s\n' "$*"
}

# ---- private temporary directory ---------------------------------------
# Everything this script ever writes lives under tmp_dir (mktemp -d:
# exclusive, 0700); it is removed on every exit path, including
# signals. No file under HOME or any global location is ever written
# by this script; the Go updater owns all final writes.

tmp_dir=
cleanup() {
    [ -z "$tmp_dir" ] || rm -rf -- "$tmp_dir" 2>/dev/null || :
    return 0
}
trap 'cleanup' EXIT
trap 'cleanup; exit 1' HUP INT TERM

# ---- preflight (all read-only, all before any network) ----------------

# The one accepted argument is --verbose; anything else refuses
# before any network request. Quiet by default: the technical trace
# (each fetch, redirect, and digest step) prints only under --verbose,
# curl is already silent, and every failure still dies loudly on
# stderr.
verbose=0
for _arg in "$@"; do
    case $_arg in
        --verbose) verbose=1 ;;
        *) die "this installer takes no arguments except --verbose (got $_arg); pipe it to sh as shown in the header comment of the file" ;;
    esac
done

[ -n "${HOME:-}" ] ||
    die "HOME is not set; the orchestra updater manages only ~/opt and ~/.local/bin under HOME"
case $HOME in
    /*) ;;
    *) die "HOME ($HOME) is not an absolute path — refusing" ;;
esac
[ "$HOME" != "/" ] ||
    die "refusing a HOME of / — the updater manages <HOME>/opt and <HOME>/.local/bin; run from a real user account"

for _tool in curl tar mktemp awk grep wc tr chmod rm uname; do
    command -v "$_tool" >/dev/null 2>&1 ||
        die "required tool $_tool was not found on PATH"
done

# sha256sum preferred, else shasum -a 256 (same digest line format).
if command -v sha256sum >/dev/null 2>&1; then
    sha_tool=sha256sum
elif command -v shasum >/dev/null 2>&1; then
    sha_tool=shasum
else
    die "no sha256 tool found: need sha256sum or shasum (shasum -a 256)"
fi

# Platform: uname only, mapped to the closed release set the Go updater
# supports (darwin/amd64, darwin/arm64, linux/amd64, linux/arm64).
# Anything else refuses BEFORE any network request.
os_name=$(uname -s) || die "uname -s failed"
case $os_name in
    Darwin) goos=darwin ;;
    Linux)  goos=linux ;;
    *) die "unsupported operating system ($os_name): the published releases cover macOS (Darwin) and Linux only" ;;
esac
cpu_name=$(uname -m) || die "uname -m failed"
case $cpu_name in
    arm64|aarch64) goarch=arm64 ;;
    amd64|x86_64)  goarch=amd64 ;;
    *) die "unsupported CPU architecture ($cpu_name): the published releases cover amd64/x86_64 and arm64/aarch64 only" ;;
esac

# A writable absolute TMPDIR (or /tmp) for the private staging dir.
tmp_base=${TMPDIR:-/tmp}
case $tmp_base in
    /*) ;;
    *) die "TMPDIR ($tmp_base) is not an absolute path — refusing" ;;
esac
tmp_dir=$(mktemp -d "$tmp_base/orchestra-install.XXXXXXXX") ||
    die "mktemp failed under $tmp_base — set TMPDIR to a writable absolute path and rerun"
[ -n "$tmp_dir" ] && [ -d "$tmp_dir" ] ||
    die "mktemp returned an unusable directory — refusing"

log "bootstrapping orchestra for $goos/$goarch"

# ---- HTTP helpers -------------------------------------------------------
# One request, never curl -L: headers to tmp_dir/headers, body to a
# bounded file, the numeric status via -w. -q FIRST so .curlrc is
# ignored; -f fails on HTTP >= 400; --max-filesize and --max-time bound
# every response; the environment proxy configuration stays honored.
# No Authorization header, no token, no netrc option is ever passed.
#
# THREE layers bound what reaches the disk, in order: curl
# --max-filesize (enforced only when the size is known ahead — chunked
# responses can bypass it), a hard ulimit -f cap around the curl call
# below (RLIMIT_FSIZE is per process, so it caps EVERY file curl
# writes: the -o body and the -D headers file alike — during the
# stream, not after), and the wc size checks the callers run once a
# download completes. The ulimit block count is computed for the larger
# 1024-byte unit convention, ceil(max/1024) blocks, so the during-
# stream cap never exceeds the byte bound on either mainstream shell
# unit convention: exactly max bytes where ulimit -f counts 1024-byte
# blocks, half that (stricter) where it counts 512-byte blocks. For
# the tarball bound that is a conservative 256 MiB on 512-byte-unit
# shells — matching the Go updater own archive bound — and 512 MiB on
# 1024-byte-unit shells.
http_fetch() {
    _hf_url=$1
    _hf_dest=$2
    _hf_max=$3
    _hf_secs=$4
    _hf_blocks=$(( (_hf_max + 1023) / 1024 ))
    http_code=$( ( ulimit -f "$_hf_blocks" && exec curl -q -fsS \
        --connect-timeout "$connect_max_secs" \
        --max-time "$_hf_secs" \
        --max-filesize "$_hf_max" \
        -D "$tmp_dir/headers" \
        -o "$_hf_dest" \
        -w '%{http_code}' \
        "$_hf_url" ) ) || {
        _hf_rc=$?
        case $_hf_rc in
            22) die "the request for $_hf_url returned an HTTP error status — no release or asset is published at that URL; inspect https://github.com/$repo_slug/releases by hand" ;;
            *)  die "the HTTPS request for $_hf_url failed (curl exit $_hf_rc: network, TLS, timeout, or the on-disk size cap was hit; this installer is anonymous public HTTPS only)" ;;
        esac
    }
}

# Prints the value of the single Location header from tmp_dir/headers
# (header name matched case-insensitively, CR stripped, optional
# whitespace trimmed). Zero or multiple Location headers print nothing,
# which every caller treats as a refusal.
redirect_location() {
    awk '
        { sub(/\r$/, "") }
        tolower($1) == "location:" {
            n++
            v = substr($0, index($0, ":") + 1)
            sub(/^[ \t]+/, "", v)
            sub(/[ \t]+$/, "", v)
        }
        END { if (n == 1) print v }
    ' "$tmp_dir/headers"
}

# Exact, case-insensitive host allowlist membership (DNS names compare
# case-insensitively; no wildcards, no suffix matches).
host_allowed() {
    _ha_h=$(printf '%s' "$1" | tr '[:upper:]' '[:lower:]')
    [ "$_ha_h" = "$asset_host_1" ] && return 0
    [ "$_ha_h" = "$asset_host_2" ] && return 0
    [ "$_ha_h" = "$asset_host_3" ] && return 0
    return 1
}

# normalize_redirect LOCATION CURRENT_URL -> prints the next URL, or
# refuses. Absolute targets must be https, credential-free, port-free,
# on an allowlisted host. Relative targets must start with exactly one
# slash (never //, which smuggles a different host) and stay on the
# current hop already-validated host.
normalize_redirect() {
    _nr_loc=$1
    _nr_cur=$2
    case $_nr_loc in
        https://*)
            _nr_new=${_nr_loc#https://}
            ;;
        /*)
            case $_nr_loc in
                //*) die "refusing a protocol-relative redirect target ($_nr_loc) — it names another host" ;;
            esac
            _nr_host=${_nr_cur#https://}
            _nr_host=${_nr_host%%/*}
            _nr_new="${_nr_host}${_nr_loc}"
            ;;
        *)
            die "refusing a redirect to $_nr_loc — only absolute HTTPS URLs and same-host relative paths are followed"
            ;;
    esac
    _nr_auth=${_nr_new%%/*}
    _nr_path=${_nr_new#"$_nr_auth"}
    case $_nr_auth in
        *@*) die "refusing a redirect that carries credentials ($_nr_loc)" ;;
        *:*) die "refusing a redirect with an explicit port ($_nr_loc)" ;;
    esac
    case $_nr_path in
        /*) ;;
        *)  die "refusing a redirect without a path ($_nr_loc)" ;;
    esac
    host_allowed "$_nr_auth" ||
        die "refusing a redirect to the non-allowlisted host $_nr_auth — only github.com and the GitHub release-asset hosts are ever contacted"
    printf 'https://%s\n' "$_nr_new"
}

# fetch_asset URL DEST MAX_BYTES: GETs one release asset, following at
# most max_redirects validated hops (never curl -L) and requiring a
# final 200 with a non-empty body; intermediate bodies are overwritten
# by the next hop.
fetch_asset() {
    _fa_url=$1
    _fa_dest=$2
    _fa_max=$3
    _fa_hops=0
    while :; do
        http_fetch "$_fa_url" "$_fa_dest" "$_fa_max" "$download_max_secs"
        case $http_code in
            200)
                [ -s "$_fa_dest" ] ||
                    die "the download of ${_fa_dest##*/} returned an empty body — refusing"
                return 0
                ;;
            301|302|303|307|308)
                _fa_hops=$((_fa_hops + 1))
                [ "$_fa_hops" -le "$max_redirects" ] ||
                    die "more than $max_redirects redirects while downloading ${_fa_dest##*/} — refusing to follow further"
                _fa_loc=$(redirect_location)
                [ -n "$_fa_loc" ] ||
                    die "a redirect (HTTP $http_code) without exactly one Location header — refusing"
                _fa_url=$(normalize_redirect "$_fa_loc" "$_fa_url")
                log "following redirect $_fa_url"
                ;;
            *)
                die "unexpected HTTP status $http_code downloading ${_fa_dest##*/} — refusing"
                ;;
        esac
    done
}

# ---- latest stable release ----------------------------------------------
# github.com/<repo>/releases/latest redirects to the newest non-draft,
# non-prerelease release (the same stable-only choice the Go updater
# enforces). The redirect Location is accepted ONLY in the exact tag-URL
# form; the tag page itself is never fetched.

latest_url="https://$github_host/$repo_slug/releases/latest"
http_fetch "$latest_url" "$tmp_dir/latest_body" "$page_max_bytes" "$latest_max_secs"
case $http_code in
    301|302|303|307|308) ;;
    200) die "https://github.com/$repo_slug/releases/latest answered HTTP 200 instead of a release-tag redirect — no latest release could be resolved; inspect https://github.com/$repo_slug/releases by hand" ;;
    *)   die "unexpected HTTP status $http_code resolving the latest release — refusing" ;;
esac
loc=$(redirect_location)
[ -n "$loc" ] ||
    die "the latest-release redirect (HTTP $http_code) does not carry exactly one Location header — refusing"

tag_abs_prefix="https://$github_host/$repo_slug/releases/tag/"
tag_rel_prefix="/$repo_slug/releases/tag/"
case $loc in
    "$tag_abs_prefix"*) tag=${loc#"$tag_abs_prefix"} ;;
    "$tag_rel_prefix"*) tag=${loc#"$tag_rel_prefix"} ;;
    *) die "the latest-release redirect points at $loc, which is not the release-tag URL https://$github_host/$repo_slug/releases/tag/<tag> — refusing" ;;
esac
case $tag in
    */*) die "the resolved release tag ($tag) contains a slash — refusing" ;;
esac
printf '%s\n' "$tag" | grep -Eq "$tag_pattern" ||
    die "the resolved release tag ($tag) is not a valid orchestra release tag — expected v1.2.3 style (v, a digit, then only letters digits . _ - +, at most 64 characters) — refusing"

log "latest stable release: $tag"

# ---- fixed asset names (exactly what scripts/package_orchestra.sh writes)
bundle_base="orchestra-$tag-$goos-$goarch"
tarball_name="$bundle_base.tar.gz"
sums_name="orchestra-$tag-SHA256SUMS"
member_name="$bundle_base/orchestra"
download_base="https://$github_host/$repo_slug/releases/download/$tag/"

# ---- checksums manifest --------------------------------------------------
# Downloaded first and parsed strictly: the <64 lowercase hex>  <name>
# format the packaging script writes and the Go parseSums accepts — no
# empty file, no empty or short lines, exactly two spaces, no
# surrounding whitespace, no duplicate names, and every name in this
# release tarball family orchestra-<tag>-<platform>.tar.gz with a
# [A-Za-z0-9._+-] platform — and exactly one entry naming our tarball.
# Byte-length checks run on ASCII input (the family charset rejects
# anything multibyte anyway); a NUL byte breaks an awk line in practice
# and fails closed through the same shape checks.

log "downloading $sums_name"
fetch_asset "$download_base$sums_name" "$tmp_dir/$sums_name" "$sums_max_bytes"

sums_size=$(wc -c < "$tmp_dir/$sums_name" | tr -cd '0-9')
[ -n "$sums_size" ] ||
    die "cannot size the downloaded $sums_name — refusing"
[ "$sums_size" -le "$sums_max_bytes" ] ||
    die "$sums_name is $sums_size bytes, over the $sums_max_bytes-byte bound — refusing"

sums_out=$(awk -v want="$tarball_name" -v tag="$tag" '
    function refuse(msg) {
        if (!bad) { err = msg; bad = 1 }
        exit 1
    }
    {
        if (length($0) < 67)
            refuse("line " NR " is too short to be a <sha256>  <name> entry")
        sum = substr($0, 1, 64)
        if (sum !~ /^[0-9a-f]+$/)
            refuse("line " NR ": the digest is not 64 lowercase hexadecimal characters")
        if (substr($0, 65, 2) != "  ")
            refuse("line " NR ": expected exactly two spaces between the digest and the name")
        name = substr($0, 67)
        if (name == "" || name ~ /^[ \t\r\n]+/ || name ~ /[ \t\r\n]+$/)
            refuse("line " NR ": the name is empty or has surrounding whitespace")
        if (seen[name]++)
            refuse("duplicate entry for " name)
        fam = "orchestra-" tag "-"
        if (index(name, fam) != 1)
            refuse("the entry " name " does not belong to this release tarball family orchestra-" tag "-<platform>.tar.gz")
        mid = substr(name, length(fam) + 1)
        if (length(mid) <= 7)
            refuse("the entry " name " has no platform field")
        if (substr(mid, length(mid) - 6, 7) != ".tar.gz")
            refuse("the entry " name " does not end in .tar.gz")
        plat = substr(mid, 1, length(mid) - 7)
        if (plat !~ /^[A-Za-z0-9._+-]+$/)
            refuse("the entry " name " has an unexpected platform field")
        if (name == want) {
            want_count++
            digest = sum
        }
        entries++
    }
    END {
        if (bad) { print err; exit 1 }
        if (entries == 0) { print "the checksum file is empty - refusing"; exit 1 }
        if (want_count != 1) { print "expected exactly one entry for " want ", found " want_count " - refusing"; exit 1 }
        print digest
    }
' "$tmp_dir/$sums_name") ||
    die "the release checksum manifest was refused: $sums_out"
expected_digest=$sums_out
printf '%s\n' "$expected_digest" | grep -Eq '^[0-9a-f]{64}$' ||
    die "the selected checksum entry did not yield a 64-hex digest — refusing"

# ---- platform tarball -----------------------------------------------------

log "downloading $tarball_name"
fetch_asset "$download_base$tarball_name" "$tmp_dir/$tarball_name" "$tar_max_bytes"

tar_size=$(wc -c < "$tmp_dir/$tarball_name" | tr -cd '0-9')
[ -n "$tar_size" ] ||
    die "cannot size the downloaded $tarball_name — refusing"
[ "$tar_size" -le "$tar_max_bytes" ] ||
    die "$tarball_name is $tar_size bytes, over the $tar_max_bytes-byte bound — refusing"

# Digest comparison against the manifest entry — computed, never
# `<tool> -c`, so no untrusted manifest path is ever opened by the tool.
log "verifying $tarball_name against $sums_name"
if [ "$sha_tool" = sha256sum ]; then
    actual_digest=$(sha256sum "$tmp_dir/$tarball_name" | awk '{print $1}')
else
    actual_digest=$(shasum -a 256 "$tmp_dir/$tarball_name" | awk '{print $1}')
fi
[ -n "$actual_digest" ] ||
    die "the sha256 tool produced no digest — refusing"
printf '%s\n' "$actual_digest" | grep -Eq '^[0-9a-f]{64}$' ||
    die "the sha256 tool returned a malformed digest ($actual_digest) — refusing"
[ "$actual_digest" = "$expected_digest" ] ||
    die "SHA-256 mismatch for $tarball_name: the release manifest says $expected_digest, the downloaded file hashes to $actual_digest — refusing to run it"

# ---- extract ONLY the orchestra member ------------------------------------
# Two listing passes on the downloaded file, then a stdout-only
# extraction to a fixed candidate path. The archive is never unpacked
# to disk: no other member is ever materialized. `--` is supported by
# both GNU tar and bsdtar; the member name is fixed and never
# option-like, so `--` is pure defense in depth.

# Pass 1: the member must be listed exactly once, byte-exact.
tar -tzf "$tmp_dir/$tarball_name" -- "$member_name" > "$tmp_dir/member_list" ||
    die "tar could not list the member $member_name — the tarball is corrupt, truncated, or lacks the binary"
list_lines=$(awk 'END { print NR }' "$tmp_dir/member_list")
[ "$list_lines" = "1" ] ||
    die "the archive lists the member $member_name $list_lines times — exactly one entry is required"
listed=$(awk 'NR == 1 { print; exit }' "$tmp_dir/member_list")
[ "$listed" = "$member_name" ] ||
    die "the archive lists the member as $listed, not exactly $member_name — refusing"

# Pass 2: the single entry must be a regular file. Both GNU tar and
# bsdtar print the mode string first; its first character is the tar
# type (a symlink or hardlink member would print no usable content to
# stdout, so the type is verified BEFORE extraction).
tar -tvzf "$tmp_dir/$tarball_name" -- "$member_name" > "$tmp_dir/member_type" ||
    die "tar could not describe the member $member_name — the tarball is corrupt or truncated"
type_lines=$(awk 'END { print NR }' "$tmp_dir/member_type")
[ "$type_lines" = "1" ] ||
    die "the archive describes the member $member_name $type_lines times — exactly one regular entry is required"
type_char=$(awk 'NR == 1 { print substr($0, 1, 1); exit }' "$tmp_dir/member_type")
[ "$type_char" = "-" ] ||
    die "the archive member $member_name is not a regular file (tar type $type_char) — links, devices, and directories are never executed"

# Extraction: ulimit -f (a builtin of every mainstream sh: dash, ash,
# bash-as-sh, BSD sh) caps the written file at a bounded file-size
# limit whose platform block units vary (512- or 1024-byte blocks:
# 64-128 MiB at the block count below); a member that exceeds it dies
# on SIGXFSZ and the run refuses rather than extracting unbounded. The
# deterministic bound is the size check below: the final candidate is
# at most 128 MiB on every platform. stdout-only -O extraction never
# writes archive paths to the filesystem.
candidate="$tmp_dir/orchestra.candidate"
if ( ulimit -f "$extract_fsize_blocks" && exec tar -xOzf "$tmp_dir/$tarball_name" -- "$member_name" ) > "$candidate"; then
    :
else
    die "extracting $member_name failed (tar exit $?, or the file-size cap was hit) — the tarball is corrupt, oversized, or hostile; refusing"
fi

cand_size=$(wc -c < "$candidate" | tr -cd '0-9')
[ -n "$cand_size" ] ||
    die "cannot size the extracted candidate — refusing"
[ "$cand_size" -gt 0 ] ||
    die "the extracted orchestra member is empty (0 bytes) — refusing"
[ "$cand_size" -le "$cand_max_bytes" ] ||
    die "the extracted candidate is $cand_size bytes, over the $cand_max_bytes-byte bound — refusing"

chmod 700 "$candidate" ||
    die "chmod 700 on the extracted candidate failed — refusing"

# ---- hand the install to the verified updater ------------------------------
# The candidate is NOT on PATH, so it cannot shadow anything; whether
# an orchestra command already exists anywhere (an unknown existing
# CLI, a PATH shadow, a damaged prior bundle) is decided — and refused —
# by the Go updater itself. stdin is /dev/null so a piped
# `curl | sh` never leaks its own script stream into the updater; the
# updater is non-interactive and needs no input. The updater runs with
# its quiet default unless this script was given --verbose, in which
# case exactly that flag is forwarded. The updater re-checks the
# release end to end and performs every global write itself; this
# script never execs the candidate (exec would bypass the cleanup trap),
# and it propagates the updater exit code exactly.

log "checksum verified; running orchestra $tag update (it re-verifies the release itself and performs every global check and write)"
updater_status=0
if [ "$verbose" -eq 1 ]; then
    "$candidate" update --verbose </dev/null || updater_status=$?
else
    "$candidate" update </dev/null || updater_status=$?
fi
if [ "$updater_status" -ne 0 ]; then
    printf 'install.sh: orchestra update exited with status %d — the install did not complete; install.sh itself wrote nothing outside its temporary directory\n' "$updater_status" >&2
    exit "$updater_status"
fi

# No closing line in the quiet default: the updater above already
# printed its own summary and any PATH note, and duplicating them is
# exactly what this script must not do — its last output on a quiet
# success is nothing at all. --verbose keeps the full closing as part
# of its trace.
if [ "$verbose" -eq 1 ]; then
    printf 'install.sh: done. orchestra is installed through the managed layout (a bundle under ~/opt plus the ~/.local/bin/orchestra link; the updater above reports the details).\n'
    printf 'install.sh: start with: orchestra version — and, if ~/.local/bin is missing from your PATH, the updater above printed the export line to add yourself.\n'
fi

}

main "$@"
