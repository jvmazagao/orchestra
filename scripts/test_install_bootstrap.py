#!/usr/bin/env python3
"""Source tests for the bootstrap installer (root install.sh).

Run them yourself (never run by an agent):

    python3 -m unittest discover -s scripts -p test_install_bootstrap.py

Everything here is offline and sandboxed. curl, uname, and the sha256
tool are fakes installed on a private PATH (and tar is faked for the
flag-discipline test); the network is never touched; HOME, TMPDIR, and
the working directory are scratch directories; nothing global is ever
written or read. The candidate "binary" the installer extracts is a
fake updater script that records its argv, its own path, whether its
stdin was /dev/null, and exits with a controlled status.

The suite also asserts textual invariants of install.sh itself: the
tag charset mirroring internal/orchestraupdate/update.go, the exact
asset-host allowlist from internal/orchestraupdate/release.go, no
eval/sudo, never curl -L, never `<sha tool> -c` over untrusted manifest
names, a ulimit -f subshell around every curl call (chunked responses
can bypass --max-filesize; the block count is computed for the larger
1024-byte unit convention so the during-stream cap never exceeds the
byte bound on either mainstream shell), the whole executable body
wrapped in one main() whose single call is the final source line —
a piped source truncated before that call cannot begin the install,
and truncated sources are run through a real sh to prove it —
stdout-only extraction (-O), stdin closed for the updater call, and
the two-space manifest format.

Python 3.8+, standard library only. No test in this file has been
executed by any agent; passing is the operator's to establish.
"""

import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path
from urllib.parse import urlsplit

REPO_ROOT = Path(__file__).resolve().parents[1]
INSTALL_SH = REPO_ROOT / "install.sh"

IS_UNIX = os.name == "posix"

ALL_PLATFORMS = (
    ("darwin", "amd64"),
    ("darwin", "arm64"),
    ("linux", "amd64"),
    ("linux", "arm64"),
)

# ---------------------------------------------------------------------------
# Fake tools (written into a private bin dir with mode 0755)
# ---------------------------------------------------------------------------

# Fake curl: answers from a JSON scenario keyed by exact URL. Records
# every invocation (argv, url, code, and any protocol violations such
# as a missing leading -q or a forbidden -L) to FAKE_CURL_LOG. A URL
# absent from the scenario exits 22 like `curl -f` on an HTTP error.
CURL_PY = r"""#!/usr/bin/env python3
import json, os, sys

argv = sys.argv[1:]
violations = []
if not argv or argv[0] != "-q":
    violations.append("first curl argument is not -q")
for bad_flag in ("-L", "--location"):
    if bad_flag in argv:
        violations.append("curl was invoked with " + bad_flag)
for tok in argv:
    if tok.startswith("-H") or tok == "--header":
        violations.append("curl was invoked with an explicit header")
    if "Authorization" in tok or "token" in tok.lower():
        violations.append("curl was invoked with an auth-looking argument")

VALUED = {
    "-D": "headers",
    "-o": "body",
    "-w": "writeout",
    "--max-time": "max_time",
    "--max-filesize": "max_filesize",
    "--connect-timeout": "connect_timeout",
}
opts = {}
url = None
i = 0
while i < len(argv):
    a = argv[i]
    if a in VALUED:
        i += 1
        if i < len(argv):
            opts[VALUED[a]] = argv[i]
    elif a.startswith("https://") and url is None:
        url = a
    i += 1

log_path = os.environ.get("FAKE_CURL_LOG", "")
entry = {"argv": argv, "url": url, "violations": violations}

def log():
    if log_path:
        with open(log_path, "a") as f:
            f.write(json.dumps(entry) + "\n")

scenario = {}
scenario_path = os.environ.get("FAKE_CURL_SCENARIO")
if scenario_path and os.path.exists(scenario_path):
    with open(scenario_path) as f:
        scenario = json.load(f)

resp = scenario.get("responses", {}).get(url) if url else None
if resp is None:
    entry["result"] = "no-response"
    log()
    sys.stderr.write(scenario.get("missing_stderr", "curl: (22) The requested URL returned error: 404"))
    sys.exit(scenario.get("missing_exit", 22))

code = int(resp.get("code", 200))
entry["code"] = code
lines = ["HTTP/1.1 %d %s\r\n" % (code, resp.get("reason", "status"))]
loc = resp.get("location")
if loc is not None:
    for v in (loc if isinstance(loc, list) else [loc]):
        lines.append("Location: %s\r\n" % v)
for k, v in (resp.get("headers") or {}).items():
    lines.append("%s: %s\r\n" % (k, v))
lines.append("\r\n")
if opts.get("headers"):
    with open(opts["headers"], "w", newline="") as f:
        f.write("".join(lines))
if opts.get("body"):
    with open(opts["body"], "wb") as f:
        if "body_file" in resp:
            with open(resp["body_file"], "rb") as src:
                f.write(src.read())
        else:
            f.write(resp.get("body", "").encode())
if opts.get("writeout"):
    sys.stdout.write(opts["writeout"].replace("%{http_code}", str(code)))
entry["result"] = "ok"
log()
for v in violations:
    sys.stderr.write("fake-curl violation: %s\n" % v)
sys.exit(int(resp.get("exit", 0)))
"""

UNAME_SH = """#!/bin/sh
case "$1" in
  -s) printf '%s\\n' "${FAKE_UNAME_S:?FAKE_UNAME_S unset}" ;;
  -m) printf '%s\\n' "${FAKE_UNAME_M:?FAKE_UNAME_M unset}" ;;
  *) printf 'fake-uname: unsupported flag %s\\n' "$1" >&2; exit 2 ;;
esac
"""

SHA256SUM_SH = """#!/bin/sh
[ "$#" -ge 1 ] || { printf 'fake-sha256sum: need a file\\n' >&2; exit 2; }
log="${FAKE_SHA_LOG:-}"
[ -z "$log" ] || printf 'sha256sum %s\\n' "$*" >> "$log"
printf '%s  %s\\n' "${FAKE_SHA256_HEX:?FAKE_SHA256_HEX unset}" "$1"
"""

SHASUM_SH = """#!/bin/sh
[ "$#" -ge 3 ] || { printf 'fake-shasum: need -a 256 FILE\\n' >&2; exit 2; }
log="${FAKE_SHA_LOG:-}"
[ -z "$log" ] || printf 'shasum %s\\n' "$*" >> "$log"
printf '%s  %s\\n' "${FAKE_SHA256_HEX:?FAKE_SHA256_HEX unset}" "$3"
"""

