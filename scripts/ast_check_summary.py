#!/usr/bin/env python3
"""Concise, code-interpreted summary for `make ast-check`.

Runs two lanes and prints a compact, machine-parseable summary on stdout:

    ast-check: go=<toolchain label>
    ast-check: go-fixture=<STATUS> go-scan=<STATUS> findings=<N|unknown> sg-fixture=<STATUS> sg-scan=<STATUS> [sg-findings=<N|unknown>] overall=<PASS|FAIL>
    ast-check: sg-skip=<reason>                      (only when the ast-grep lane is inactive)

STATUS values are PASS/FAIL/ERROR, plus SKIP for the ast-grep lane when it
is inactive (no YAML rule files under --rules-dir) or when it is active but
the pinned CLI is missing. The lanes always run to completion even when one
fails. Semantics:

* go-policy lane (always runs; this is the comment policy): fixture status
  comes from `go test ./internal/commentpolicy ./cmd/commentcheck` exit
  code alone (0 => PASS, nonzero => FAIL, killed/unspawnable => ERROR),
  captured with a hard cap and never parsed. The scan is `go run
  ./cmd/commentcheck -roots cmd,internal`, consumed line by line: each
  JSONL record is parsed and classified as it arrives, so arbitrarily
  large scans are counted with bounded memory. The scanner's stdout
  protocol carries exactly two record kinds: findings (objects with both
  "file" and "ruleId") and structured scan-error records ({"error": ...}
  for unreadable, unparseable, or out-of-scope roots). `go run` wraps
  every nonzero program exit into its own exit 1 (a program exit of 2
  surfaces as exit 1 plus "exit status 2" on stderr), so scan errors
  are detected from the records, never the exit code alone: any
  non-finding record, unparseable or incomplete stream, or truncated
  stderr capture is ERROR whatever the exit code says. A zero exit
  that still reports findings is a broken contract and also ERROR; a
  clean findings-only stream with exit 1 is the only FAIL; exit 2
  (direct binary invocation) is a scan error.
* ast-grep lane (generic YAML rules only): inactive unless YAML rule
  files exist under --rules-dir, in which case it needs the pinned local
  CLI (`npm ci`); with no rule files it is skipped explicitly and npm is
  not required. A --rules-dir that exists but cannot be read (permission
  errors, or a file sitting where the directory should be) fails the run
  instead of silently skipping the lane; a missing directory is a
  legitimate skip. When active, fixture status comes from `ast-grep test
  --skip-snapshot-tests` exit code alone and scan status from the real
  exit code (0 => PASS, nonzero => FAIL), with the approved trust in the
  CLI's own exit codes. When active but the CLI is missing, both statuses
  are SKIP and the overall result is FAIL — no PATH fallback, no false
  green.
* No false green: if any record is unparseable, the stream ends without a
  trailing newline, non-finding records appear, or the bounded stderr
  capture is truncated, the count is "unknown" (or the parseable count)
  and the run exits nonzero — status ERROR whenever the exit code alone
  would have been green. Raw scan output is never printed to stdout.
* stdout is bounded: failing commands get at most ~300-character escaped
  excerpts (control characters included); full output only goes to the
  opt-in report file.
* The optional report is written only when an explicit path is given via
  --report (a destination under .context/ is recommended; it is already
  git-ignored). Each lane's scan stream is spooled unbounded during the
  run and streamed into the report in bounded chunks — never materialized
  in memory. The file is created exclusively with mode 0600: no overwrites
  (a lost create race leaves the other process's file untouched), no
  directory creation, and a failed write removes only the partial file
  this invocation created. Nothing is written by default.

Exit code: 0 only when every active lane PASSes (a skipped ast-grep lane is
not a failure) and any requested report was written successfully; 1
otherwise.
"""

import argparse
import codecs
import json
import os
import re
import subprocess
import sys
import tempfile
import threading

# Hard bounds so a pathological tool run can never flood agent context.
# These cap bounded diagnostic captures (fixture output, version output,
# scan stderr); the scan's stdout is streamed and never capped.
MAX_CAPTURE_BYTES = 20 * 1024 * 1024
VERSION_CAPTURE_BYTES = 64 * 1024
EXCERPT_CHARS = 300
REPORT_STDOUT_CHUNK = 1024 * 1024
_READ_CHUNK = 65536

