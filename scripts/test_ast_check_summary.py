#!/usr/bin/env python3
"""Stub-based unit tests for scripts/ast_check_summary.py.

Both lanes are stubbed: the go-policy lane runs a /bin/sh stub that
mimics the `go` subcommands the helper uses (version / test / run), and
the generic ast-grep lane keeps its /bin/sh stub. Behavior is driven by
STUB_GO_* and STUB_* environment variables, and every invocation is
appended to $STUB_GO_CALL_LOG / $STUB_CALL_LOG so tests can prove which
lane ran. Tests point --rules-dir at a temp directory (empty => the
ast-grep lane is skipped; holding a dummy rule file => it runs), so they
never depend on the repository's real rules/ (a missing directory skips
the lane legitimately; an unreadable or non-directory rules path fails
the run). The scan stubs mimic the JSONL stream contract: findings and
structured {"error": ...} records, one per line, empty output for zero
findings. Run with:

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

# The ast-grep stub mimics the pinned CLI: --version / test / scan
# subcommands with stdout, stderr, and exit code taken from STUB_* env
# vars. Every invocation is appended to $STUB_CALL_LOG.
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

# The go stub mimics the toolchain surface the helper uses: `go version`,
# `go test <packages>` (fixture lane), and `go run ./cmd/commentcheck
# -roots ...` (scan lane), driven by STUB_GO_* env vars. Every invocation
# is appended to $STUB_GO_CALL_LOG.
STUB_GO_TEMPLATE = """#!/bin/sh
[ -n "$STUB_GO_CALL_LOG" ] && echo "$1" >> "$STUB_GO_CALL_LOG"
case "$1" in
  version)
    printf '%s\\n' "${STUB_GO_VERSION_OUT:-go version go1.25.8 darwin/arm64}"
    exit "${STUB_GO_VERSION_EXIT:-0}"
    ;;
  test)
    [ -n "$STUB_GO_TEST_STDOUT" ] && printf '%s' "$STUB_GO_TEST_STDOUT"
    [ -n "$STUB_GO_TEST_STDERR" ] && printf '%s' "$STUB_GO_TEST_STDERR" >&2
    exit "${STUB_GO_TEST_EXIT:-0}"
    ;;
  run)
    if [ -n "$STUB_GO_SCAN_STREAM_FILE" ]; then
      cat "$STUB_GO_SCAN_STREAM_FILE"
    fi
    if [ -n "$STUB_GO_SCAN_BULK_CHUNK" ]; then
      n="${STUB_GO_SCAN_BULK_CHUNKS:-512}"
      while [ "$n" -gt 0 ]; do
        printf '%s' "$STUB_GO_SCAN_BULK_CHUNK"
        n=$((n - 1))
      done
    fi
    [ -n "$STUB_GO_SCAN_STDOUT" ] && printf '%s' "$STUB_GO_SCAN_STDOUT"
    [ -n "$STUB_GO_SCAN_STDERR" ] && printf '%s' "$STUB_GO_SCAN_STDERR" >&2
    exit "${STUB_GO_SCAN_EXIT:-0}"
    ;;
  *)
    exit 2
    ;;