# Fake tar (flag-discipline test only): logs argv, answers the three
# shapes install.sh is allowed to use (-tzf list, -tvzf type line,
# -xOzf member bytes to stdout) and refuses anything else.
TAR_SH = """#!/bin/sh
log="${FAKE_TAR_LOG:?FAKE_TAR_LOG unset}"
{
  printf 'argv:'
  for a in "$@"; do printf ' <%s>' "$a"; done
  printf '\\n'
} >> "$log"
has_t=0; has_v=0; has_x=0; has_O=0
file=
member=
for a in "$@"; do
  case "$a" in
    -) ;;
    --) ;;
    -*)
      case "$a" in
        -[a-zA-Z]*)
          case "$a" in *t*) has_t=1 ;; esac
          case "$a" in *v*) has_v=1 ;; esac
          case "$a" in *x*) has_x=1 ;; esac
          case "$a" in *O*) has_O=1 ;; esac
          ;;
      esac
      ;;
    *)
      if [ -z "$file" ]; then file="$a"; else member="$a"; fi
      ;;
  esac
done
if [ "$has_x" = 1 ] && [ "$has_O" = 1 ]; then
  cat "${FAKE_TAR_MEMBER_FILE:?FAKE_TAR_MEMBER_FILE unset}"
  exit 0
fi
if [ "$has_t" = 1 ] && [ "$has_v" = 1 ]; then
  printf -- '-rw-r--r--  0 owner group  12345 Jan  1 12:00 %s\\n' "${member:-NO_MEMBER}"
  exit 0
fi
if [ "$has_t" = 1 ]; then
  printf '%s\\n' "${member:-NO_MEMBER}"
  exit 0
fi
printf 'fake-tar: unexpected invocation\\n' >&2
exit 1
"""

# The fake updater "binary": records its argv, its own path, and whether
# stdin was /dev/null (read consumes a line only if real data leaked
# through); optionally prints FAKE_CANDIDATE_STDERR_MSG to stderr and
# exits with FAKE_CANDIDATE_EXIT.
CANDIDATE_SH = """#!/bin/sh
log="${FAKE_CANDIDATE_LOG:?FAKE_CANDIDATE_LOG unset}"
{
  printf 'argv:'
  for a in "$@"; do printf ' <%s>' "$a"; done
  printf '\\n'
  printf 'self: %s\\n' "$0"
  if IFS= read -r cline; then printf 'stdin: data\\n'; else printf 'stdin: null\\n'; fi
} >> "$log"
msg="${FAKE_CANDIDATE_STDERR_MSG:-}"
[ -z "$msg" ] || printf '%s\\n' "$msg" >&2
exit "${FAKE_CANDIDATE_EXIT:-0}"
"""

# ---------------------------------------------------------------------------
# Harness
# ---------------------------------------------------------------------------


def fake_sha_of(name):
    """A stable, well-formed 64-hex filler digest for non-selected lines."""
    return hashlib.sha256(("filler:" + name).encode()).hexdigest()


