#!/usr/bin/env python3
"""Concise, code-interpreted summary for `make ast-check`.

Runs the pinned ast-grep CLI's fixture tests and its scan as two separate
subprocesses (both always run, even when one fails) and prints a compact,
machine-parseable summary on stdout:

    ast-check: cli=<version>
    ast-check: fixture=<STATUS> scan=<STATUS> findings=<N|unknown> overall=<PASS|FAIL>

STATUS values are PASS/FAIL/ERROR (SKIP/FAIL for a missing CLI). Semantics:

* fixture status comes from the `ast-grep test --skip-snapshot-tests` exit
  code alone (0 => PASS, nonzero => FAIL, killed/unspawnable => ERROR).
  Its human-readable output is captured with a hard cap and is never parsed.
* the scan runs with `--json=stream` and is consumed line by line: each
  JSONL record is parsed and classified as it arrives, so arbitrarily
  large scans are counted with bounded memory. Status comes from the real
  exit code (0 => PASS, nonzero => FAIL). A record counts as a finding only
  if it is an object carrying both "file" and "ruleId"; anything else in
  the stream is tallied separately.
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
  git-ignored). The scan stream is spooled unbounded during the run and
  streamed into the report in bounded chunks — it is never materialized in
  memory. The file is created exclusively with mode 0600: no overwrites (a
  lost create race leaves the other process's file untouched), no directory
  creation, and a failed write removes only the partial file this
  invocation created. Nothing is written by default.

Exit code: 0 only when fixture and scan both PASS and any requested report
was written successfully; 1 otherwise.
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
DEFAULT_SCAN_PATHS = ["cmd", "internal"]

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
    """Run `ast-grep scan --json=stream`, counting findings incrementally.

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
        # ast-grep terminates every record with a newline; a stream that
        # stops mid-record was cut short, so fail closed on the count.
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


def version_label(result):
    if result["returncode"] != 0 or result["killed"] or result["stdout_truncated"]:
        return "unknown"
    stdout = result["stdout"].strip()
    if not stdout:
        return "unknown"
    first = stdout.splitlines()[0].strip()
    if first.lower().startswith("ast-grep "):
        first = first[len("ast-grep "):]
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


def _dump_report(handle, payload, spool=None):
    """Emit the schema-v2 report; scan.stdout streams from spool when given."""

    def field(name, value, indent="  "):
        handle.write('%s"%s": ' % (indent, name))
        json.dump(value, handle)

    handle.write("{\n")
    field("schema", payload["schema"])
    handle.write(",\n")
    field("cli", payload["cli"])
    handle.write(",\n")
    field("fixture", payload["fixture"])
    handle.write(",\n")
    handle.write('  "scan": {\n')
    scan = payload["scan"]
    keys = list(scan.keys())
    stdout_index = keys.index("stdout")
    for key in keys[:stdout_index]:
        field(key, scan[key], indent="    ")
        handle.write(",\n")
    handle.write('    "stdout": ')
    if spool is None:
        json.dump(scan.get("stdout"), handle)
    else:
        _stream_spooled_json_string(handle, spool)
    for key in keys[stdout_index + 1:]:
        handle.write(",\n")
        field(key, scan[key], indent="    ")
    handle.write("\n  },\n")
    tail = ("findings_count", "other_records", "scan_parse_error", "overall_status")
    for index, key in enumerate(tail):
        if index:
            handle.write(",\n")
        field(key, payload[key])
    handle.write("\n}\n")


def write_report(path, payload, spool=None):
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
            _dump_report(handle, payload, spool)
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