DEFAULT_AST_GREP = "./node_modules/.bin/ast-grep"
DEFAULT_GO = "go"
DEFAULT_SCAN_PATHS = ["cmd", "internal"]
DEFAULT_RULES_DIR = "rules"
GO_TEST_PACKAGES = ["./internal/commentpolicy", "./cmd/commentcheck"]
GO_CHECKER_PACKAGE = "./cmd/commentcheck"
GO_SCAN_ERROR_EXIT = 2

_NAMED_ESCAPES = {9: "\\t", 10: "\\n", 13: "\\r"}
_REMAINING_CONTROL_RE = re.compile(r"[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]")


def _escape_control(text):
    """Escape newlines/tabs plus all C0 and C1 control characters in text."""
    text = text.translate(_NAMED_ESCAPES)
    return _REMAINING_CONTROL_RE.sub(lambda m: "\\x%02x" % ord(m.group()), text)


def _pump(stream, buf, max_bytes, truncated_flags, key, cap_event=None):
    """Consume stream into buf until EOF.

    Past the cap the excess is drained and discarded so a live child can
    never block forever on a full pipe; cap_event (when given) is set the
    moment the cap is exceeded so run_capture can stop the child before
    joining readers.
    """
    truncated = False
    while True:
        chunk = stream.read(_READ_CHUNK)
        if not chunk:
            break
        if truncated:
            continue
        buf.extend(chunk)
        if len(buf) > max_bytes:
            del buf[max_bytes:]
            truncated = True
            if cap_event is not None:
                cap_event.set()
    truncated_flags[key] = truncated


def run_capture(argv, max_bytes=MAX_CAPTURE_BYTES):
    """Run argv, capturing both streams with hard caps, preserving exit status."""
    try:
        proc = subprocess.Popen(
            argv,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            stdin=subprocess.DEVNULL,
        )
    except OSError as exc:
        return {
            "argv": list(argv),
            "returncode": None,
            "stdout": "",
            "stderr": "failed to execute %s: %s" % (argv[0], exc),
            "stdout_truncated": False,
            "stderr_truncated": False,
            "killed": False,
        }
    out_buf = bytearray()
    err_buf = bytearray()
    truncated_flags = {}
    cap_event = threading.Event()
    threads = [
        threading.Thread(
            target=_pump,
            args=(proc.stdout, out_buf, max_bytes, truncated_flags, "out", cap_event),
            daemon=True,
        ),
        threading.Thread(
            target=_pump,
            args=(proc.stderr, err_buf, max_bytes, truncated_flags, "err", cap_event),
            daemon=True,
        ),
    ]
    for thread in threads:
        thread.start()
    killed = False
    # Wait for the readers, but never join them while a child that blew past
    # the capture cap is still alive: it would block writing into a full
    # pipe, the peer reader would never see EOF, and the join would hang.
    # Stop the child first, then join (readers drain remaining bytes to EOF
    # once the writer end is closed).
    while True:
        alive = [thread for thread in threads if thread.is_alive()]
        if not alive:
            break
        if cap_event.is_set():
            killed = True
            proc.terminate()
            try:
                proc.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
            break
        alive[0].join(0.05)
    for thread in threads:
        thread.join()
    # Both pipes have been drained to EOF, so waiting for the exit status
    # cannot block on a full pipe (the killed path already reaped it).
    proc.wait()
    for stream in (proc.stdout, proc.stderr):
        try:
            stream.close()
        except OSError:
            pass
    return {
        "argv": list(argv),
        "returncode": proc.returncode,
        "stdout": bytes(out_buf).decode("utf-8", errors="replace"),
        "stderr": bytes(err_buf).decode("utf-8", errors="replace"),
        "stdout_truncated": bool(truncated_flags.get("out")),
        "stderr_truncated": bool(truncated_flags.get("err")),
        "killed": killed,
    }