class InstallBootstrapTests(unittest.TestCase):
    maxDiff = None

    @classmethod
    def setUpClass(cls):
        if not INSTALL_SH.exists():
            raise unittest.SkipTest("%s not found" % INSTALL_SH)
        cls.script_text = INSTALL_SH.read_text(encoding="utf-8")
        m = re.search(r'^repo_slug="([^"]+)"$', cls.script_text, re.M)
        if not m:
            raise AssertionError("install.sh: repo_slug constant not found")
        cls.slug = m.group(1)
        cls.hosts = re.findall(r'^asset_host_[123]="([^"]+)"$', cls.script_text, re.M)
        if sorted(cls.hosts) != sorted(
            ["github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com"]
        ):
            raise AssertionError(
                "install.sh: asset host allowlist does not match release.go: %r" % cls.hosts
            )

    def setUp(self):
        if not IS_UNIX:
            self.skipTest("POSIX sh required")
        self.work = Path(tempfile.mkdtemp(prefix="install-bootstrap-test."))
        self.addCleanup(shutil.rmtree, str(self.work), ignore_errors=True)
        self.home = self.work / "home"
        self.home.mkdir()
        self.tmpdir = self.work / "tmp"
        self.tmpdir.mkdir()
        self.scratch = self.work / "cwd"
        self.scratch.mkdir()
        self.bindir = self.work / "bin"
        self.bindir.mkdir()
        self.scenario_path = self.work / "scenario.json"
        self.curl_log = self.work / "curl.log"
        self.candidate_log = self.work / "candidate.log"
        self.sha_log = self.work / "sha.log"
        self.tar_log = self.work / "tar.log"
        for path in (self.curl_log, self.candidate_log, self.sha_log, self.tar_log):
            path.write_text("", encoding="utf-8")
        self.fake_sha = "0" * 64
        self.tag = "v1.2.3"
        self.os = "darwin"
        self.arch = "arm64"

    # -- plumbing ----------------------------------------------------------

    @staticmethod
    def _write_exec(path, text):
        path.write_text(text, encoding="utf-8")
        path.chmod(0o755)

    def make_bindir(self, tools):
        sources = {
            "curl": CURL_PY,
            "uname": UNAME_SH,
            "sha256sum": SHA256SUM_SH,
            "shasum": SHASUM_SH,
            "tar": TAR_SH,
        }
        for tool in tools:
            self._write_exec(self.bindir / tool, sources[tool])

    def sandbox_bin(self, fakes):
        """A bindir usable as the ONLY PATH entry: fake tools per `fakes`,
        plus symlinks to the real awk/grep/wc/tr/chmod/rm/mktemp/tar (and
        python3 for the python-based fakes). Whatever is neither faked
        nor symlinked is genuinely absent from PATH."""
        self.make_bindir(fakes)
        if "curl" in fakes:
            os.symlink(sys.executable, str(self.bindir / "python3"))
        for tool in ("tar", "mktemp", "awk", "grep", "wc", "tr", "chmod", "rm"):
            src = shutil.which(tool)
            if src and not (self.bindir / tool).exists():
                os.symlink(src, str(self.bindir / tool))

    def latest_url(self):
        return "https://github.com/%s/releases/latest" % self.slug

    def sums_url(self, tag):
        return "https://github.com/%s/releases/download/%s/orchestra-%s-SHA256SUMS" % (
            self.slug, tag, tag,
        )

    def archive_url(self, tag, os_=None, arch=None):
        os_ = os_ or self.os
        arch = arch or self.arch
        return "https://github.com/%s/releases/download/%s/orchestra-%s-%s-%s.tar.gz" % (
            self.slug, tag, tag, os_, arch,
        )

    def member_name(self, tag, os_=None, arch=None):
        os_ = os_ or self.os
        arch = arch or self.arch
        return "orchestra-%s-%s-%s/orchestra" % (tag, os_, arch)

    def write_scenario(self, responses, missing_exit=22):
        self.scenario_path.write_text(
            json.dumps({"responses": responses, "missing_exit": missing_exit}),
            encoding="utf-8",
        )

    @staticmethod
    def add_chain(responses, start_url, hop_locations, final):
        """start_url answers 302 -> hop_locations[0] -> 302 -> ... ->
        the last location serves `final`."""
        url = start_url
        for loc in hop_locations:
            responses[url] = {"code": 302, "location": loc, "body": ""}
            url = loc
        responses[url] = final

    def default_hops(self, tag, os_=None, arch=None):
        os_ = os_ or self.os
        arch = arch or self.arch
        sums_hops = [
            "https://release-assets.githubusercontent.com/5/signed/orchestra-%s-SHA256SUMS" % tag,
            "https://objects.githubusercontent.com/9/deep/orchestra-%s-SHA256SUMS" % tag,
        ]
        arch_hops = [
            "https://release-assets.githubusercontent.com/5/signed/orchestra-%s-%s-%s.tar.gz"
            % (tag, os_, arch),
            "https://objects.githubusercontent.com/9/deep/orchestra-%s-%s-%s.tar.gz"
            % (tag, os_, arch),
        ]
        return sums_hops, arch_hops

    def build_responses(
        self,
        *,
        tag=None,
        os_=None,
        arch=None,
        sums_body,
        archive_path,
        latest_code=302,
        latest_location=None,
        latest_headers=None,
        sums_hops=None,
        archive_hops=None,
    ):
        tag = tag or self.tag
        os_ = os_ or self.os
        arch = arch or self.arch
        if latest_location is None and latest_code in (301, 302, 303, 307, 308):
            latest_location = "https://github.com/%s/releases/tag/%s" % (self.slug, tag)
        responses = {}
        latest = {"code": latest_code, "body": ""}
        if latest_location is not None:
            latest["location"] = latest_location
        if latest_headers:
            latest["headers"] = latest_headers
        responses[self.latest_url()] = latest

        if sums_hops is None or archive_hops is None:
            default_sums, default_arch = self.default_hops(tag, os_, arch)
            sums_hops = default_sums if sums_hops is None else sums_hops
            archive_hops = default_arch if archive_hops is None else archive_hops
        self.add_chain(responses, self.sums_url(tag), sums_hops, {"code": 200, "body": sums_body})
        self.add_chain(
            responses, self.archive_url(tag, os_, arch), archive_hops,
            {"code": 200, "body_file": str(archive_path)},
        )
        return responses

    def manifest(self, tag, os_, arch, digest, raw=None):
        if raw is not None:
            return raw
        selected = "orchestra-%s-%s-%s.tar.gz" % (tag, os_, arch)
        lines = ["%s  %s" % (digest, selected)]
        for o, a in ALL_PLATFORMS:
            name = "orchestra-%s-%s-%s.tar.gz" % (tag, o, a)
            if name != selected:
                lines.append("%s  %s" % (fake_sha_of(name), name))
        return "\n".join(lines) + "\n"

    def make_archive(
        self,
        path,
        tag=None,
        os_=None,
        arch=None,
        *,
        member_type="reg",
        member_content=None,
        member_name=None,
        duplicate_member=False,
        extra_entries=(),
    ):
        tag = tag or self.tag
        os_ = os_ or self.os
        arch = arch or self.arch
        member = member_name or self.member_name(tag, os_, arch)
        member_content = (
            member_content if member_content is not None else CANDIDATE_SH
        ).encode()
        with tarfile.open(str(path), "w:gz") as tf:
            if member_type == "reg":
                ti = tarfile.TarInfo(member)
                ti.size = len(member_content)
                ti.mode = 0o755
                tf.addfile(ti, io.BytesIO(member_content))
                if duplicate_member:
                    ti2 = tarfile.TarInfo(member)
                    ti2.size = len(member_content)
                    ti2.mode = 0o755
                    tf.addfile(ti2, io.BytesIO(member_content))
            elif member_type == "empty":
                ti = tarfile.TarInfo(member)
                ti.size = 0
                ti.mode = 0o755
                tf.addfile(ti, io.BytesIO(b""))
            elif member_type == "sym":
                ti = tarfile.TarInfo(member)
                ti.type = tarfile.SYMTYPE
                ti.linkname = "elsewhere"
                tf.addfile(ti)
            elif member_type == "lnk":
                other = tarfile.TarInfo("target-file")
                other.size = 3
                other.mode = 0o644
                tf.addfile(other, io.BytesIO(b"xyz"))
                ti = tarfile.TarInfo(member)
                ti.type = tarfile.LNKTYPE
                ti.linkname = "target-file"
                tf.addfile(ti)
            elif member_type == "dir":
                ti = tarfile.TarInfo(member)
                ti.type = tarfile.DIRTYPE
                tf.addfile(ti)
            elif member_type == "missing":
                pass
            else:
                raise AssertionError("unknown member_type %r" % member_type)
            for kind, name, content in extra_entries:
                if kind == "reg":
                    ti = tarfile.TarInfo(name)
                    ti.size = len(content.encode())
                    ti.mode = 0o644
                    tf.addfile(ti, io.BytesIO(content.encode()))
                elif kind == "dir":
                    tf.addfile(tarfile.TarInfo(name + "/"))

    @staticmethod
    def digest_of(path):
        return hashlib.sha256(Path(path).read_bytes()).hexdigest()

    # -- running -----------------------------------------------------------

    def run_install(
        self,
        *,
        env_extra=None,
        tools=("curl", "uname", "sha256sum"),
        args=(),
        fake_tar=False,
        fake_sha=None,
        uname_s="Darwin",
        uname_m="arm64",
        candidate_exit=0,
        candidate_stderr=None,
        path_only=False,
        stdin_bytes=b"PIPE-REMAINDER-SENTINEL\nsecond line\n",
    ):
        self.make_bindir(tools)
        env = os.environ.copy()
        if path_only:
            env["PATH"] = str(self.bindir)
        else:
            env["PATH"] = str(self.bindir) + os.pathsep + os.environ.get("PATH", "")
        env["HOME"] = str(self.home)
        env["TMPDIR"] = str(self.tmpdir)
        env["FAKE_CURL_SCENARIO"] = str(self.scenario_path)
        env["FAKE_CURL_LOG"] = str(self.curl_log)
        env["FAKE_CANDIDATE_LOG"] = str(self.candidate_log)
        env["FAKE_CANDIDATE_EXIT"] = str(candidate_exit)
        if candidate_stderr is not None:
            env["FAKE_CANDIDATE_STDERR_MSG"] = candidate_stderr
        env["FAKE_SHA256_HEX"] = fake_sha or self.fake_sha
        env["FAKE_SHA_LOG"] = str(self.sha_log)
        env["FAKE_UNAME_S"] = uname_s
        env["FAKE_UNAME_M"] = uname_m
        env["FAKE_TAR_LOG"] = str(self.tar_log)
        if fake_tar:
            member_file = self.work / "fake-member.txt"
            member_file.write_text(CANDIDATE_SH, encoding="utf-8")
            env["FAKE_TAR_MEMBER_FILE"] = str(member_file)
        env.update(env_extra or {})
        return subprocess.run(
            ["/bin/sh", str(INSTALL_SH)] + list(args),
            input=stdin_bytes,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            cwd=str(self.scratch),
            env=env,
            timeout=180,
        )

    def run_happy(
        self,
        *,
        tag=None,
        os_=None,
        arch=None,
        uname_s="Darwin",
        uname_m="arm64",
        tools=("curl", "uname", "sha256sum"),
        candidate_exit=0,
        candidate_stderr=None,
        manifest_raw=None,
        archive_mutations=None,
        env_extra=None,
        args=(),
    ):
        tag = tag or self.tag
        os_ = os_ or self.os
        arch = arch or self.arch
        archive = self.work / ("archive-%s-%s-%s.tar.gz" % (tag, os_, arch))
        self.make_archive(archive, tag, os_, arch, **(archive_mutations or {}))
        digest = self.digest_of(archive)
        manifest = self.manifest(tag, os_, arch, digest, raw=manifest_raw)
        responses = self.build_responses(
            tag=tag, os_=os_, arch=arch, sums_body=manifest, archive_path=archive
        )
        self.write_scenario(responses)
        return self.run_install(
            tools=tools,
            uname_s=uname_s,
            uname_m=uname_m,
            fake_sha=digest,
            candidate_exit=candidate_exit,
            candidate_stderr=candidate_stderr,
            env_extra=env_extra,
            args=args,
        )

    # -- log readers -------------------------------------------------------

    def curl_entries(self, path=None):
        log = Path(path) if path is not None else self.curl_log
        return [json.loads(line) for line in log.read_text().splitlines() if line]

    def candidate_entries(self):
        entries = []
        block = {}
        for line in self.candidate_log.read_text().splitlines():
            if line.startswith("argv:"):
                block = {"argv": re.findall(r"<([^>]*)>", line)}
                entries.append(block)
            elif line.startswith("self: ") and "self" not in block:
                block["self"] = line[len("self: "):]
            elif line.startswith("stdin: ") and "stdin" not in block:
                block["stdin"] = line[len("stdin: "):]
        return entries

    def tar_argv_lines(self):
        out = []
        for line in self.tar_log.read_text().splitlines():
            if line.startswith("argv:"):
                out.append(re.findall(r"<([^>]*)>", line))
        return out

    @staticmethod
    def snapshot(root):
        root = Path(root)
        return sorted(str(p.relative_to(root)) for p in root.rglob("*"))

    def assert_no_leftovers(self):
        leftovers = [
            p.name for p in self.tmpdir.iterdir() if p.name.startswith("orchestra-install.")
        ]
        self.assertEqual(leftovers, [], "temp dirs not cleaned: %r" % leftovers)


