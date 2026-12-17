#!/usr/bin/env python3
"""Stub-based unit tests for scripts/ast_check_summary.py.

The ast-grep CLI is replaced by a /bin/sh stub whose behavior is driven by
STUB_* environment variables, so every scenario (fixture/scan pass or fail,
malformed or incomplete JSONL, mixed records, huge streams, missing CLI) is
simulated without touching the repository's real rules, tests, or Go
sources. The scan stub mimics the pinned 0.51.3 `--json=stream` output:
one JSON object per line, empty output for zero findings. Run with:

    python3 scripts/test_ast_check_summary.py
"""

import errno
import io
import json
import os
import shutil
import signal
import stat
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stdout
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

import ast_check_summary as helper  # noqa: E402

REPO_ROOT = os.path.dirname(HERE)
REAL_AST_GREP = os.path.join(REPO_ROOT, "node_modules", ".bin", "ast-grep")
PINNED_VERSION = "0.51.3"

# The stub mimics the pinned CLI: --version / test / scan subcommands with
# stdout, stderr, and exit code taken from STUB_* env vars. Every invocation
# is appended to $STUB_CALL_LOG so tests can prove both commands always run.
STUB_TEMPLATE = """#!/bin/sh
[ -n "$STUB_CALL_LOG" ] && echo "$1" >> "$STUB_CALL_LOG"
case "$1" in
  --version)
    printf '%s\\n' "${STUB_VERSION_OUT:-ast-grep 0.51.3}"
    exit "${STUB_VERSION_EXIT:-0}"
    ;;
  test)
    [ -n "$STUB_TEST_STDOUT" ] && printf '%s' "$STUB_TEST_STDOUT"
    [ -n "$STUB_TEST_STDERR" ] && printf '%s' "$STUB_TEST_STDERR" >&2
    exit "${STUB_TEST_EXIT:-0}"
    ;;
  scan)
    if [ -n "$STUB_SCAN_STREAM_FILE" ]; then
      cat "$STUB_SCAN_STREAM_FILE"
    fi
    if [ -n "$STUB_SCAN_BULK_CHUNK" ]; then
      n="${STUB_SCAN_BULK_CHUNKS:-512}"
      while [ "$n" -gt 0 ]; do
        printf '%s' "$STUB_SCAN_BULK_CHUNK"
        n=$((n - 1))
      done
    fi
    [ -n "$STUB_SCAN_STDOUT" ] && printf '%s' "$STUB_SCAN_STDOUT"
    [ -n "$STUB_SCAN_STDERR" ] && printf '%s' "$STUB_SCAN_STDERR" >&2
    exit "${STUB_SCAN_EXIT:-0}"
    ;;
  *)
    exit 2
    ;;
esac
"""


def make_findings(count):
    """JSONL text shaped like `ast-grep scan --json=stream` output."""
    return "".join(
        json.dumps(
            {
                "file": "internal/kit/f%d.go" % i,
                "ruleId": "no-go-comments",
                "severity": "error",
                "text": "// SECRET_FINDING_TEXT",
            }
        )
        + "\n"
        for i in range(count)
    )


class SpySpool:
    """File-object proxy that records the largest single read() size."""

    def __init__(self, inner):
        self._inner = inner
        self.max_read = 0

    def write(self, data):
        return self._inner.write(data)

    def seek(self, *args):
        return self._inner.seek(*args)

    def read(self, size=-1):
        data = self._inner.read(size)
        self.max_read = max(self.max_read, len(data))
        return data

    def close(self):
        return self._inner.close()