def run_scan_stream(argv, spool=None):
    """Run a JSONL scan command (either lane's), counting findings incrementally.

    stdout is consumed record by record (JSONL) and each line is parsed and
    classified as it arrives, so arbitrarily large scans are counted with
    bounded memory; raw bytes are only retained when spool (a binary file
    object) is given. stderr is drained with a hard cap (truncation is
    flagged for fail-closed status). The child's real exit code is always
    preserved, and the child can never block: stdout is consumed
    continuously and stdin is /dev/null.
    """
    try:
        proc = subprocess.Popen(
            argv,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            stdin=subprocess.DEVNULL,
        )
    except OSError as exc:
        return {
            "argv": list(argv),
            "returncode": None,
            "stdout_bytes": 0,
            "stderr": "failed to execute %s: %s" % (argv[0], exc),
            "stderr_truncated": False,
            "findings_count": None,
            "other_records": None,
            "parse_error": None,
        }
    err_buf = bytearray()
    truncated_flags = {}
    err_thread = threading.Thread(
        target=_pump,
        args=(proc.stderr, err_buf, MAX_CAPTURE_BYTES, truncated_flags, "err"),
        daemon=True,
    )
    err_thread.start()
    findings = 0
    other = 0
    parse_error = None
    stdout_bytes = 0
    lineno = 0
    terminated = True
    for raw_line in proc.stdout:
        stdout_bytes += len(raw_line)
        if spool is not None:
            spool.write(raw_line)
        terminated = raw_line.endswith(b"\n")
        lineno += 1
        text = raw_line.decode("utf-8", errors="replace").strip()
        if not text or parse_error is not None:
            continue
        try:
            record = json.loads(text)
        except ValueError as exc:
            parse_error = "invalid JSON record at line %d: %s" % (lineno, exc)
            continue
        if isinstance(record, dict) and "file" in record and "ruleId" in record:
            findings += 1
        else:
            other += 1
    err_thread.join()
    proc.wait()
    for stream in (proc.stdout, proc.stderr):
        try:
            stream.close()
        except OSError:
            pass
    if stdout_bytes > 0 and not terminated and parse_error is None:
        # Both scanners terminate every record with a newline; a stream
        # that stops mid-record was cut short, so fail closed on the count.
        parse_error = "stream ended without a trailing newline (incomplete record)"
    if parse_error is not None:
        findings = None
        other = None
    return {
        "argv": list(argv),
        "returncode": proc.returncode,
        "stdout_bytes": stdout_bytes,
        "stderr": bytes(err_buf).decode("utf-8", errors="replace"),
        "stderr_truncated": bool(truncated_flags.get("err")),
        "findings_count": findings,
        "other_records": other,
        "parse_error": parse_error,
    }


def excerpt(text, limit=EXCERPT_CHARS):
    """Return a bounded, single-line, control-escaped excerpt of text."""
    if not text:
        return ""
    flat = _escape_control(text)
    if len(flat) <= limit:
        return flat
    return "%s [+%d more chars]" % (flat[:limit], len(flat) - limit)


def fixture_status(result):
    if result["killed"] or result["returncode"] is None or result["returncode"] < 0:
        return "ERROR"
    if result["returncode"] == 0:
        # Truncated output means unseen diagnostics: never report a green
        # fixture status on an incomplete capture.
        if result["stdout_truncated"] or result["stderr_truncated"]:
            return "ERROR"
        return "PASS"
    return "FAIL"


def scan_status(result):
    if result["returncode"] is None or result["returncode"] < 0:
        return "ERROR"
    if result["returncode"] == 0:
        # Fail closed on any unexpected shape: unparseable or incomplete
        # stream records, non-finding records mixed into the JSONL, or a
        # truncated stderr capture must not silently pass on a zero exit.
        if result["parse_error"] is not None:
            return "ERROR"
        if result["stderr_truncated"]:
            return "ERROR"
        if result["other_records"]:
            return "ERROR"
        return "PASS"
    return "FAIL"


def go_scan_status(result):
    """Status for the go-policy scan.

    The scanner's stdout protocol carries exactly two record kinds:
    findings (objects with both "file" and "ruleId") and structured
    scan-error records ({"error": ...} for unreadable, unparseable, or
    out-of-scope roots). `go run` wraps every nonzero program exit into
    its own exit 1 (a program exit of 2 surfaces as exit 1 plus "exit
    status 2" on stderr), so scan errors must be detected from the
    records, never the exit code alone: any non-finding record,
    unparseable or incomplete stream, or truncated stderr capture is
    ERROR whatever the exit code says. A zero exit that still reports
    findings is a broken contract and also ERROR; a clean findings-only
    stream with exit 1 is the only FAIL; exit 2 (direct binary
    invocation, never seen through `go run`) is a scan error.
    """
    if result["returncode"] is None or result["returncode"] < 0:
        return "ERROR"
    if result["parse_error"] is not None:
        return "ERROR"
    if result["stderr_truncated"]:
        return "ERROR"
    if result["other_records"]:
        return "ERROR"
    if result["returncode"] == 0:
        # Findings imply exit 1 by the scanner's contract; a zero exit
        # that still reports findings would be a false green.
        if result["findings_count"]:
            return "ERROR"
        return "PASS"
    if result["returncode"] == GO_SCAN_ERROR_EXIT:
        return "ERROR"
    return "FAIL"