# ---------------------------------------------------------------------------
# Textual invariants of install.sh (source-level)
# ---------------------------------------------------------------------------


class ScriptTextInvariants(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not INSTALL_SH.exists():
            raise unittest.SkipTest("%s not found" % INSTALL_SH)
        cls.text = INSTALL_SH.read_text(encoding="utf-8")
        # code lines only: comments are prose and may mention the banned
        # constructs while explaining they are never used.
        cls.code_lines = [
            ln for ln in cls.text.splitlines() if not ln.lstrip().startswith("#")
        ]

    def test_posix_core(self):
        self.assertIn("set -eu", self.text)
        self.assertIn("umask 077", self.text)
        self.assertIn("mktemp -d", self.text)
        self.assertIn("trap 'cleanup' EXIT", self.text)

    def test_tag_charset_mirrors_go_updater(self):
        self.assertIn("^v[0-9][A-Za-z0-9._+-]{0,62}$", self.text)
        self.assertIn("at most 64 characters", self.text)

    def test_host_allowlist_mirrors_release_go(self):
        for host in (
            "github.com",
            "objects.githubusercontent.com",
            "release-assets.githubusercontent.com",
        ):
            self.assertIn('"%s"' % host, self.code_lines_text())

    def code_lines_text(self):
        return "\n".join(self.code_lines)

    def test_no_dangerous_constructs_in_code(self):
        code = self.code_lines_text()
        for banned in ("eval ", "sudo ", "wget ", "git ", "jq ", "python"):
            self.assertNotIn(banned, code, "banned construct: %r" % banned)

    def test_curl_never_follows_and_ignores_curlrc(self):
        for ln in self.code_lines:
            if "curl" in ln:
                self.assertNotIn("-L", ln, ln)
                self.assertNotIn("--location", ln, ln)
        self.assertIn("curl -q -fsS", self.code_lines_text())
        self.assertNotIn("Authorization", self.code_lines_text())
        for token_env in ("GITHUB_TOKEN", "GH_TOKEN"):
            self.assertNotIn(token_env, self.code_lines_text())

    def test_never_check_mode_over_untrusted_names(self):
        for ln in self.code_lines:
            if "sha256sum" in ln or "shasum" in ln:
                self.assertNotIn(" -c", ln, ln)
                self.assertNotIn(" --check", ln, ln)

    def test_extraction_is_stdout_only(self):
        code = self.code_lines_text()
        self.assertIn("tar -xOzf", code)
        self.assertNotIn("-xzf ", code)
        self.assertNotIn("--extract", code)
        self.assertIn("ulimit -f ", code)

    def test_http_fetch_caps_disk_writes_around_curl(self):
        # curl --max-filesize is not enforced on chunked responses, and
        # the wc size checks run only after a completed download, so
        # the curl call itself must sit inside a ulimit -f subshell: a
        # hard on-disk cap during the stream on every file curl writes
        # (the -o body and the -D headers file alike). The block count
        # is computed for the larger 1024-byte unit convention,
        # ceil(max/1024), so the cap never exceeds the byte bound on
        # either mainstream unit convention (exactly max bytes on
        # 1024-byte units, stricter on 512-byte units). Source
        # invariant only: the fake curl cannot raise real limits, so
        # no behavioral test exercises the cap itself.
        code = self.code_lines_text()
        self.assertIn("_hf_blocks=$(( (_hf_max + 1023) / 1024 ))", code)
        self.assertIn(
            'http_code=$( ( ulimit -f "$_hf_blocks" && exec curl -q -fsS', self.text
        )
        # conservative wording only: bounded limits with varying block
        # units and a deterministic final size check, never a fixed
        # 64MiB promise
        self.assertIn("block units vary", self.text)
        self.assertNotIn("64MiB", self.text)

    def test_body_wrapped_in_single_main(self):
        # The piped curl|sh invocation streams the source into sh,
        # which parses as it reads: without a wrapper, a truncated
        # response could execute the partial prefix and even exit 0
        # before the updater ever ran. With the whole body inside one
        # main() and a single final call, sh cannot execute any body
        # line until the entire function parses — a truncated source
        # either fails to parse (nonzero, nothing run) or, for the
        # cuts that still parse, never calls main (exit 0, nothing
        # run). Truncation protection only: not publisher
        # authentication, and the outer pipeline has no pipefail, so
        # the feeding curl status is not observable from inside the
        # script either.
        nonblank = [ln for ln in self.code_lines if ln.strip()]
        self.assertEqual(nonblank[-1], 'main "$@"')
        self.assertEqual(nonblank[-2], "}")
        self.assertEqual(nonblank.count("main() {"), 1)
        self.assertEqual(nonblank.count('main "$@"'), 1)
        opening = nonblank.index("main() {")
        self.assertEqual(
            nonblank[:opening], [],
            "executable lines outside main() before its opening",
        )
        self.assertLess(opening, nonblank.index("set -eu"))

    def test_updater_call_stdin_closed_and_never_exec(self):
        self.assertIn('"$candidate" update </dev/null', self.text)
        self.assertNotIn('exec "$candidate"', self.text)

    def test_member_and_asset_names_match_packaging(self):
        self.assertIn('sums_name="orchestra-$tag-SHA256SUMS"', self.text)
        self.assertIn('tarball_name="$bundle_base.tar.gz"', self.text)
        self.assertIn('member_name="$bundle_base/orchestra"', self.text)


# ---------------------------------------------------------------------------
# Behavioral tests
# ---------------------------------------------------------------------------


class BootstrapFlow(InstallBootstrapTests):
    def test_happy_path_darwin_arm64_real_tar(self):
        proc = self.run_happy()
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        # Quiet default: install.sh itself prints nothing on the
        # success path and the silent fake candidate adds no output,
        # so stdout must be exactly empty.
        self.assertEqual(proc.stdout, b"")

        cand = self.candidate_entries()
        self.assertEqual(len(cand), 1, "candidate must run exactly once")
        self.assertEqual(cand[0]["argv"], ["update"])
        self.assertEqual(cand[0]["stdin"], "null")
        self.assertTrue(cand[0]["self"].startswith(str(self.tmpdir)))
        self.assertIn("orchestra-install.", cand[0]["self"])

        curl = self.curl_entries()
        self.assertTrue(curl)
        urls = [e["url"] for e in curl]
        self.assertEqual(urls[0], self.latest_url())
        self.assertIn(self.sums_url(self.tag), urls)
        self.assertIn(self.archive_url(self.tag), urls)
        for e in curl:
            self.assertEqual(e["violations"], [], "curl discipline violated: %r" % (e,))
            self.assertEqual(e["argv"][0], "-q")
            self.assertNotIn("-L", e["argv"])
            self.assertIn("-fsS", e["argv"])
            self.assertIn("--max-filesize", e["argv"])
            self.assertIn("--max-time", e["argv"])
            self.assertIn("-D", e["argv"])
            self.assertIn("-o", e["argv"])
            self.assertIn("-w", e["argv"])
            self.assertIn(urlsplit(e["url"]).hostname, self.hosts)
        # both assets rode the two validated hops: 7 requests in total
        self.assertEqual(len(curl), 7)
        # the real digest was computed and compared
        self.assertIn("sha256sum", self.sha_log.read_text())
        # no global writes anywhere, and temp cleaned
        self.assertEqual(self.snapshot(self.home), [])
        self.assertEqual(self.snapshot(self.scratch), [])
        self.assert_no_leftovers()

    def test_verbose_trace_and_flag_forwarding(self):
        # --verbose is the one accepted argument: it turns on this
        # script's technical trace (the platform line, the download
        # steps, the closing status; the fake candidate never prints,
        # so stdout is install.sh alone) and exactly that flag is
        # forwarded to the updater.
        proc = self.run_happy(args=("--verbose",))
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        out = proc.stdout.decode()
        self.assertIn("darwin/arm64", out)
        self.assertIn("downloading orchestra-%s-SHA256SUMS" % self.tag, out)
        self.assertIn("done", out)
        cand = self.candidate_entries()
        self.assertEqual(cand[0]["argv"], ["update", "--verbose"])

    def test_platform_matrix(self):
        cases = [
            ("Darwin", "arm64", "darwin", "arm64"),
            ("Darwin", "aarch64", "darwin", "arm64"),
            ("Darwin", "x86_64", "darwin", "amd64"),
            ("Linux", "x86_64", "linux", "amd64"),
            ("Linux", "amd64", "linux", "amd64"),
            ("Linux", "arm64", "linux", "arm64"),
        ]
        for uname_s, uname_m, os_, arch in cases:
            with self.subTest(uname=(uname_s, uname_m)):
                proc = self.run_happy(os_=os_, arch=arch, uname_s=uname_s, uname_m=uname_m)
                self.assertEqual(proc.returncode, 0, proc.stderr.decode())
                urls = [e["url"] for e in self.curl_entries()]
                self.assertIn(self.archive_url(self.tag, os_, arch), urls)

    def test_unsupported_os_refuses_before_network(self):
        proc = self.run_happy(uname_s="FreeBSD")
        self.assertNotEqual(proc.returncode, 0)
        err = proc.stderr.decode()
        self.assertIn("unsupported operating system", err)
        self.assertIn("FreeBSD", err)
        self.assertEqual(self.curl_entries(), [])
        self.assertEqual(self.candidate_entries(), [])

    def test_unsupported_arch_refuses_before_network(self):
        proc = self.run_happy(uname_m="riscv64")
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("unsupported CPU architecture", proc.stderr.decode())
        self.assertIn("riscv64", proc.stderr.decode())
        self.assertEqual(self.curl_entries(), [])
        self.assertEqual(self.candidate_entries(), [])

    def test_extra_arguments_refused(self):
        proc = self.run_happy(args=("--whatever",))
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("no arguments", proc.stderr.decode())


class Preflight(InstallBootstrapTests):
    def test_home_unset_refused(self):
        proc = self.run_happy(env_extra={"HOME": ""})
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("HOME", proc.stderr.decode())
        self.assertEqual(self.curl_entries(), [])

    def test_home_relative_refused(self):
        proc = self.run_happy(env_extra={"HOME": "relative/home"})
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("not an absolute path", proc.stderr.decode())
        self.assertEqual(self.curl_entries(), [])

    def test_home_root_refused(self):
        proc = self.run_happy(env_extra={"HOME": "/"})
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("HOME", proc.stderr.decode())
        self.assertEqual(self.curl_entries(), [])

    def test_tmpdir_relative_refused(self):
        proc = self.run_happy(env_extra={"TMPDIR": "relative/tmp"})
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("TMPDIR", proc.stderr.decode())
        self.assertEqual(self.curl_entries(), [])

    def test_missing_curl_refused_before_network(self):
        # bindir is the ONLY PATH entry; curl is simply absent there.
        self.sandbox_bin(fakes=("uname",))
        proc = self.run_install(tools=(), path_only=True)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("curl", proc.stderr.decode())
        self.assertEqual(self.candidate_entries(), [])
        self.assertEqual(self.curl_entries(), [])

    def test_missing_sha_tool_refused_before_network(self):
        # Only PATH entry carries fakes and real-tool symlinks, but no
        # sha256sum and no shasum anywhere reachable.
        self.sandbox_bin(fakes=("curl", "uname"))
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        manifest = self.manifest(self.tag, self.os, self.arch, digest)
        self.write_scenario(
            self.build_responses(sums_body=manifest, archive_path=archive)
        )
        proc = self.run_install(tools=(), path_only=True, fake_sha=digest)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("sha256", proc.stderr.decode())
        self.assertIn("shasum", proc.stderr.decode())
        self.assertEqual(self.curl_entries(), [])


class LatestResolve(InstallBootstrapTests):
    def run_latest_case(self, **build_kwargs):
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        manifest = self.manifest(self.tag, self.os, self.arch, digest)
        responses = self.build_responses(
            sums_body=manifest, archive_path=archive, **build_kwargs
        )
        self.write_scenario(responses)
        return self.run_install(fake_sha=digest)

    def test_200_without_redirect_fails(self):
        proc = self.run_latest_case(latest_code=200)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("200", proc.stderr.decode())
        self.assertEqual(len(self.curl_entries()), 1)
        self.assertEqual(self.candidate_entries(), [])

    def test_404_fails(self):
        self.write_scenario({})
        proc = self.run_install()
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("HTTP error status", proc.stderr.decode())
        self.assertEqual(self.candidate_entries(), [])

    def test_foreign_host_refused(self):
        proc = self.run_latest_case(
            latest_location="https://evil.example.com/%s/releases/tag/v1.2.3" % self.slug
        )
        self.assertNotEqual(proc.returncode, 0)
        err = proc.stderr.decode()
        self.assertIn("not the release-tag URL", err)
        self.assertIn("evil.example.com", err)
        self.assertEqual(len(self.curl_entries()), 1)

    def test_http_scheme_refused(self):
        proc = self.run_latest_case(
            latest_location="http://github.com/%s/releases/tag/v1.2.3" % self.slug
        )
        self.assertNotEqual(proc.returncode, 0)
        err = proc.stderr.decode()
        self.assertIn("not the release-tag URL", err)
        self.assertIn("http://github.com", err)

    def test_credentials_refused(self):
        proc = self.run_latest_case(
            latest_location="https://user:secret@github.com/%s/releases/tag/v1.2.3" % self.slug
        )
        self.assertNotEqual(proc.returncode, 0)
        err = proc.stderr.decode()
        self.assertIn("not the release-tag URL", err)
        self.assertIn("user:secret", err)

    def test_port_refused(self):
        proc = self.run_latest_case(
            latest_location="https://github.com:443/%s/releases/tag/v1.2.3" % self.slug
        )
        self.assertNotEqual(proc.returncode, 0)
        err = proc.stderr.decode()
        self.assertIn("not the release-tag URL", err)
        self.assertIn("github.com:443", err)

    def test_protocol_relative_refused(self):
        proc = self.run_latest_case(
            latest_location="//evil.example.com/%s/releases/tag/v1.2.3" % self.slug
        )
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("not the release-tag URL", proc.stderr.decode())

    def test_wrong_shape_refused(self):
        proc = self.run_latest_case(
            latest_location="https://github.com/%s/releases/download/v1.2.3/x" % self.slug
        )
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("releases/tag", proc.stderr.decode())

    def test_multiple_location_headers_refused(self):
        proc = self.run_latest_case(
            latest_location=[
                "https://github.com/%s/releases/tag/v1.2.3" % self.slug,
                "https://github.com/%s/releases/tag/v9.9.9" % self.slug,
            ]
        )
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("exactly one Location", proc.stderr.decode())

    def test_relative_tag_url_accepted(self):
        tag = "v9.8.7"
        archive = self.work / "archive-relative.tar.gz"
        self.make_archive(archive, tag=tag)
        digest = self.digest_of(archive)
        manifest = self.manifest(tag, self.os, self.arch, digest)
        responses = self.build_responses(
            tag=tag,
            sums_body=manifest,
            archive_path=archive,
            latest_location="/%s/releases/tag/%s" % (self.slug, tag),
        )
        self.write_scenario(responses)
        proc = self.run_install(fake_sha=digest)
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        urls = [e["url"] for e in self.curl_entries()]
        self.assertIn(self.archive_url(tag), urls)
        cand = self.candidate_entries()
        self.assertEqual(cand[0]["argv"], ["update"])

    def test_invalid_tags_refused(self):
        bad_tags = [
            "1.2.3",                # no v
            "v",                    # no digit
            "vx",                   # not a digit
            "v1.2.3/extra",         # slash
            "v1.2.3?x=1",           # query smuggled into the tag
            "v1.2.3%20beta",        # percent-encoding
            "v1.2.3beta release",   # internal whitespace
            "v" + "a" * 70,         # over 64 characters
        ]
        for idx, bad in enumerate(bad_tags):
            with self.subTest(tag=bad):
                # a fresh curl log per case: the shared log appends
                # across runs, and each refusal must be judged on its
                # own requests alone
                case_log = self.work / ("curl-invalid-tag-%d.log" % idx)
                case_log.write_text("", encoding="utf-8")
                archive = self.work / "archive.tar.gz"
                self.make_archive(archive)
                digest = self.digest_of(archive)
                manifest = self.manifest(self.tag, self.os, self.arch, digest)
                responses = self.build_responses(
                    sums_body=manifest,
                    archive_path=archive,
                    latest_location="https://github.com/%s/releases/tag/%s" % (self.slug, bad),
                )
                self.write_scenario(responses)
                proc = self.run_install(
                    fake_sha=digest, env_extra={"FAKE_CURL_LOG": str(case_log)}
                )
                self.assertNotEqual(proc.returncode, 0, bad)
                # refused before any asset download, and nothing ran
                urls = [e["url"] for e in self.curl_entries(case_log)]
                self.assertEqual(urls, [self.latest_url()], bad)
                self.assertEqual(self.candidate_entries(), [])


class AssetRedirects(InstallBootstrapTests):
    def run_with_hops(self, sums_hops, archive_hops=None):
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        manifest = self.manifest(self.tag, self.os, self.arch, digest)
        responses = self.build_responses(
            sums_body=manifest,
            archive_path=archive,
            sums_hops=sums_hops,
            archive_hops=archive_hops if archive_hops is not None else sums_hops,
        )
        self.write_scenario(responses)
        return self.run_install(fake_sha=digest)

    def test_foreign_host_mid_chain_refused(self):
        proc = self.run_with_hops(["https://evil.example.com/signed"])
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("non-allowlisted", proc.stderr.decode())
        self.assertEqual(self.candidate_entries(), [])

    def test_http_mid_chain_refused(self):
        proc = self.run_with_hops(["http://github.com/elsewhere"])
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("HTTPS", proc.stderr.decode())
        self.assertEqual(self.candidate_entries(), [])

    def test_relative_location_same_host_followed(self):
        # The Location header is the relative path /signed/deeper; the
        # installer must resolve it against the current hop (github.com)
        # and request the ABSOLUTE https://github.com/signed/deeper.
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        manifest = self.manifest(self.tag, self.os, self.arch, digest)
        responses = self.build_responses(
            sums_body=manifest,
            archive_path=archive,
            sums_hops=["/signed/deeper"],
        )
        final = responses.pop("/signed/deeper")
        responses["https://github.com/signed/deeper"] = final
        self.write_scenario(responses)
        proc = self.run_install(fake_sha=digest)
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        urls = [e["url"] for e in self.curl_entries()]
        self.assertIn("https://github.com/signed/deeper", urls)

    def test_too_many_hops_refused(self):
        hops = ["https://objects.githubusercontent.com/hop-%d" % i for i in range(7)]
        proc = self.run_with_hops(hops)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("redirects", proc.stderr.decode())
        self.assertEqual(self.candidate_entries(), [])


class Checksums(InstallBootstrapTests):
    def run_with_manifest(self, raw):
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        responses = self.build_responses(sums_body=raw, archive_path=archive)
        self.write_scenario(responses)
        return self.run_install(fake_sha=digest)

    def test_digest_mismatch_prevents_execution(self):
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        wrong = ("f" if digest[0] != "f" else "0") + digest[1:]
        manifest = self.manifest(self.tag, self.os, self.arch, wrong)
        responses = self.build_responses(sums_body=manifest, archive_path=archive)
        self.write_scenario(responses)
        proc = self.run_install(fake_sha=digest)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("mismatch", proc.stderr.decode().lower())
        self.assertEqual(self.candidate_entries(), [])

    def test_duplicate_manifest_entry_prevents_install(self):
        selected = "orchestra-%s-%s-%s.tar.gz" % (self.tag, self.os, self.arch)
        other = "orchestra-%s-linux-amd64.tar.gz" % self.tag
        raw = (
            "%s  %s\n" % (fake_sha_of(selected), selected)
            + "%s  %s\n" % (fake_sha_of(selected), selected)
            + "%s  %s\n" % (fake_sha_of(other), other)
        )
        proc = self.run_with_manifest(raw)
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("duplicate", proc.stderr.decode())
        self.assertEqual(self.candidate_entries(), [])

    def test_malformed_manifests_refused(self):
        digest = "a" * 64
        selected = "orchestra-%s-%s-%s.tar.gz" % (self.tag, self.os, self.arch)
        good_other = "orchestra-%s-linux-amd64.tar.gz" % self.tag
        cases = {
            "uppercase digest": "%s  %s\n" % (digest.upper(), selected),
            "short digest": "%s  %s\n" % (digest[:63], selected),
            "one space": "%s %s\n" % (digest, selected),
            "trailing CR": "%s  %s\r\n" % (digest, selected),
            "trailing space in name": "%s  %s \n" % (digest, selected),
            "empty line": "%s  %s\n\n%s  %s\n" % (digest, selected, digest, good_other),
            "off-family name": "%s  not-orchestra.tar.gz\n" % digest,
            "wrong tag family": "%s  orchestra-v1.2.4-%s-%s.tar.gz\n" % (digest, self.os, self.arch),
            "empty manifest": "",
            "missing selected": "%s  %s\n" % (digest, good_other),
        }
        for label, raw in cases.items():
            with self.subTest(case=label):
                proc = self.run_with_manifest(raw)
                self.assertNotEqual(proc.returncode, 0)
                self.assertEqual(self.candidate_entries(), [])

    def test_sums_over_one_mib_refused(self):
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        big = self.work / "big-sums"
        big.write_bytes(b"x" * (1048576 + 2))
        ob = "https://objects.githubusercontent.com/9/deep/orchestra-%s-SHA256SUMS" % self.tag
        responses = {
            self.latest_url(): {
                "code": 302,
                "location": "https://github.com/%s/releases/tag/%s" % (self.slug, self.tag),
                "body": "",
            },
            self.sums_url(self.tag): {"code": 302, "location": ob, "body": ""},
            ob: {"code": 200, "body_file": str(big)},
        }
        self.write_scenario(responses)
        proc = self.run_install(fake_sha=digest)
        self.assertNotEqual(proc.returncode, 0)
        # one of the two size refusals install.sh owns: the ulimit -f
        # cap around curl bites during the stream (curl exits nonzero,
        # EFBIG or SIGXFSZ depending on the platform — never asserted
        # here), or the deterministic wc bound fires after a completed
        # download; no fake-curl traceback is required either way
        self.assertRegex(
            proc.stderr.decode(),
            r"(on-disk size cap|over the [0-9]+-byte bound)",
        )
        # the refusal fires at the sums stage: the tarball is never
        # requested, and nothing ever ran
        urls = [e["url"] for e in self.curl_entries()]
        self.assertNotIn(self.archive_url(self.tag), urls)
        self.assertEqual(self.candidate_entries(), [])

    def test_shasum_fallback_used(self):
        # sha256sum is absent from the only PATH entry; shasum (fake) serves.
        self.sandbox_bin(fakes=("curl", "uname", "shasum"))
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        manifest = self.manifest(self.tag, self.os, self.arch, digest)
        self.write_scenario(
            self.build_responses(sums_body=manifest, archive_path=archive)
        )
        proc = self.run_install(tools=(), path_only=True, fake_sha=digest)
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        sha_log = self.sha_log.read_text()
        self.assertIn("shasum", sha_log)
        self.assertNotIn("sha256sum", sha_log)
        self.assertEqual(self.candidate_entries()[0]["argv"], ["update"])


class Extraction(InstallBootstrapTests):
    def test_member_symlink_refused(self):
        proc = self.run_happy(archive_mutations={"member_type": "sym"})
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("regular file", proc.stderr.decode())
        self.assertEqual(self.candidate_entries(), [])

    def test_member_hardlink_refused(self):
        proc = self.run_happy(archive_mutations={"member_type": "lnk"})
        self.assertNotEqual(proc.returncode, 0)
        self.assertEqual(self.candidate_entries(), [])

    def test_member_directory_refused(self):
        proc = self.run_happy(archive_mutations={"member_type": "dir"})
        self.assertNotEqual(proc.returncode, 0)
        self.assertEqual(self.candidate_entries(), [])

    def test_member_missing_refused(self):
        proc = self.run_happy(archive_mutations={"member_type": "missing"})
        self.assertNotEqual(proc.returncode, 0)
        self.assertEqual(self.candidate_entries(), [])

    def test_member_duplicate_refused(self):
        proc = self.run_happy(archive_mutations={"duplicate_member": True})
        self.assertNotEqual(proc.returncode, 0)
        self.assertEqual(self.candidate_entries(), [])

    def test_member_empty_refused(self):
        proc = self.run_happy(archive_mutations={"member_type": "empty"})
        self.assertNotEqual(proc.returncode, 0)
        self.assertIn("empty", proc.stderr.decode())
        self.assertEqual(self.candidate_entries(), [])

    def test_extracts_only_candidate_never_full_archive(self):
        extras = [
            ("reg", "evil-payload", "#!/bin/sh\necho pwned\n"),
            ("reg", "orchestra-v1.2.3-darwin-arm64/kit/agentsync.yaml", "kind: kit\n"),
            ("dir", "orchestra-v1.2.3-darwin-arm64/kit", ""),
        ]
        proc = self.run_happy(archive_mutations={"extra_entries": extras})
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        # nothing outside the (removed) temp dir: cwd, home, tmpdir clean
        self.assertEqual(self.snapshot(self.scratch), [])
        self.assertEqual(self.snapshot(self.home), [])
        self.assert_no_leftovers()
        self.assertEqual(self.candidate_entries()[0]["argv"], ["update"])


class FlagDiscipline(InstallBootstrapTests):
    def test_tar_flag_discipline_happy_path(self):
        archive = self.work / "archive.tar.gz"
        self.make_archive(archive)
        digest = self.digest_of(archive)
        manifest = self.manifest(self.tag, self.os, self.arch, digest)
        self.write_scenario(self.build_responses(sums_body=manifest, archive_path=archive))
        proc = self.run_install(
            tools=("curl", "uname", "sha256sum", "tar"),
            fake_tar=True,
            fake_sha=digest,
        )
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        lines = self.tar_argv_lines()
        self.assertTrue(lines)
        member = self.member_name(self.tag)
        saw_list = saw_type = saw_extract = False
        for tokens in lines:
            flags = [t for t in tokens if t.startswith("-")]
            operands = [t for t in tokens if not t.startswith("-")]

            def has(ch, flags=flags):
                return any(
                    t.startswith("-") and not t.startswith("--") and ch in t for t in flags
                )

            self.assertNotIn("--extract", flags)
            if has("x"):
                self.assertTrue(has("O"), "extraction without -O: %r" % (tokens,))
                self.assertIn("--", tokens)
                self.assertEqual(operands[-1], member)
                saw_extract = True
            elif has("t") and has("v"):
                self.assertEqual(operands[-1], member)
                saw_type = True
            elif has("t"):
                self.assertEqual(operands[-1], member)
                saw_list = True
        self.assertTrue(saw_list, "no -tzf listing call")
        self.assertTrue(saw_type, "no -tvzf type call")
        self.assertTrue(saw_extract, "no -xOzf extraction call")
        # candidate still ran, from the fake member bytes
        self.assertEqual(self.candidate_entries()[0]["argv"], ["update"])


class UpdaterDelegation(InstallBootstrapTests):
    def test_updater_exit_code_propagated(self):
        proc = self.run_happy(candidate_exit=7)
        self.assertEqual(proc.returncode, 7)
        self.assert_no_leftovers()
        self.assertEqual(len(self.candidate_entries()), 1)

    def test_unknown_cli_refusal_propagates(self):
        proc = self.run_happy(
            candidate_exit=1,
            candidate_stderr="refusing: an orchestra command already resolves earlier on your PATH",
        )
        self.assertEqual(proc.returncode, 1)
        self.assertIn(
            "refusing: an orchestra command already resolves earlier on your PATH",
            proc.stderr.decode(),
        )
        # no fallback install is attempted: exactly the two canonical
        # asset URLs, once each, and nothing else downloaded
        urls = [e["url"] for e in self.curl_entries()]
        asset_urls = [u for u in urls if "/releases/download/" in u]
        self.assertEqual(len(asset_urls), 2)
        self.assertEqual(
            sorted(asset_urls),
            sorted([self.sums_url(self.tag), self.archive_url(self.tag)]),
        )
        self.assertEqual(self.snapshot(self.home), [])
        self.assert_no_leftovers()

    def test_candidate_lives_in_private_temp_dir(self):
        proc = self.run_happy()
        self.assertEqual(proc.returncode, 0)
        cand = self.candidate_entries()[0]
        self.assertTrue(cand["self"].startswith(str(self.tmpdir)))
        self.assertIn("orchestra-install.", cand["self"])
        self.assertNotIn(str(self.bindir), cand["self"])


class TruncationGuard(InstallBootstrapTests):
    # A source truncated mid-download must never start the install.
    # These cases mirror the piped curl|sh invocation: a real /bin/sh
    # reads the truncated source from STDIN (not from a file), with
    # the fake harness armed so that any executed line would leave
    # evidence in the curl or candidate logs. The wrapper under test
    # is structural: sh parses the complete main() definition before
    # executing any line of it. Still offline — the fakes never touch
    # the network, and the scratch bindir is first on PATH.

    def run_truncated(self, drop):
        # Feed install.sh minus its final `drop` lines to sh stdin.
        lines = self.script_text.splitlines(keepends=True)
        self.assertGreater(drop, 0)
        self.assertLess(drop, len(lines) + 1)
        truncated = "".join(lines[: len(lines) - drop])
        self.make_bindir(("curl", "uname", "sha256sum"))
        env = os.environ.copy()
        env["PATH"] = str(self.bindir) + os.pathsep + os.environ.get("PATH", "")
        env["HOME"] = str(self.home)
        env["TMPDIR"] = str(self.tmpdir)
        env["FAKE_CURL_SCENARIO"] = str(self.scenario_path)
        env["FAKE_CURL_LOG"] = str(self.curl_log)
        env["FAKE_CANDIDATE_LOG"] = str(self.candidate_log)
        env["FAKE_UNAME_S"] = "Darwin"
        env["FAKE_UNAME_M"] = "arm64"
        return subprocess.run(
            ["/bin/sh"],
            input=truncated.encode("utf-8"),
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            cwd=str(self.scratch),
            env=env,
            timeout=60,
        )

    def assert_nothing_ran(self):
        self.assertEqual(self.curl_entries(), [])
        self.assertEqual(self.candidate_entries(), [])
        self.assertEqual(self.tar_argv_lines(), [])
        self.assertEqual(self.snapshot(self.home), [])
        self.assertEqual(self.snapshot(self.scratch), [])
        self.assert_no_leftovers()

    def test_truncated_tail_cannot_start_the_install(self):
        # Cuts from the end of the source. drop=1 removes only the
        # final `main "$@"` call: the definition still parses, main
        # is never invoked — exit 0 with nothing run (benign
        # boundary, documented, not detected as a failure). Every
        # deeper cut that removes the closing brace is a parse
        # error: nonzero, nothing run.
        total = len(self.script_text.splitlines())
        cases = [
            (1, 0),                    # final call gone: parses, never called
            (3, "nonzero"),            # closing brace gone: parse error
            (10, "nonzero"),
            (total // 2, "nonzero"),   # mid-body cut
        ]
        for drop, expect in cases:
            with self.subTest(drop=drop):
                proc = self.run_truncated(drop)
                if expect == 0:
                    self.assertEqual(proc.returncode, 0, proc.stderr.decode())
                else:
                    self.assertNotEqual(proc.returncode, 0)
                self.assert_nothing_ran()

    def test_truncation_boundary_around_the_wrapper(self):
        # The exact seam: a cut that keeps only the header (before
        # main() {) parses as comments and exits 0 without running
        # anything; a cut one line deeper — into main() { — fails
        # to parse and exits nonzero. Nothing runs in either case.
        lines = self.script_text.splitlines()
        opening = lines.index("main() {")
        total = len(lines)
        for drop, expect in [
            (total - opening, 0),             # main() { line itself removed
            (total - opening - 1, "nonzero"),  # main() { is the last line
        ]:
            with self.subTest(drop=drop):
                proc = self.run_truncated(drop)
                if expect == 0:
                    self.assertEqual(proc.returncode, 0, proc.stderr.decode())
                else:
                    self.assertNotEqual(proc.returncode, 0)
                self.assert_nothing_ran()


if __name__ == "__main__":
    unittest.main()