def main(argv=None):
    parser = argparse.ArgumentParser(
        description="Summarize ast-grep fixture tests and scan results without verbose output."
    )
    parser.add_argument(
        "--ast-grep",
        default=DEFAULT_AST_GREP,
        help="path to the pinned local ast-grep CLI (default: %(default)s)",
    )
    parser.add_argument(
        "--scan-paths",
        nargs="+",
        default=DEFAULT_SCAN_PATHS,
        help="paths passed to `ast-grep scan` (default: %(default)s)",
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
    if not (os.path.isfile(ast_grep) and os.access(ast_grep, os.X_OK)):
        print("ast-check: cli=%s missing or not executable." % ast_grep)
        print("ast-check: run 'npm ci' first to install the pinned @ast-grep/cli dev dependency.")
        print("ast-check: fixture=SKIP scan=SKIP findings=unknown overall=FAIL")
        return 1

    version_res = run_capture([ast_grep, "--version"], VERSION_CAPTURE_BYTES)
    fixture_res = run_capture([ast_grep, "test", "--skip-snapshot-tests"], MAX_CAPTURE_BYTES)

    fstat = fixture_status(fixture_res)
    spool = tempfile.TemporaryFile() if args.report else None
    report_error = None
    try:
        scan_res = run_scan_stream(
            [ast_grep, "scan", "--json=stream"] + list(args.scan_paths), spool
        )
        sstat = scan_status(scan_res)
        count_label = (
            str(scan_res["findings_count"])
            if scan_res["findings_count"] is not None
            else "unknown"
        )
        overall = "PASS" if (fstat == "PASS" and sstat == "PASS") else "FAIL"

        print("ast-check: cli=%s" % version_label(version_res))
        print(
            "ast-check: fixture=%s scan=%s findings=%s overall=%s"
            % (fstat, sstat, count_label, overall)
        )
        if fstat != "PASS":
            if fixture_res["stdout"]:
                print("ast-check: fixture-stdout=%s" % excerpt(fixture_res["stdout"]))
            if fixture_res["stderr"]:
                print("ast-check: fixture-stderr=%s" % excerpt(fixture_res["stderr"]))
        if fstat == "ERROR":
            print("ast-check: fixture-error=%s" % excerpt(_error_reason(fixture_res)))
        if sstat != "PASS":
            if scan_res["stderr"]:
                print("ast-check: scan-stderr=%s" % excerpt(scan_res["stderr"]))
            if scan_res["parse_error"] is not None:
                # Raw scan output is never echoed; the bounded parse error
                # identifies the record without leaking findings.
                print("ast-check: scan-parse-error=%s" % excerpt(scan_res["parse_error"]))
            elif sstat == "ERROR":
                if scan_res["other_records"]:
                    print(
                        "ast-check: scan-shape-error=non-finding records present (%d)"
                        % scan_res["other_records"]
                    )
                else:
                    print("ast-check: scan-error=%s" % excerpt(_error_reason(scan_res)))

        if args.report:
            payload = {
                "schema": "ast-check-report/2",
                "cli": {
                    "path": ast_grep,
                    "version": version_label(version_res),
                    "version_exit_code": version_res["returncode"],
                },
                "fixture": {
                    "argv": fixture_res["argv"],
                    "exit_code": fixture_res["returncode"],
                    "status": fstat,
                    "stdout": fixture_res["stdout"],
                    "stderr": fixture_res["stderr"],
                    "stdout_truncated": fixture_res["stdout_truncated"],
                    "stderr_truncated": fixture_res["stderr_truncated"],
                    "killed_by_capture_cap": fixture_res["killed"],
                },
                "scan": {
                    "argv": scan_res["argv"],
                    "exit_code": scan_res["returncode"],
                    "status": sstat,
                    # Placeholder: the real stream is spooled and written
                    # into the report in bounded chunks by write_report.
                    "stdout": None,
                    "stdout_bytes": scan_res["stdout_bytes"],
                    "stderr": scan_res["stderr"],
                    "stderr_truncated": scan_res["stderr_truncated"],
                },
                "findings_count": scan_res["findings_count"],
                "other_records": scan_res["other_records"],
                "scan_parse_error": scan_res["parse_error"],
                "overall_status": overall,
            }
            report_error = write_report(args.report, payload, spool)
            if report_error is None:
                print("ast-check: report=%s" % args.report)
            else:
                print("ast-check: report-error=%s" % excerpt(report_error))
    finally:
        if spool is not None:
            spool.close()

    if overall != "PASS" or report_error is not None:
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