def version_label(result, prefix="ast-grep "):
    if result["returncode"] != 0 or result["killed"] or result["stdout_truncated"]:
        return "unknown"
    stdout = result["stdout"].strip()
    if not stdout:
        return "unknown"
    first = stdout.splitlines()[0].strip()
    if first.lower().startswith(prefix.lower()):
        first = first[len(prefix):]
    # Escape controls and bound the label so it can never flood stdout.
    return excerpt(first) or "unknown"


def _error_reason(result):
    if result["returncode"] is None:
        return "failed to execute %s" % result["argv"][0]
    if result.get("killed"):
        return "output exceeded the capture cap and the process was stopped"
    if result["returncode"] < 0:
        return "terminated by signal %d" % -result["returncode"]
    parts = []
    if result.get("stdout_truncated"):
        parts.append("stdout")
    if result.get("stderr_truncated"):
        parts.append("stderr")
    if parts:
        return "output exceeded the capture cap (%s)" % "/".join(parts)
    return "unexpected scan termination"


def find_rule_files(rules_dir):
    """Return (YAML rule files under rules_dir, discovery error or None).

    A missing directory is legitimate (fresh checkout, rules retired):
    no files, no error — the ast-grep lane then skips. Anything else
    that prevents reading the configured directory (a path that exists
    but is not a directory, or a walk that hits permission errors) is
    reported as an error so the run can fail closed instead of
    silently skipping the lane.
    """
    found = []
    if os.path.lexists(rules_dir) and not os.path.isdir(rules_dir):
        return found, "rules path is not a directory: %s" % rules_dir
    if not os.path.isdir(rules_dir):
        return found, None
    walk_errors = []

    def record(error):
        where = getattr(error, "filename", None) or rules_dir
        walk_errors.append("cannot read %s: %s" % (where, error))

    for base, dirs, files in os.walk(rules_dir, onerror=record):
        dirs.sort()
        for name in sorted(files):
            if name.endswith((".yml", ".yaml")):
                found.append(os.path.join(base, name))
    if walk_errors:
        shown = walk_errors[:5]
        if len(walk_errors) > 5:
            shown.append("(%d more)" % (len(walk_errors) - 5))
        return found, "; ".join(shown)
    return found, None


def _capture_fields(result, status):
    return {
        "argv": result["argv"],
        "exit_code": result["returncode"],
        "status": status,
        "stdout": result["stdout"],
        "stderr": result["stderr"],
        "stdout_truncated": result["stdout_truncated"],
        "stderr_truncated": result["stderr_truncated"],
        "killed_by_capture_cap": result["killed"],
    }


def _scan_fields(result, status):
    return {
        "argv": result["argv"],
        "exit_code": result["returncode"],
        "status": status,
        # Placeholder: the real stream is spooled and written into the
        # report in bounded chunks by write_report.
        "stdout": None,
        "stdout_bytes": result["stdout_bytes"],
        "stderr": result["stderr"],
        "stderr_truncated": result["stderr_truncated"],
        "findings_count": result["findings_count"],
        "other_records": result["other_records"],
        "parse_error": result["parse_error"],
    }


def _stream_spooled_json_string(handle, spool, chunk_bytes=None):
    """Emit the spooled bytes as one JSON string in bounded chunks.

    The bytes are decoded and JSON-escaped chunk by chunk (chunk boundaries
    are safe: JSON escaping is per code point), so the full scan stream is
    written out without ever being materialized in memory.
    """
    if chunk_bytes is None:
        chunk_bytes = REPORT_STDOUT_CHUNK
    decoder = codecs.getincrementaldecoder("utf-8")(errors="replace")
    spool.seek(0)
    handle.write('"')
    while True:
        chunk = spool.read(chunk_bytes)
        text = decoder.decode(chunk) if chunk else decoder.decode(b"", True)
        if text:
            handle.write(json.dumps(text)[1:-1])
        if not chunk:
            break
    handle.write('"')