class AstCheckSummaryTest(unittest.TestCase):
    maxDiff = None

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory(prefix="ast-check-summary-test-")
        self.tmp = self._tmp.name
        self.stub = os.path.join(self.tmp, "ast-grep")
        with open(self.stub, "w", encoding="utf-8") as handle:
            handle.write(STUB_TEMPLATE)
        os.chmod(self.stub, 0o755)
        self.call_log = os.path.join(self.tmp, "calls.log")
        self.stub_env = {"STUB_CALL_LOG": self.call_log}

    def tearDown(self):
        self._tmp.cleanup()

    def run_helper(self, *extra_args, env=None):
        """Run helper.main() with the stub CLI, capturing stdout and exit code."""
        merged_env = dict(self.stub_env)
        if env:
            merged_env.update(env)
        buffer = io.StringIO()
        with mock.patch.dict(os.environ, merged_env, clear=False), redirect_stdout(buffer):
            code = helper.main(["--ast-grep", self.stub, *extra_args])
        return code, buffer.getvalue()

    def call_log_lines(self):
        if not os.path.exists(self.call_log):
            return []
        with open(self.call_log, "r", encoding="utf-8") as handle:
            return [line.strip() for line in handle if line.strip()]

    # -- statuses and exit codes -------------------------------------------

    def test_fixture_pass_scan_fail(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDOUT": make_findings(2),
                "STUB_SCAN_STDERR": "Error: 2 error(s) found in code.\n",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=FAIL findings=2 overall=FAIL", out)
        # Both commands ran even though the fixture test passed.
        self.assertEqual(self.call_log_lines(), ["--version", "test", "scan"])
        # Findings themselves never reach stdout.
        self.assertNotIn("SECRET_FINDING_TEXT", out)

    def test_fixture_fail_scan_still_runs_and_passes(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "1",
                "STUB_TEST_STDERR": "test case failed badly\n",
                "STUB_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=FAIL scan=PASS findings=0 overall=FAIL", out)
        # The scan runs regardless of the fixture failure, per the approved
        # both-statuses behavior.
        self.assertEqual(self.call_log_lines(), ["--version", "test", "scan"])
        # Bounded stderr excerpt is surfaced for the failing command.
        self.assertIn("fixture-stderr=test case failed badly", out)

    def test_both_fail(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "1",
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDOUT": make_findings(3),
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=FAIL scan=FAIL findings=3 overall=FAIL", out)

    def test_all_pass_exits_zero(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 0)
        self.assertIn("fixture=PASS scan=PASS findings=0 overall=PASS", out)
        self.assertIn("cli=%s" % PINNED_VERSION, out)

    def test_scan_exit_zero_with_findings_is_pass_by_exit_code(self):
        # Statuses are derived from the real CLI exit codes (approved
        # semantics): 0.51.3 exits nonzero when error-level findings exist,
        # so findings>0 with exit 0 can only mean sub-error severities.
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
                "STUB_SCAN_STDOUT": make_findings(2),
            }
        )
        self.assertEqual(code, 0)
        self.assertIn("fixture=PASS scan=PASS findings=2 overall=PASS", out)

    def test_finding_count_counts_only_finding_objects(self):
        scan_out = "%s\n%s\n%s\n" % (
            json.dumps({"file": "a.go", "ruleId": "no-go-comments"}),
            '"diagnostic record"',
            json.dumps({"note": "not a finding"}),
        )
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDOUT": scan_out,
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=FAIL findings=1 overall=FAIL", out)

    # -- no false green on malformed or incomplete streams ------------------

    def test_scan_malformed_json_with_failing_exit(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDOUT": "not json{ MALFORMED_LEAK_MARKER",
                "STUB_SCAN_STDERR": "Error: 1 error(s) found in code.\n",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=FAIL findings=unknown overall=FAIL", out)
        self.assertIn("scan-parse-error=invalid JSON record at line 1", out)
        self.assertIn("scan-stderr=Error: 1 error(s) found", out)
        # Raw scan output never leaks to stdout.
        self.assertNotIn("MALFORMED_LEAK_MARKER", out)

    def test_scan_malformed_json_with_zero_exit_is_not_green(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
                "STUB_SCAN_STDOUT": "{broken",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=ERROR findings=unknown overall=FAIL", out)

    def test_scan_array_line_with_zero_exit_fail_closed(self):
        # A JSON array on one line is the old compact format, not a stream
        # record: unexpected shape must not silently pass on a zero exit.
        scan_out = json.dumps([{"file": "a.go", "ruleId": "no-go-comments"}]) + "\n"
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
                "STUB_SCAN_STDOUT": scan_out,
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=ERROR findings=0 overall=FAIL", out)
        self.assertIn("scan-shape-error=non-finding records present (1)", out)

    def test_scan_non_finding_records_with_zero_exit_fail_closed(self):
        scan_out = "%s\n%s\n" % (
            json.dumps({"file": "a.go", "ruleId": "no-go-comments"}),
            '"junk"',
        )
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
                "STUB_SCAN_STDOUT": scan_out,
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=ERROR findings=1 overall=FAIL", out)
        self.assertIn("scan-shape-error=non-finding records present (1)", out)

    def test_scan_stream_missing_final_newline_is_not_green(self):
        # ast-grep terminates every record with a newline; a stream that ends
        # mid-record (e.g. a killed writer) must not count as a green scan.
        scan_out = json.dumps({"file": "a.go", "ruleId": "no-go-comments"})
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
                "STUB_SCAN_STDOUT": scan_out,
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=ERROR findings=unknown overall=FAIL", out)
        self.assertIn(
            "scan-parse-error=stream ended without a trailing newline", out
        )

    def test_scan_stderr_truncated_with_zero_exit_is_not_green(self):
        with mock.patch.object(helper, "MAX_CAPTURE_BYTES", 32):
            code, out = self.run_helper(
                env={
                    "STUB_TEST_EXIT": "0",
                    "STUB_SCAN_EXIT": "0",
                    "STUB_SCAN_STDERR": "S" * 200,
                }
            )
        self.assertEqual(code, 1)
        # The stdout stream parsed fine, so the count is known, but unseen
        # truncated stderr can never read as a green scan.
        self.assertIn("fixture=PASS scan=ERROR findings=0 overall=FAIL", out)
        self.assertIn("scan-error=", out)
        self.assertIn("capture cap", out)

    def test_fixture_stderr_truncated_with_zero_exit_is_not_green(self):
        with mock.patch.object(helper, "MAX_CAPTURE_BYTES", 32):
            code, out = self.run_helper(
                env={
                    "STUB_TEST_EXIT": "0",
                    "STUB_TEST_STDERR": "E" * 200,
                    "STUB_SCAN_EXIT": "0",
                }
            )
        self.assertEqual(code, 1)
        self.assertIn("fixture=ERROR scan=PASS findings=0 overall=FAIL", out)
        self.assertIn("fixture-error=", out)
        self.assertIn("capture cap", out)

    # -- large-stream counting (bounded memory, no cap on the count) --------

    @unittest.skipUnless(
        hasattr(signal, "SIGALRM"), "large-stream guard requires SIGALRM (Unix)"
    )
    def test_scan_stream_over_20mib_counts(self):
        # Regression for the defect where the scan was killed at a 20 MiB
        # capture cap and the count went unknown: a ~28 MiB stream (320k
        # JSONL findings) must still be counted exactly, with bounded stdout.
        stream_file = os.path.join(self.tmp, "big.jsonl")
        line = (
            json.dumps(
                {
                    "file": "internal/kit/big.go",
                    "ruleId": "no-go-comments",
                    "severity": "error",
                }
            )
            + "\n"
        )
        count = 320000
        self.assertGreater(len(line) * count, 20 * 1024 * 1024)
        with open(stream_file, "w", encoding="utf-8") as handle:
            for _ in range(count // 1000):
                handle.write(line * 1000)

        def trip_guard(signum, frame):
            raise AssertionError("deadlock guard tripped: scan never finished")

        env = {
            "STUB_TEST_EXIT": "0",
            "STUB_SCAN_STREAM_FILE": stream_file,
            "STUB_SCAN_EXIT": "1",
        }
        previous = signal.signal(signal.SIGALRM, trip_guard)
        signal.alarm(60)
        try:
            code, out = self.run_helper(env=env)
        finally:
            signal.alarm(0)
            signal.signal(signal.SIGALRM, previous)
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=FAIL findings=%d overall=FAIL" % count, out)
        self.assertLess(len(out), 2500)

    @unittest.skipUnless(
        hasattr(signal, "SIGALRM"), "deadlock guard requires SIGALRM (Unix)"
    )
    def test_bulk_scan_writer_does_not_deadlock(self):
        # Regression: capture used to stop consuming once a cap was hit while
        # the child kept writing, wedging the run forever. The stub writes a
        # finite ~2 MiB as a single unterminated record and exits only once
        # every chunk is consumed; a SIGALRM guard turns any recurrence into
        # a test failure instead of a hung suite.
        def trip_guard(signum, frame):
            raise AssertionError("deadlock guard tripped: capture never finished")

        env = {
            "STUB_TEST_EXIT": "0",
            "STUB_SCAN_BULK_CHUNK": "A" * 4096,
            "STUB_SCAN_BULK_CHUNKS": "512",
        }
        previous = signal.signal(signal.SIGALRM, trip_guard)
        signal.alarm(20)
        try:
            code, out = self.run_helper(env=env)
        finally:
            signal.alarm(0)
            signal.signal(signal.SIGALRM, previous)
        self.assertEqual(code, 1)
        self.assertIn("fixture=PASS scan=ERROR findings=unknown overall=FAIL", out)
        self.assertIn("scan-parse-error=invalid JSON record at line 1", out)

    def test_stdout_stays_bounded_on_noisy_failures(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "1",
                "STUB_TEST_STDERR": "E" * 5000,
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDERR": "S" * 5000,
                "STUB_SCAN_STDOUT": make_findings(2),
            }
        )
        self.assertEqual(code, 1)
        self.assertLess(len(out), 2500)
        self.assertIn("[+%d more chars]" % (5000 - helper.EXCERPT_CHARS), out)

    def test_control_chars_escaped_in_summary(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "1",
                "STUB_TEST_STDERR": "\x1b[31mboom\x1b[0m after\ttab\x85C1\n",
                "STUB_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("fixture-stderr=\\x1b[31mboom\\x1b[0m after\\ttab\\x85C1", out)
        # No raw control characters (C0 or C1) reach stdout.
        self.assertNotIn("\x1b", out)
        self.assertNotIn("\x85", out)

    def test_version_label_bounded(self):
        code, out = self.run_helper(
            env={
                "STUB_VERSION_OUT": "V" * 5000,
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 0)
        self.assertIn("cli=%s [+4700 more chars]" % ("V" * 300), out)
        self.assertNotIn("V" * 301, out)

    def test_version_failure_is_reported_not_fatal(self):
        code, out = self.run_helper(
            env={
                "STUB_VERSION_EXIT": "2",
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 0)
        self.assertIn("cli=unknown", out)

    # -- missing CLI: no fallback, no false green ---------------------------

    def test_missing_cli_fails_without_path_fallback(self):
        # A working `ast-grep` stub sits on PATH, but the explicitly pinned
        # path is missing: the helper must fail rather than fall back to PATH.
        missing = os.path.join(self.tmp, "missing-grep")
        buffer = io.StringIO()
        env = dict(self.stub_env)
        env["PATH"] = os.pathsep.join([self.tmp, os.environ.get("PATH", "")])
        with mock.patch.dict(os.environ, env, clear=False), redirect_stdout(buffer):
            code = helper.main(["--ast-grep", missing])
        out = buffer.getvalue()
        self.assertEqual(code, 1)
        self.assertIn("fixture=SKIP scan=SKIP findings=unknown overall=FAIL", out)
        self.assertIn(missing, out)
        # No subprocess ever ran.
        self.assertEqual(self.call_log_lines(), [])

    @unittest.skipUnless(shutil.which("make"), "requires make on PATH")
    def test_missing_cli_via_make_emits_skip_statuses(self):
        # With the Makefile precheck removed, a missing CLI must flow through
        # the helper: SKIP statuses, nonzero exit, and no shell echo of the
        # recipe or variable values.
        missing = os.path.join(self.tmp, "missing-grep")
        result = subprocess.run(
            ["make", "ast-check", "AST_GREP=" + missing],
            cwd=REPO_ROOT,
            capture_output=True,
            text=True,
            timeout=60,
        )
        combined = result.stdout + result.stderr
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("fixture=SKIP scan=SKIP findings=unknown overall=FAIL", combined)
        # The recipe line itself is not echoed (no variable leak).
        self.assertNotIn("scripts/ast_check_summary.py", combined)

    # -- opt-in report -------------------------------------------------------

    def test_report_written_with_full_details(self):
        report_path = os.path.join(self.tmp, "report.json")
        scan_out = make_findings(2)
        code, out = self.run_helper(
            "--report", report_path,
            env={
                "STUB_TEST_EXIT": "1",
                "STUB_TEST_STDERR": "fixture blew up\nline two\n",
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDOUT": scan_out,
                "STUB_SCAN_STDERR": "Error: 2 error(s) found in code.\n",
            },
        )
        self.assertEqual(code, 1)
        self.assertTrue(os.path.isfile(report_path))
        self.assertEqual(stat.S_IMODE(os.stat(report_path).st_mode), 0o600)
        with open(report_path, "r", encoding="utf-8") as handle:
            report = json.load(handle)
        self.assertEqual(report["schema"], "ast-check-report/2")
        self.assertEqual(report["cli"]["version"], PINNED_VERSION)
        self.assertEqual(report["fixture"]["status"], "FAIL")
        self.assertEqual(report["fixture"]["exit_code"], 1)
        # Full test-failure details are preserved, not excerpted.
        self.assertEqual(report["fixture"]["stderr"], "fixture blew up\nline two\n")
        self.assertEqual(report["scan"]["status"], "FAIL")
        self.assertEqual(report["scan"]["exit_code"], 1)
        # The complete streamed JSONL is spooled unbounded into the report.
        self.assertEqual(report["scan"]["stdout"], scan_out)
        self.assertEqual(report["scan"]["stdout_bytes"], len(scan_out))
        self.assertEqual(report["scan"]["stderr"], "Error: 2 error(s) found in code.\n")
        self.assertEqual(report["findings_count"], 2)
        # The findings array is not duplicated in memory or in the report.
        self.assertNotIn("findings", report)
        self.assertIsNone(report["scan_parse_error"])
        self.assertEqual(report["overall_status"], "FAIL")
        self.assertIn("report=%s" % report_path, out)
        # Findings stay out of stdout even when a report is requested.
        self.assertNotIn("SECRET_FINDING_TEXT", out)
        self.assertLess(len(out), 2500)

    def test_report_partial_write_failure_cleans_up(self):
        report_path = os.path.join(self.tmp, "report.json")

        def failing_dump(obj, handle, *args, **kwargs):
            handle.write('{"partial":')
            raise OSError("simulated write failure")

        with mock.patch.object(json, "dump", failing_dump):
            code, out = self.run_helper(
                "--report", report_path,
                env={"STUB_TEST_EXIT": "0", "STUB_SCAN_EXIT": "0"},
            )
        self.assertEqual(code, 1)
        # A failed write leaves no partial file behind.
        self.assertFalse(os.path.exists(report_path))
        self.assertIn("report-error=", out)
        self.assertIn("simulated write failure", out)

    def test_report_create_race_does_not_delete_other_process_file(self):
        # Regression: a blanket cleanup used to unlink the destination even
        # when the exclusive create lost a race to another process, deleting
        # a file this invocation never created.
        report_path = os.path.join(self.tmp, "report.json")
        victim_text = "RACE VICTIM: DO NOT DELETE"
        real_open = os.open

        def racing_open(path, *args, **kwargs):
            if os.fspath(path) == report_path:
                # Another process wins the create race right now.
                with open(report_path, "w", encoding="utf-8") as handle:
                    handle.write(victim_text)
                raise FileExistsError(errno.EEXIST, "simulated create race", path)
            return real_open(path, *args, **kwargs)

        with mock.patch.object(os, "open", racing_open):
            code, out = self.run_helper(
                "--report", report_path,
                env={"STUB_TEST_EXIT": "0", "STUB_SCAN_EXIT": "0"},
            )
        self.assertEqual(code, 1)
        # The other process's file survives untouched.
        with open(report_path, "r", encoding="utf-8") as handle:
            self.assertEqual(handle.read(), victim_text)
        self.assertIn("report-error=", out)
        self.assertIn("refusing to overwrite", out)

    @unittest.skipUnless(
        hasattr(signal, "SIGALRM"), "large-report guard requires SIGALRM (Unix)"
    )
    def test_report_large_scan_streams_without_bulk_read(self):
        # Regression: the report used to materialize the entire spooled scan
        # stream in memory before writing it out. A ~28 MiB scan with an
        # opt-in report must stream the JSON string in bounded chunks.
        stream_file = os.path.join(self.tmp, "big.jsonl")
        line = (
            json.dumps(
                {
                    "file": "internal/kit/big.go",
                    "ruleId": "no-go-comments",
                    "severity": "error",
                }
            )
            + "\n"
        )
        count = 320000
        self.assertGreater(len(line) * count, 20 * 1024 * 1024)
        with open(stream_file, "w", encoding="utf-8") as handle:
            for _ in range(count // 1000):
                handle.write(line * 1000)
        report_path = os.path.join(self.tmp, "report.json")
        spies = []
        real_temporary_file = tempfile.TemporaryFile

        def spy_factory(*args, **kwargs):
            spy = SpySpool(real_temporary_file(*args, **kwargs))
            spies.append(spy)
            return spy

        def trip_guard(signum, frame):
            raise AssertionError("deadlock guard tripped: report never finished")

        env = {
            "STUB_TEST_EXIT": "0",
            "STUB_SCAN_STREAM_FILE": stream_file,
            "STUB_SCAN_EXIT": "1",
        }
        previous = signal.signal(signal.SIGALRM, trip_guard)
        signal.alarm(120)
        try:
            with mock.patch.object(tempfile, "TemporaryFile", spy_factory):
                code, out = self.run_helper("--report", report_path, env=env)
        finally:
            signal.alarm(0)
            signal.signal(signal.SIGALRM, previous)
        self.assertEqual(code, 1)
        self.assertIn("report=%s" % report_path, out)
        self.assertEqual(stat.S_IMODE(os.stat(report_path).st_mode), 0o600)
        # The spool was consumed in bounded chunks, never read in bulk.
        self.assertEqual(len(spies), 1)
        self.assertGreater(spies[0].max_read, 0)
        self.assertLessEqual(spies[0].max_read, helper.REPORT_STDOUT_CHUNK)
        with open(report_path, "r", encoding="utf-8") as handle:
            report = json.load(handle)
        self.assertEqual(report["schema"], "ast-check-report/2")
        self.assertEqual(report["findings_count"], count)
        self.assertEqual(report["scan"]["stdout"].count("\n"), count)
        self.assertEqual(report["scan"]["stdout_bytes"], len(line) * count)
        self.assertEqual(report["overall_status"], "FAIL")

    def test_report_refuses_to_overwrite_existing_file(self):
        report_path = os.path.join(self.tmp, "report.json")
        with open(report_path, "w", encoding="utf-8") as handle:
            handle.write("DO NOT CLOBBER")
        code, out = self.run_helper(
            "--report", report_path,
            env={"STUB_TEST_EXIT": "0", "STUB_SCAN_EXIT": "0"},
        )
        self.assertEqual(code, 1)
        with open(report_path, "r", encoding="utf-8") as handle:
            self.assertEqual(handle.read(), "DO NOT CLOBBER")
        self.assertIn("refusing to overwrite", out)

    def test_report_refuses_directory_path(self):
        code, out = self.run_helper(
            "--report", self.tmp,
            env={"STUB_TEST_EXIT": "0", "STUB_SCAN_EXIT": "0"},
        )
        self.assertEqual(code, 1)
        self.assertIn("refusing to overwrite", out)

    def test_report_missing_parent_directory_is_not_created(self):
        report_path = os.path.join(self.tmp, "no-such-dir", "report.json")
        code, out = self.run_helper(
            "--report", report_path,
            env={"STUB_TEST_EXIT": "0", "STUB_SCAN_EXIT": "0"},
        )
        self.assertEqual(code, 1)
        self.assertFalse(os.path.exists(os.path.join(self.tmp, "no-such-dir")))
        self.assertIn("refusing to create it", out)

    def test_no_report_file_written_by_default(self):
        code, out = self.run_helper(
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDOUT": make_findings(2),
            }
        )
        self.assertEqual(code, 1)
        # Only the stub and its call log exist: no default artifact anywhere.
        self.assertEqual(sorted(os.listdir(self.tmp)), ["ast-grep", "calls.log"])
        self.assertNotIn("report=", out)

    # -- exact pin behavior --------------------------------------------------

    def test_pinned_cli_version_matches_package_json(self):
        # Read-only end-to-end check that the local binary the Makefile pins
        # really reports the version pinned in package.json. Skipped when the
        # CLI is not installed (e.g. environments without `npm ci`).
        if not (os.path.isfile(REAL_AST_GREP) and os.access(REAL_AST_GREP, os.X_OK)):
            self.skipTest("pinned ast-grep CLI not installed; run npm ci")
        with open(os.path.join(REPO_ROOT, "package.json"), "r", encoding="utf-8") as handle:
            package = json.load(handle)
        pinned = package["devDependencies"]["@ast-grep/cli"]
        self.assertEqual(pinned, PINNED_VERSION)
        result = subprocess.run(
            [REAL_AST_GREP, "--version"], capture_output=True, text=True
        )
        self.assertEqual(result.returncode, 0)
        self.assertIn("ast-grep %s" % PINNED_VERSION, result.stdout)


if __name__ == "__main__":
    unittest.main(verbosity=2)