esac
"""


def make_findings(count):
    """JSONL text shaped like the go scanner's (or ast-grep's) stream output."""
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
        self.gostub = os.path.join(self.tmp, "go")
        with open(self.gostub, "w", encoding="utf-8") as handle:
            handle.write(STUB_GO_TEMPLATE)
        os.chmod(self.gostub, 0o755)
        self.call_log = os.path.join(self.tmp, "calls.log")
        self.go_call_log = os.path.join(self.tmp, "go-calls.log")
        self.stub_env = {
            "STUB_CALL_LOG": self.call_log,
            "STUB_GO_CALL_LOG": self.go_call_log,
        }
        self.rules = os.path.join(self.tmp, "rules")
        os.makedirs(self.rules, exist_ok=True)
        self.rules_active = os.path.join(self.tmp, "rules-active")
        os.makedirs(self.rules_active, exist_ok=True)
        with open(
            os.path.join(self.rules_active, "dummy.yml"), "w", encoding="utf-8"
        ) as handle:
            handle.write("id: dummy\nrule:\n  kind: import_statement\n")

    def tearDown(self):
        self._tmp.cleanup()

    def run_helper(self, *extra_args, env=None):
        """Run helper.main() with both stubs, capturing stdout and exit code."""
        merged_env = dict(self.stub_env)
        if env:
            merged_env.update(env)
        buffer = io.StringIO()
        argv = [
            "--ast-grep",
            self.stub,
            "--go",
            self.gostub,
            "--rules-dir",
            self.rules,
            *extra_args,
        ]
        with mock.patch.dict(os.environ, merged_env, clear=False), redirect_stdout(buffer):
            code = helper.main(argv)
        return code, buffer.getvalue()

    def call_log_lines(self):
        if not os.path.exists(self.call_log):
            return []
        with open(self.call_log, "r", encoding="utf-8") as handle:
            return [line.strip() for line in handle if line.strip()]

    def go_call_log_lines(self):
        if not os.path.exists(self.go_call_log):
            return []
        with open(self.go_call_log, "r", encoding="utf-8") as handle:
            return [line.strip() for line in handle if line.strip()]

    # -- go lane statuses and exit codes -----------------------------------

    def test_go_fixture_pass_go_scan_fail(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "1",
                "STUB_GO_SCAN_STDOUT": make_findings(2),
                "STUB_GO_SCAN_STDERR": "Error: 2 error(s) found in code.\n",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=FAIL findings=2 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-stderr=Error: 2 error(s) found", out)
        self.assertIn("sg-skip=no rule files under", out)
        # The go lane ran all three subcommands even though the fixture passed.
        self.assertEqual(self.go_call_log_lines(), ["version", "test", "run"])
        # The skipped ast-grep lane never spawns its CLI.
        self.assertEqual(self.call_log_lines(), [])
        # Findings themselves never reach stdout.
        self.assertNotIn("SECRET_FINDING_TEXT", out)

    def test_go_fixture_fail_go_scan_still_runs_and_passes(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "1",
                "STUB_GO_TEST_STDERR": "test case failed badly\n",
                "STUB_GO_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=FAIL go-scan=PASS findings=0 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        # The scan runs regardless of the fixture failure.
        self.assertEqual(self.go_call_log_lines(), ["version", "test", "run"])
        # Bounded stderr excerpt is surfaced for the failing command.
        self.assertIn("go-fixture-stderr=test case failed badly", out)

    def test_go_both_fail(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "1",
                "STUB_GO_SCAN_EXIT": "1",
                "STUB_GO_SCAN_STDOUT": make_findings(3),
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=FAIL go-scan=FAIL findings=3 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )

    def test_all_pass_exits_zero(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 0)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=SKIP sg-scan=SKIP overall=PASS",
            out,
        )
        self.assertIn("go=go1.25.8", out)

    def test_go_scan_zero_exit_with_findings_is_not_green(self):
        # The scanner's contract is findings => exit 1, so a zero exit that
        # still reports findings is a broken contract and fails closed.
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "0",
                "STUB_GO_SCAN_STDOUT": make_findings(2),
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=2 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-error=", out)

    def test_go_scan_exit_two_maps_to_error(self):
        # Direct binary invocation keeps the scanner's exit 2; `go run`
        # wraps any nonzero program exit into its own exit 1.
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "2",
                "STUB_GO_SCAN_STDERR": '{"file":"a.go","message":"parse: boom"}\n',
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=0 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-stderr=", out)
        self.assertIn("parse: boom", out)

    def test_go_run_wrapped_scan_error_still_errors(self):
        # `go run` maps the scanner's own exit 2 to driver exit 1 with
        # "exit status 2" on stderr, so scan errors must be detected
        # from the structured error records on stdout, never the code.
        scan_out = "%s\n%s\n" % (
            json.dumps(
                {
                    "file": "internal/kit/a.go",
                    "ruleId": "no-go-comments",
                    "line": 3,
                    "message": "violation",
                }
            ),
            json.dumps(
                {"error": {"file": "internal/kit/b.go", "message": "parse: boom"}}
            ),
        )
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "1",
                "STUB_GO_SCAN_STDOUT": scan_out,
                "STUB_GO_SCAN_STDERR": "exit status 2\n",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=1 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-stderr=exit status 2", out)
        self.assertIn("go-scan-shape-error=non-finding records present (1)", out)

    def test_go_scan_stderr_truncated_with_findings_exit_is_error(self):
        with mock.patch.object(helper, "MAX_CAPTURE_BYTES", 32):
            code, out = self.run_helper(
                env={
                    "STUB_GO_TEST_EXIT": "0",
                    "STUB_GO_SCAN_EXIT": "1",
                    "STUB_GO_SCAN_STDOUT": make_findings(2),
                    "STUB_GO_SCAN_STDERR": "S" * 200,
                }
            )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=2 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("capture cap", out)

    def test_go_scan_non_finding_records_are_errors_even_with_findings_exit(self):
        scan_out = "%s\n%s\n%s\n" % (
            json.dumps({"file": "a.go", "ruleId": "no-go-comments"}),
            json.dumps({"error": {"file": "a.go", "message": "parse: boom"}}),
            json.dumps({"note": "not a finding"}),
        )
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "1",
                "STUB_GO_SCAN_STDOUT": scan_out,
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=1 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-shape-error=non-finding records present (2)", out)

    def test_go_version_failure_reported_not_fatal(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_VERSION_EXIT": "2",
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 0)
        self.assertIn("go=unknown", out)

    def test_missing_go_fails_closed(self):
        missing = os.path.join(self.tmp, "missing-go")
        code, out = self.run_helper("--go", missing)
        self.assertEqual(code, 1)
        self.assertIn("go=unknown", out)
        self.assertIn(
            "go-fixture=ERROR go-scan=ERROR findings=unknown sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-fixture-error=", out)
        self.assertEqual(self.go_call_log_lines(), [])

    # -- no false green on malformed or incomplete streams -------------------

    def test_go_scan_malformed_json_is_an_error_even_with_failing_exit(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "1",
                "STUB_GO_SCAN_STDOUT": "not json{ MALFORMED_LEAK_MARKER",
                "STUB_GO_SCAN_STDERR": "Error: 1 error(s) found in code.\n",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=unknown sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-parse-error=invalid JSON record at line 1", out)
        self.assertIn("go-scan-stderr=Error: 1 error(s) found", out)
        # Raw scan output never leaks to stdout.
        self.assertNotIn("MALFORMED_LEAK_MARKER", out)

    def test_go_scan_malformed_json_with_zero_exit_is_not_green(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "0",
                "STUB_GO_SCAN_STDOUT": "{broken",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=unknown sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )

    def test_go_scan_array_line_with_zero_exit_fail_closed(self):
        # A JSON array on one line is a compact format, not a stream
        # record: unexpected shape must not silently pass on a zero exit.
        scan_out = json.dumps([{"file": "a.go", "ruleId": "no-go-comments"}]) + "\n"
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "0",
                "STUB_GO_SCAN_STDOUT": scan_out,
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=0 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-shape-error=non-finding records present (1)", out)

    def test_go_scan_non_finding_records_with_zero_exit_fail_closed(self):
        scan_out = "%s\n%s\n" % (
            json.dumps({"file": "a.go", "ruleId": "no-go-comments"}),
            '"junk"',
        )
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "0",
                "STUB_GO_SCAN_STDOUT": scan_out,
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=1 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-shape-error=non-finding records present (1)", out)

    def test_go_scan_stream_missing_final_newline_is_not_green(self):
        # The scanner terminates every record with a newline; a stream that
        # ends mid-record (e.g. a killed writer) must not count as green.
        scan_out = json.dumps({"file": "a.go", "ruleId": "no-go-comments"})
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "0",
                "STUB_GO_SCAN_STDOUT": scan_out,
            }
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=unknown sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn(
            "go-scan-parse-error=stream ended without a trailing newline", out
        )

    def test_go_scan_stderr_truncated_with_zero_exit_is_not_green(self):
        with mock.patch.object(helper, "MAX_CAPTURE_BYTES", 32):
            code, out = self.run_helper(
                env={
                    "STUB_GO_TEST_EXIT": "0",
                    "STUB_GO_SCAN_EXIT": "0",
                    "STUB_GO_SCAN_STDERR": "S" * 200,
                }
            )
        self.assertEqual(code, 1)
        # The stdout stream parsed fine, so the count is known, but unseen
        # truncated stderr can never read as a green scan.
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=0 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-error=", out)
        self.assertIn("capture cap", out)

    def test_go_fixture_stderr_truncated_with_zero_exit_is_not_green(self):
        with mock.patch.object(helper, "MAX_CAPTURE_BYTES", 32):
            code, out = self.run_helper(
                env={
                    "STUB_GO_TEST_EXIT": "0",
                    "STUB_GO_TEST_STDERR": "E" * 200,
                    "STUB_GO_SCAN_EXIT": "0",
                }
            )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=ERROR go-scan=PASS findings=0 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-fixture-error=", out)
        self.assertIn("capture cap", out)

    # -- large-stream counting (bounded memory, no cap on the count) --------

    @unittest.skipUnless(
        hasattr(signal, "SIGALRM"), "large-stream guard requires SIGALRM (Unix)"
    )
    def test_go_scan_stream_over_20mib_counts(self):
        # A ~28 MiB stream (320k JSONL findings) must still be counted
        # exactly, with bounded stdout.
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
            "STUB_GO_TEST_EXIT": "0",
            "STUB_GO_SCAN_STREAM_FILE": stream_file,
            "STUB_GO_SCAN_EXIT": "1",
        }
        previous = signal.signal(signal.SIGALRM, trip_guard)
        signal.alarm(60)
        try:
            code, out = self.run_helper(env=env)
        finally:
            signal.alarm(0)
            signal.signal(signal.SIGALRM, previous)
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=FAIL findings=%d sg-fixture=SKIP sg-scan=SKIP overall=FAIL"
            % count,
            out,
        )
        self.assertLess(len(out), 2500)

    @unittest.skipUnless(
        hasattr(signal, "SIGALRM"), "deadlock guard requires SIGALRM (Unix)"
    )
    def test_go_bulk_scan_writer_does_not_deadlock(self):
        # Regression: capture used to stop consuming once a cap was hit
        # while the child kept writing, wedging the run forever. The stub
        # writes a finite ~2 MiB as a single unterminated record and exits
        # only once every chunk is consumed; a SIGALRM guard turns any
        # recurrence into a test failure instead of a hung suite.
        def trip_guard(signum, frame):
            raise AssertionError("deadlock guard tripped: capture never finished")

        env = {
            "STUB_GO_TEST_EXIT": "0",
            "STUB_GO_SCAN_BULK_CHUNK": "A" * 4096,
            "STUB_GO_SCAN_BULK_CHUNKS": "512",
        }
        previous = signal.signal(signal.SIGALRM, trip_guard)
        signal.alarm(20)
        try:
            code, out = self.run_helper(env=env)
        finally:
            signal.alarm(0)
            signal.signal(signal.SIGALRM, previous)
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=ERROR findings=unknown sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("go-scan-parse-error=invalid JSON record at line 1", out)

    def test_stdout_stays_bounded_on_noisy_failures(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "1",
                "STUB_GO_TEST_STDERR": "E" * 5000,
                "STUB_GO_SCAN_EXIT": "1",
                "STUB_GO_SCAN_STDERR": "S" * 5000,
                "STUB_GO_SCAN_STDOUT": make_findings(2),
            }
        )
        self.assertEqual(code, 1)
        self.assertLess(len(out), 2500)
        self.assertIn("[+%d more chars]" % (5000 - helper.EXCERPT_CHARS), out)

    def test_control_chars_escaped_in_summary(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "1",
                "STUB_GO_TEST_STDERR": "\x1b[31mboom\x1b[0m after\ttab\x85C1\n",
                "STUB_GO_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 1)
        self.assertIn("go-fixture-stderr=\\x1b[31mboom\\x1b[0m after\\ttab\\x85C1", out)
        # No raw control characters (C0 or C1) reach stdout.
        self.assertNotIn("\x1b", out)
        self.assertNotIn("\x85", out)

    def test_go_version_label_bounded(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_VERSION_OUT": "go version " + "V" * 5000,
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "0",
            }
        )
        self.assertEqual(code, 0)
        self.assertIn("go=%s [+4700 more chars]" % ("V" * 300), out)
        self.assertNotIn("V" * 301, out)

    # -- ast-grep lane gating: skip, run, and missing CLI --------------------

    def test_sg_lane_skipped_without_rule_files_needs_no_cli(self):
        # With no rule files the lane is skipped explicitly: the run is
        # green with the go stub passing, even with a missing ast-grep
        # CLI, so npm is not required for the comment policy.
        missing = os.path.join(self.tmp, "missing-grep")
        code, out = self.run_helper("--ast-grep", missing)
        self.assertEqual(code, 0)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=SKIP sg-scan=SKIP overall=PASS",
            out,
        )
        self.assertIn("sg-skip=no rule files under", out)
        self.assertEqual(self.call_log_lines(), [])

    def test_missing_rules_dir_is_a_legitimate_skip(self):
        code, out = self.run_helper("--rules-dir", os.path.join(self.tmp, "no-such"))
        self.assertEqual(code, 0)
        self.assertIn("sg-skip=no rule files under", out)

    def test_rules_dir_path_is_a_file_fails_closed(self):
        rules_file = os.path.join(self.tmp, "rules-file")
        with open(rules_file, "w", encoding="utf-8") as handle:
            handle.write("id: dummy\n")
        code, out = self.run_helper("--rules-dir", rules_file)
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=ERROR sg-scan=ERROR overall=FAIL",
            out,
        )
        self.assertIn("ast-check: sg-error=", out)
        self.assertIn("not a directory", out)
        self.assertNotIn("sg-skip=", out)

    def test_unreadable_rules_dir_fails_closed(self):
        if hasattr(os, "geteuid") and os.geteuid() == 0:
            self.skipTest("running as root: permission bits do not restrict reads")
        locked = os.path.join(self.tmp, "rules-locked")
        os.makedirs(locked)
        os.chmod(locked, 0)
        try:
            code, out = self.run_helper("--rules-dir", locked)
        finally:
            os.chmod(locked, 0o755)
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=ERROR sg-scan=ERROR overall=FAIL",
            out,
        )
        self.assertIn("ast-check: sg-error=", out)
        self.assertIn("cannot read", out)
        self.assertNotIn("sg-skip=", out)
        # The lane never spawned its CLI.
        self.assertEqual(self.call_log_lines(), [])

    def test_sg_lane_runs_when_rule_files_exist(self):
        code, out = self.run_helper("--rules-dir", self.rules_active)
        self.assertEqual(code, 0)
        self.assertIn("cli=%s" % PINNED_VERSION, out)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=PASS sg-scan=PASS sg-findings=0 overall=PASS",
            out,
        )
        self.assertEqual(self.call_log_lines(), ["--version", "test", "scan"])
        self.assertEqual(self.go_call_log_lines(), ["version", "test", "run"])

    def test_ast_grep_scan_zero_exit_with_findings_passes_by_exit_code(self):
        # The approved ast-grep semantics are preserved on that lane: the
        # CLI's own exit codes are trusted (0.51.3 exits nonzero when
        # error-level findings exist, so findings with exit 0 can only
        # mean sub-error severities).
        code, out = self.run_helper(
            "--rules-dir", self.rules_active,
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "0",
                "STUB_SCAN_STDOUT": make_findings(2),
            },
        )
        self.assertEqual(code, 0)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=PASS sg-scan=PASS sg-findings=2 overall=PASS",
            out,
        )

    def test_sg_fixture_fail_scan_pass(self):
        code, out = self.run_helper(
            "--rules-dir", self.rules_active,
            env={
                "STUB_TEST_EXIT": "1",
                "STUB_TEST_STDERR": "test case failed badly\n",
                "STUB_SCAN_EXIT": "0",
            },
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=FAIL sg-scan=PASS sg-findings=0 overall=FAIL",
            out,
        )
        self.assertIn("sg-fixture-stderr=test case failed badly", out)
        self.assertEqual(self.call_log_lines(), ["--version", "test", "scan"])

    def test_sg_scan_fail_findings_not_leaked(self):
        code, out = self.run_helper(
            "--rules-dir", self.rules_active,
            env={
                "STUB_TEST_EXIT": "0",
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDOUT": make_findings(3),
                "STUB_SCAN_STDERR": "Error: 3 error(s) found in code.\n",
            },
        )
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=PASS sg-scan=FAIL sg-findings=3 overall=FAIL",
            out,
        )
        self.assertIn("sg-scan-stderr=Error: 3 error(s) found", out)
        self.assertNotIn("SECRET_FINDING_TEXT", out)

    def test_missing_cli_fails_without_path_fallback(self):
        # A working `ast-grep` stub sits on PATH, but the explicitly pinned
        # path is missing: the helper must fail that lane rather than fall
        # back to PATH, while the go lane still runs.
        missing = os.path.join(self.tmp, "missing-grep")
        buffer = io.StringIO()
        env = dict(self.stub_env)
        env["PATH"] = os.pathsep.join([self.tmp, os.environ.get("PATH", "")])
        argv = [
            "--ast-grep",
            missing,
            "--go",
            self.gostub,
            "--rules-dir",
            self.rules_active,
        ]
        with mock.patch.dict(os.environ, env, clear=False), redirect_stdout(buffer):
            code = helper.main(argv)
        out = buffer.getvalue()
        self.assertEqual(code, 1)
        self.assertIn(
            "go-fixture=PASS go-scan=PASS findings=0 sg-fixture=SKIP sg-scan=SKIP overall=FAIL",
            out,
        )
        self.assertIn("cli=%s missing or not executable." % missing, out)
        self.assertIn("run 'npm ci' first", out)
        # No ast-grep subprocess ever ran; the go lane still did.
        self.assertEqual(self.call_log_lines(), [])
        self.assertEqual(self.go_call_log_lines(), ["version", "test", "run"])

    @unittest.skipUnless(shutil.which("make"), "requires make on PATH")
    def test_make_ast_check_wires_go_var_and_lane_statuses(self):
        # The target must pass the Makefile GO variable to the helper
        # (proven by the stub's version label), keep the recipe unechoed,
        # and report explicit sg lane statuses. The expected exit code
        # follows the repository's rules/ state: with YAML rules present
        # the missing pinned CLI fails the run; with none the lane skips
        # and the stubbed go lane passes.
        missing = os.path.join(self.tmp, "missing-grep")
        repo_rules_dir = os.path.join(REPO_ROOT, "rules")
        repo_rules = (
            [
                name
                for name in os.listdir(repo_rules_dir)
                if name.endswith((".yml", ".yaml"))
            ]
            if os.path.isdir(repo_rules_dir)
            else []
        )
        expected_code = 1 if repo_rules else 0
        make_env = dict(os.environ)
        make_env.update(self.stub_env)
        result = subprocess.run(
            ["make", "ast-check", "GO=" + self.gostub, "AST_GREP=" + missing],
            cwd=REPO_ROOT,
            capture_output=True,
            text=True,
            timeout=60,
            env=make_env,
        )
        combined = result.stdout + result.stderr
        self.assertEqual(result.returncode, expected_code)
        self.assertIn("go=go1.25.8", combined)
        self.assertIn("sg-fixture=SKIP sg-scan=SKIP", combined)
        # The recipe line itself is not echoed (no variable leak).
        self.assertNotIn("scripts/ast_check_summary.py", combined)

    # -- opt-in report -------------------------------------------------------

    def test_report_written_with_full_details(self):
        report_path = os.path.join(self.tmp, "report.json")
        scan_out = make_findings(2)
        code, out = self.run_helper(
            "--report", report_path,
            env={
                "STUB_GO_TEST_EXIT": "1",
                "STUB_GO_TEST_STDERR": "fixture blew up\nline two\n",
                "STUB_GO_SCAN_EXIT": "1",
                "STUB_GO_SCAN_STDOUT": scan_out,
                "STUB_GO_SCAN_STDERR": "Error: 2 error(s) found in code.\n",
            },
        )
        self.assertEqual(code, 1)
        self.assertTrue(os.path.isfile(report_path))
        self.assertEqual(stat.S_IMODE(os.stat(report_path).st_mode), 0o600)
        with open(report_path, "r", encoding="utf-8") as handle:
            report = json.load(handle)
        self.assertEqual(report["schema"], "ast-check-report/3")
        go_lane = report["lanes"]["go-policy"]
        self.assertEqual(go_lane["go"], self.gostub)
        self.assertEqual(go_lane["fixture"]["status"], "FAIL")
        self.assertEqual(go_lane["fixture"]["exit_code"], 1)
        # Full test-failure details are preserved, not excerpted.
        self.assertEqual(go_lane["fixture"]["stderr"], "fixture blew up\nline two\n")
        self.assertEqual(go_lane["scan"]["status"], "FAIL")
        self.assertEqual(go_lane["scan"]["exit_code"], 1)
        # The complete streamed JSONL is spooled unbounded into the report.
        self.assertEqual(go_lane["scan"]["stdout"], scan_out)
        self.assertEqual(go_lane["scan"]["stdout_bytes"], len(scan_out))
        self.assertEqual(go_lane["scan"]["stderr"], "Error: 2 error(s) found in code.\n")
        self.assertEqual(go_lane["scan"]["findings_count"], 2)
        sg_lane = report["lanes"]["ast-grep"]
        self.assertIs(sg_lane["active"], False)
        self.assertIn("no rule files", sg_lane["skip_reason"])
        self.assertEqual(report["findings_count"], 2)
        # The findings array is not duplicated in memory or in the report.
        self.assertNotIn("findings", report)
        self.assertIsNone(report["scan_parse_error"])
        self.assertEqual(report["overall_status"], "FAIL")
        self.assertIn("report=%s" % report_path, out)
        # Findings stay out of stdout even when a report is requested.
        self.assertNotIn("SECRET_FINDING_TEXT", out)
        self.assertLess(len(out), 2500)

    def test_report_with_active_sg_lane_includes_lane_details(self):
        report_path = os.path.join(self.tmp, "report.json")
        sg_findings = make_findings(2)
        code, out = self.run_helper(
            "--report", report_path, "--rules-dir", self.rules_active,
            env={
                "STUB_TEST_EXIT": "1",
                "STUB_TEST_STDERR": "sg fixture failed\n",
                "STUB_SCAN_EXIT": "1",
                "STUB_SCAN_STDOUT": sg_findings,
            },
        )
        self.assertEqual(code, 1)
        with open(report_path, "r", encoding="utf-8") as handle:
            report = json.load(handle)
        self.assertEqual(report["schema"], "ast-check-report/3")
        sg_lane = report["lanes"]["ast-grep"]
        self.assertIs(sg_lane["active"], True)
        self.assertEqual(
            sg_lane["rules"], [os.path.join(self.rules_active, "dummy.yml")]
        )
        self.assertEqual(sg_lane["cli"]["version"], PINNED_VERSION)
        self.assertEqual(sg_lane["fixture"]["status"], "FAIL")
        self.assertEqual(sg_lane["scan"]["status"], "FAIL")
        self.assertEqual(sg_lane["scan"]["stdout"], sg_findings)
        self.assertEqual(sg_lane["scan"]["findings_count"], 2)
        go_lane = report["lanes"]["go-policy"]
        self.assertEqual(go_lane["fixture"]["status"], "PASS")
        self.assertEqual(go_lane["scan"]["status"], "PASS")
        self.assertEqual(report["overall_status"], "FAIL")

    def test_report_records_rules_dir_discovery_error(self):
        report_path = os.path.join(self.tmp, "report.json")
        rules_file = os.path.join(self.tmp, "rules-file")
        with open(rules_file, "w", encoding="utf-8") as handle:
            handle.write("id: dummy\n")
        code, out = self.run_helper("--report", report_path, "--rules-dir", rules_file)
        self.assertEqual(code, 1)
        with open(report_path, "r", encoding="utf-8") as handle:
            report = json.load(handle)
        sg_lane = report["lanes"]["ast-grep"]
        self.assertIs(sg_lane["active"], False)
        self.assertEqual(sg_lane["rules_dir"], rules_file)
        self.assertIn("not a directory", sg_lane["discovery_error"])
        self.assertNotIn("skip_reason", sg_lane)
        self.assertEqual(report["overall_status"], "FAIL")

    def test_report_partial_write_failure_cleans_up(self):
        report_path = os.path.join(self.tmp, "report.json")

        def failing_dump(obj, handle, *args, **kwargs):
            handle.write('{"partial":')
            raise OSError("simulated write failure")

        with mock.patch.object(json, "dump", failing_dump):
            code, out = self.run_helper(
                "--report", report_path,
                env={"STUB_GO_TEST_EXIT": "0", "STUB_GO_SCAN_EXIT": "0"},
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
                env={"STUB_GO_TEST_EXIT": "0", "STUB_GO_SCAN_EXIT": "0"},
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
            "STUB_GO_TEST_EXIT": "0",
            "STUB_GO_SCAN_STREAM_FILE": stream_file,
            "STUB_GO_SCAN_EXIT": "1",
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
        # Only the go lane scanned, so exactly one spool exists, and it was
        # consumed in bounded chunks, never read in bulk.
        self.assertEqual(len(spies), 1)
        self.assertGreater(spies[0].max_read, 0)
        self.assertLessEqual(spies[0].max_read, helper.REPORT_STDOUT_CHUNK)
        with open(report_path, "r", encoding="utf-8") as handle:
            report = json.load(handle)
        self.assertEqual(report["schema"], "ast-check-report/3")
        self.assertEqual(report["findings_count"], count)
        self.assertEqual(report["lanes"]["go-policy"]["scan"]["stdout"].count("\n"), count)
        self.assertEqual(
            report["lanes"]["go-policy"]["scan"]["stdout_bytes"], len(line) * count
        )
        self.assertEqual(report["overall_status"], "FAIL")

    def test_report_refuses_to_overwrite_existing_file(self):
        report_path = os.path.join(self.tmp, "report.json")
        with open(report_path, "w", encoding="utf-8") as handle:
            handle.write("DO NOT CLOBBER")
        code, out = self.run_helper(
            "--report", report_path,
            env={"STUB_GO_TEST_EXIT": "0", "STUB_GO_SCAN_EXIT": "0"},
        )
        self.assertEqual(code, 1)
        with open(report_path, "r", encoding="utf-8") as handle:
            self.assertEqual(handle.read(), "DO NOT CLOBBER")
        self.assertIn("refusing to overwrite", out)

    def test_report_refuses_directory_path(self):
        code, out = self.run_helper(
            "--report", self.tmp,
            env={"STUB_GO_TEST_EXIT": "0", "STUB_GO_SCAN_EXIT": "0"},
        )
        self.assertEqual(code, 1)
        self.assertIn("refusing to overwrite", out)

    def test_report_missing_parent_directory_is_not_created(self):
        report_path = os.path.join(self.tmp, "no-such-dir", "report.json")
        code, out = self.run_helper(
            "--report", report_path,
            env={"STUB_GO_TEST_EXIT": "0", "STUB_GO_SCAN_EXIT": "0"},
        )
        self.assertEqual(code, 1)
        self.assertFalse(os.path.exists(os.path.join(self.tmp, "no-such-dir")))
        self.assertIn("refusing to create it", out)

    def test_no_report_file_written_by_default(self):
        code, out = self.run_helper(
            env={
                "STUB_GO_TEST_EXIT": "0",
                "STUB_GO_SCAN_EXIT": "1",
                "STUB_GO_SCAN_STDOUT": make_findings(2),
            }
        )
        self.assertEqual(code, 1)
        # Only the stubs, the go call log, and the rules dirs exist: no
        # default artifact anywhere (the skipped ast-grep lane never even
        # creates its call log).
        self.assertEqual(
            sorted(os.listdir(self.tmp)),
            ["ast-grep", "go", "go-calls.log", "rules", "rules-active"],
        )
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