def _dump_scan(handle, scan, spool, indent):
    keys = list(scan.keys())
    stdout_index = keys.index("stdout")
    handle.write('%s"scan": {\n' % indent)
    inner = indent + "  "
    for key in keys[:stdout_index]:
        handle.write('%s"%s": ' % (inner, key))
        json.dump(scan[key], handle)
        handle.write(",\n")
    handle.write('%s"stdout": ' % inner)
    if spool is None:
        json.dump(scan.get("stdout"), handle)
    else:
        _stream_spooled_json_string(handle, spool)
    for key in keys[stdout_index + 1:]:
        handle.write(",\n")
        handle.write('%s"%s": ' % (inner, key))
        json.dump(scan[key], handle)
    handle.write("\n%s}" % indent)


def _dump_report(handle, payload, spools=None):
    """Emit the schema-v3 report; each lane's scan stdout streams from its
    spool when given, so no stream is ever materialized in memory.
    """

    def field(name, value, indent="  "):
        handle.write('%s"%s": ' % (indent, name))
        json.dump(value, handle)

    def fields(items, indent):
        for index, (name, value) in enumerate(items):
            if index:
                handle.write(",\n")
            field(name, value, indent=indent)

    handle.write("{\n")
    field("schema", payload["schema"])
    handle.write(",\n")
    handle.write('  "lanes": {\n')
    go = payload["lanes"]["go-policy"]
    handle.write('    "go-policy": {\n')
    fields(
        [
            ("go", go["go"]),
            ("go_version", go["go_version"]),
            ("go_version_exit_code", go["go_version_exit_code"]),
            ("fixture", go["fixture"]),
        ],
        indent="      ",
    )
    handle.write(",\n")
    _dump_scan(handle, go["scan"], (spools or {}).get("go-policy"), indent="      ")
    handle.write("\n    },\n")
    sg = payload["lanes"]["ast-grep"]
    handle.write('    "ast-grep": {\n')
    if sg["active"]:
        sg_items = [
            ("active", True),
            ("rules", sg["rules"]),
            ("skip_reason", sg.get("skip_reason")),
            ("cli", sg["cli"]),
        ]
    else:
        sg_items = [("active", False)]
        for key in ("rules_dir", "skip_reason", "discovery_error"):
            if key in sg:
                sg_items.append((key, sg[key]))
    fields(sg_items, indent="      ")
    if sg.get("fixture") is not None:
        handle.write(",\n")
        field("fixture", sg["fixture"], indent="      ")
    if sg.get("scan") is not None:
        handle.write(",\n")
        _dump_scan(handle, sg["scan"], (spools or {}).get("ast-grep"), indent="      ")
    handle.write("\n    }\n")
    handle.write("  },\n")
    tail = ("findings_count", "other_records", "scan_parse_error", "overall_status")
    fields([(key, payload[key]) for key in tail], indent="  ")
    handle.write("\n}\n")


def write_report(path, payload, spools=None):
    """Create the report file exclusively with mode 0600. Error string or None.

    The destination must not exist and its parent directory must; no
    directories are created and nothing is overwritten. The partial file is
    removed on a failed write only when this invocation created it — if the
    exclusive create itself loses a race to another process, their file is
    never touched.
    """
    if not path:
        return "empty report path"
    if os.path.lexists(path):
        return "report path already exists, refusing to overwrite: %s" % path
    parent = os.path.dirname(path) or "."
    if not os.path.isdir(parent):
        return "report parent directory does not exist, refusing to create it: %s" % parent
    fd = None
    created = False
    try:
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        created = True
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            fd = None
            _dump_report(handle, payload, spools)
    except FileExistsError:
        # Another process created the file between the check and the
        # exclusive create: it is theirs, not ours — leave it alone.
        return "report path already exists, refusing to overwrite: %s" % path
    except Exception as exc:
        if fd is not None:
            try:
                os.close(fd)
            except OSError:
                pass
        if created:
            # Only ever remove the partial file this invocation created.
            try:
                os.unlink(path)
            except OSError:
                pass
        return "failed to write report: %s" % exc
    return None


def _print_lane_failures(prefix, result, status):
    if status == "PASS":
        return
    if result["stdout"]:
        print("ast-check: %s-stdout=%s" % (prefix, excerpt(result["stdout"])))
    if result["stderr"]:
        print("ast-check: %s-stderr=%s" % (prefix, excerpt(result["stderr"])))
    if status == "ERROR":
        print("ast-check: %s-error=%s" % (prefix, excerpt(_error_reason(result))))


def _print_scan_failures(prefix, result, status):
    if status == "PASS":
        return
    if result["stderr"]:
        print("ast-check: %s-stderr=%s" % (prefix, excerpt(result["stderr"])))
    if result["parse_error"] is not None:
        # Raw scan output is never echoed; the bounded parse error
        # identifies the record without leaking findings.
        print("ast-check: %s-parse-error=%s" % (prefix, excerpt(result["parse_error"])))
    elif status == "ERROR":
        if result["other_records"]:
            print(
                "ast-check: %s-shape-error=non-finding records present (%d)"
                % (prefix, result["other_records"])
            )
        else:
            print("ast-check: %s-error=%s" % (prefix, excerpt(_error_reason(result))))


def main(argv=None):
    parser = argparse.ArgumentParser(
        description="Summarize the go-policy and ast-grep lanes for make ast-check."
    )
    parser.add_argument(
        "--ast-grep",
        default=DEFAULT_AST_GREP,
        help="path to the pinned local ast-grep CLI, used only when the "
        "generic YAML rule lane is active (default: %(default)s)",
    )
    parser.add_argument(
        "--go",
        default=DEFAULT_GO,
        help="Go toolchain used by the go-policy lane (default: %(default)s)",
    )
    parser.add_argument(
        "--scan-paths",
        nargs="+",
        default=DEFAULT_SCAN_PATHS,
        help="paths scanned by both lanes (default: %(default)s)",
    )
    parser.add_argument(
        "--rules-dir",
        default=DEFAULT_RULES_DIR,
        help="the ast-grep lane runs only when YAML rule files exist under "
        "this directory; with none it is skipped explicitly and the CLI "
        "is not required (default: %(default)s)",
    )
    parser.add_argument(
        "--report",
        default=None,
        help="opt-in: write full details (the complete streamed scan JSONL, "
        "stderr, exit codes) to this new file with mode 0600; a destination "
        "under .context/ is recommended since it is already git-ignored. "
        "The file must not already exist and its parent directory must "
        "(no directories are created, nothing is overwritten, and a failed "
        "write leaves no partial file). No report is written by default.",
    )
    args = parser.parse_args(argv)

    ast_grep = args.ast_grep
    scan_paths = list(args.scan_paths)
    rule_files, rules_error = find_rule_files(args.rules_dir)
    sg_active = bool(rule_files)

    go_version_res = run_capture([args.go, "version"], VERSION_CAPTURE_BYTES)
    go_fixture_res = run_capture([args.go, "test"] + GO_TEST_PACKAGES, MAX_CAPTURE_BYTES)

    sg_version_res = None
    sg_fixture_res = None
    sg_scan_res = None
    sg_skip_reason = None
    sg_cli_available = True
    go_spool = tempfile.TemporaryFile() if args.report else None
    sg_spool = None
    report_error = None
    try:
        go_scan_res = run_scan_stream(
            [args.go, "run", GO_CHECKER_PACKAGE, "-roots", ",".join(scan_paths)],
            go_spool,
        )
        go_fstat = fixture_status(go_fixture_res)
        go_sstat = go_scan_status(go_scan_res)

        if sg_active:
            if not (os.path.isfile(ast_grep) and os.access(ast_grep, os.X_OK)):
                sg_cli_available = False
                sg_skip_reason = (
                    "ast-grep CLI missing or not executable: %s "
                    "(run 'npm ci' first to install the pinned @ast-grep/cli "
                    "dev dependency)" % ast_grep
                )
            else:
                sg_version_res = run_capture([ast_grep, "--version"], VERSION_CAPTURE_BYTES)
                sg_fixture_res = run_capture(
                    [ast_grep, "test", "--skip-snapshot-tests"], MAX_CAPTURE_BYTES
                )
                sg_spool = tempfile.TemporaryFile() if args.report else None
                sg_scan_res = run_scan_stream(
                    [ast_grep, "scan", "--json=stream"] + scan_paths, sg_spool
                )
        elif rules_error is None:
            sg_skip_reason = "no rule files under %s" % args.rules_dir

        if rules_error is not None:
            sg_fstat = "ERROR"
            sg_sstat = "ERROR"
        elif sg_active and sg_cli_available:
            sg_fstat = fixture_status(sg_fixture_res)
            sg_sstat = scan_status(sg_scan_res)
        else:
            sg_fstat = "SKIP"
            sg_sstat = "SKIP"

        sg_ok = rules_error is None and (
            (not sg_active) or (sg_fstat == "PASS" and sg_sstat == "PASS")
        )
        overall = "PASS" if (go_fstat == "PASS" and go_sstat == "PASS" and sg_ok) else "FAIL"

        print("ast-check: go=%s" % version_label(go_version_res, "go version "))
        if sg_active:
            if sg_cli_available:
                print("ast-check: cli=%s" % version_label(sg_version_res))
            else:
                print("ast-check: cli=%s missing or not executable." % ast_grep)
                print("ast-check: run 'npm ci' first to install the pinned @ast-grep/cli dev dependency.")
        count_label = (
            str(go_scan_res["findings_count"])
            if go_scan_res["findings_count"] is not None
            else "unknown"
        )
        status_line = "ast-check: go-fixture=%s go-scan=%s findings=%s sg-fixture=%s sg-scan=%s" % (
            go_fstat,
            go_sstat,
            count_label,
            sg_fstat,
            sg_sstat,
        )
        if sg_active and sg_cli_available:
            sg_count = sg_scan_res["findings_count"]
            status_line += " sg-findings=%s" % (
                str(sg_count) if sg_count is not None else "unknown"
            )
        status_line += " overall=%s" % overall
        print(status_line)
        if rules_error is not None:
            print("ast-check: sg-error=%s" % excerpt(rules_error))
        elif not sg_active:
            print("ast-check: sg-skip=%s" % sg_skip_reason)

        _print_lane_failures("go-fixture", go_fixture_res, go_fstat)
        _print_scan_failures("go-scan", go_scan_res, go_sstat)
        if sg_active and sg_cli_available:
            _print_lane_failures("sg-fixture", sg_fixture_res, sg_fstat)
            _print_scan_failures("sg-scan", sg_scan_res, sg_sstat)

        if args.report:
            go_lane = {
                "go": args.go,
                "go_version": version_label(go_version_res, "go version "),
                "go_version_exit_code": go_version_res["returncode"],
                "fixture": _capture_fields(go_fixture_res, go_fstat),
                "scan": _scan_fields(go_scan_res, go_sstat),
            }
            if rules_error is not None:
                sg_lane = {
                    "active": False,
                    "rules_dir": args.rules_dir,
                    "discovery_error": rules_error,
                }
            elif not sg_active:
                sg_lane = {
                    "active": False,
                    "rules_dir": args.rules_dir,
                    "skip_reason": sg_skip_reason,
                }
            elif not sg_cli_available:
                sg_lane = {
                    "active": True,
                    "rules": rule_files,
                    "skip_reason": sg_skip_reason,
                    "cli": {"path": ast_grep, "available": False},
                }
            else:
                sg_lane = {
                    "active": True,
                    "rules": rule_files,
                    "skip_reason": None,
                    "cli": {
                        "path": ast_grep,
                        "version": version_label(sg_version_res),
                        "version_exit_code": sg_version_res["returncode"],
                    },
                    "fixture": _capture_fields(sg_fixture_res, sg_fstat),
                    "scan": _scan_fields(sg_scan_res, sg_sstat),
                }
            payload = {
                "schema": "ast-check-report/3",
                "lanes": {"go-policy": go_lane, "ast-grep": sg_lane},
                "findings_count": go_scan_res["findings_count"],
                "other_records": go_scan_res["other_records"],
                "scan_parse_error": go_scan_res["parse_error"],
                "overall_status": overall,
            }
            spools = {"go-policy": go_spool}
            if sg_spool is not None:
                spools["ast-grep"] = sg_spool
            report_error = write_report(args.report, payload, spools)
            if report_error is None:
                print("ast-check: report=%s" % args.report)
            else:
                print("ast-check: report-error=%s" % excerpt(report_error))
    finally:
        for spool in (go_spool, sg_spool):
            if spool is not None:
                spool.close()

    if overall != "PASS" or report_error is not None:
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
