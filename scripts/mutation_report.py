#!/usr/bin/env python3
"""Convert existing mutation-testing results into a standalone HTML report.

Supported inputs (no external dependencies, no tool runs, no installs):

* ``--tool gremlins --input <file>``: a Gremlins v0.6.0 ``unleash`` JSON
  report (schema observed in the tagged release: top-level ``go_module``,
  ``files`` (``file_name`` + ``mutations`` records with ``type``/``status``/
  ``line``/``column``), ``test_efficacy``, ``mutations_coverage``,
  ``mutants_total``, ``mutants_killed``, ``mutants_lived``,
  ``mutants_not_viable``, ``mutants_not_covered``). Metrics are recomputed
  from the enumerated ``files[*].mutations`` records — the headline
  counters are cross-checked against the tagged formulas, never trusted
  blindly: ``mutants_total`` = killed + lived + not_viable,
  ``test_efficacy`` = killed / (killed + lived) and
  ``mutations_coverage`` = (killed + lived) / (killed + lived +
  not_covered) — or, when nothing was tested but mutants are RUNNABLE
  (a dry run), runnable / (runnable + not_covered). Statuses TIMED OUT,
  SKIPPED and RUNNABLE are preserved with descriptive names and counted
  under other. File names from the report are data only: they are
  validated and echoed into the payload, never opened from disk.
* ``--tool mutmut --input <dir>``: a mutmut 3.8.1 ``mutants/`` directory
  holding per-source-file ``**/*.meta`` JSON files (any source
  extension), each with an ``exit_code_by_key`` map. Keys are
  module-qualified generated names — ``scripts.calc.x_main__mutmut_1``,
  class methods ``pkg.mod.xǁFooǁbar__mutmut_3`` (``ǁ`` = U+01C1). Exit
  codes map per the tagged ``status_by_exit_code``: 1/3 killed, 0
  survived, 5/33 no tests, 2 check interrupted by user, None unchecked,
  34 skipped, 35 suspicious, 36 timeout, 37 caught by type check,
  -24/24/152/255 timeout, -11/-9 segfault — and, exactly like the tagged
  defaultdict, any unrecognized code is classified SUSPICIOUS with a
  warning. Optional sibling ``<file>.spans`` files (``{"version": 1,
  "spans": {<generated function name>: [start, end]}}``, keyed by the
  generated function names, lines indexing the *mutated* file) give
  best-effort line numbers; a missing, wrong-version or malformed spans
  file only means null lines. The same generated source and span index
  also yield an exact per-mutant original-vs-mutated unified diff: the
  read-only reconstruction tagged mutmut 3.8.1 ``show`` performs (read
  both generated functions out of the mutated file by span, rename both
  to the original function name, then ``difflib.unified_diff``) is
  reproduced with the stdlib alone and verified byte-identical against
  the tagged implementation over a real 402-mutant artifact — every
  mutant through the tagged reader, and a sample including every class
  method re-verified through the tagged ``mutmut show`` CLI.
  A mutant whose span pair is missing, whose generated source is
  absent, whose span index does not match the file (the first line of
  each span must name the expected generated function) or whose
  snippet or diff exceeds the size bounds gets a null diff, never a
  guessed one; generated sources are read as text only and never
  executed. An optional ``mutmut-stats.json`` sidecar (written by the
  tagged release at the mutants root) adds per-mutant test
  associations: its ``tests_by_mangled_function_name`` is indexed by
  the mutant key without the ``__mutmut_N`` suffix, a missing function
  means unknown (null), never zero tests — an empty list stays an
  empty list — and associations whose recorded ``function_hashes``
  entry disagrees with the meta file's ``hash_by_function_name`` are
  withheld as stale (null). When the directory has no meta files, an
  exported ``mutmut-cicd-stats.json`` (also accepted directly as
  ``--input``) provides aggregate-only metrics: the tagged export omits
  ``not_checked`` and ``caught_by_type_check`` while ``total`` still
  counts them, so the itemized counters may legitimately sum below
  ``total`` — the non-negative remainder is attributed to other with a
  warning, and an exact sum is required only when those keys are
  present. Absent data is an error, never a fabricated report.

The normalized payload injected into the template is exactly::

    {"tool": str, "scope": str, "source": str,
     "metrics": {"total": int|None, "killed": int|None, "lived": int|None,
                 "not_covered": int|None, "other": int|None,
                 "efficacy": float|None, "coverage": float|None},
     "warnings": [str],
     "mutations": [{"file": str, "line": int|None, "column": int|None,
                    "type": str, "status": str, "id": str|None}]}

For ``--tool mutmut`` with meta files, each mutation record
additionally carries two optional fields — Gremlins records and the
aggregate-only stats path keep exactly the six keys above::

    "diff": str|None    exact original-vs-mutated unified diff, the
                        same text tagged mutmut 3.8.1 ``show`` prints;
                        null means unverified, "" means verified with
                        no textual difference
    "tests": [str]|None associated test ids from mutmut-stats.json;
                        null means the association is unknown, []
                        means the stats recorded no tests

Statuses beyond KILLED/LIVED/NOT_COVERED keep short descriptive names
(SKIPPED, TIMEOUT, NOT_VIABLE, ...) — the template renders them with the
neutral OTHER badge — and only truly unrecognized values become OTHER.

Warnings are two-tier: metric and fidelity warnings are always emitted
first and can never be pushed out of the bounded list by floods of
low-priority scan notes (skipped symlinks, span-file problems,
suspicious file names), which are grouped into single warnings and fill
only the remaining slots.

Template contract: ``scripts/mutation_report_template.html`` must contain
a single literal ``__MUTATION_DATA__`` placeholder inside a
``<script id="mutation-data" type="application/json">`` element; only that
placeholder is substituted. Nothing else is interpolated into the HTML:
the payload is serialized with ``json.dumps`` (ASCII-only) and every
``<``, ``>`` and ``&`` is escaped as ``\\u003c``/``\\u003e``/``\\u0026``
(and non-ASCII as ``\\uXXXX``, which also covers U+2028/U+2029), so a
``</script>`` sequence inside mutation data can never break out of the
script element. The template's other literal use of the placeholder (its
own unfilled-template fallback check) is deliberately left untouched.

The output HTML is created exclusively with mode 0600: the destination
must not exist, its parent directory must (none is created), nothing is
overwritten, and a failed write removes only the partial file this
invocation created. A destination under the git-ignored ``.context/`` is
recommended. All diagnostics are bounded: no input contents are echoed
and every message is capped.

Exit status reflects the conversion, not the mutation results (surviving
mutants are not a tool failure): 0 only when the HTML was written; 1 on
invalid input, template contract violations or write failures; 2 for CLI
usage errors.
"""

import argparse
import ast
import io
import json
import os
import re
import stat
import sys
import tokenize
from difflib import unified_diff

PROG = "mutation-report"

# Bounds so pathological inputs can never flood stdout or memory.
MAX_INPUT_BYTES = 256 * 1024 * 1024
MAX_TEMPLATE_BYTES = 16 * 1024 * 1024
MAX_MUTATION_RECORDS = 200000
MAX_STR_CHARS = 512
MAX_WARNING_CHARS = 400
MAX_WARNINGS = 50
EXCERPT_CHARS = 300
# Bounds for the optional per-mutant enrichment: the generated source
# is read once per meta file (never per mutant), each function snippet
# and each diff are capped, and test association lists are capped with
# a warning — anything over a bound degrades to null, never a guess.
MAX_SOURCE_BYTES = 32 * 1024 * 1024
MAX_SPAN_LINES = 2000
MAX_DIFF_LINES = 400
MAX_DIFF_CHARS = 20000
MAX_TESTS_PER_MUTANT = 100

PLACEHOLDER = "__MUTATION_DATA__"
STATS_FILE_NAME = "mutmut-cicd-stats.json"
TESTS_STATS_FILE_NAME = "mutmut-stats.json"
# The class-method separator mutmut 3.8.1 embeds in generated names
# (U+01C1, "ǁ"), from the tagged trampoline_templates module.
CLASS_NAME_SEPARATOR = "ǁ"
DEFAULT_TEMPLATE = os.path.join(
    os.path.dirname(os.path.abspath(__file__)), "mutation_report_template.html"
)

# Gremlins v0.6.0 mutator.Status.String() values (verified against the
# tagged release source); anything else is preserved as OTHER.
_GREMLINS_STATUS = {
    "KILLED": "KILLED",
    "LIVED": "LIVED",
    "NOT COVERED": "NOT_COVERED",
    "NOT VIABLE": "NOT_VIABLE",
    "TIMED OUT": "TIMED_OUT",
    "SKIPPED": "SKIPPED",
    "RUNNABLE": "RUNNABLE",
}

# mutmut 3.8.1 status_by_exit_code (verified against the tagged release):
# codes missing from this table are classified SUSPICIOUS, exactly like
# the tagged defaultdict fallback, instead of a generic OTHER bucket.
_MUTMUT_STATUS = {
    0: "LIVED",
    1: "KILLED",
    3: "KILLED",
    5: "NO_TESTS",
    33: "NO_TESTS",
    2: "CHECK_INTERRUPTED",
    34: "SKIPPED",
    35: "SUSPICIOUS",
    36: "TIMEOUT",
    37: "TYPECHECK_CAUGHT",
    24: "TIMEOUT",
    -24: "TIMEOUT",
    152: "TIMEOUT",
    255: "TIMEOUT",
    -11: "SEGFAULT",
    -9: "SEGFAULT",
}

# Tagged save_cicd_stats export fields, verified verbatim: killed,
# survived, total, no_tests, skipped, suspicious, timeout,
# check_was_interrupted_by_user, segfault. The export omits not_checked
# and caught_by_type_check even though Stat.total counts them, so those
# two Stat fields are also recognized when an exporter includes them.
_STATS_FIELDS = {
    "killed": "killed",
    "survived": "lived",
    "total": "total",
    "no_tests": "no_tests",
    "skipped": "skipped",
    "suspicious": "suspicious",
    "timeout": "timeout",
    "check_was_interrupted_by_user": "interrupted",
    "segfault": "segfault",
    "not_checked": "not_checked",
    "caught_by_type_check": "typecheck",
}
_STATS_OTHER_BUCKETS = (
    "no_tests", "skipped", "suspicious", "timeout", "interrupted",
    "segfault", "not_checked", "typecheck",
)


class ReportError(Exception):
    """Bounded, user-facing conversion failure (never a tool failure)."""


def _excerpt(text, limit=EXCERPT_CHARS):
    """Bound a diagnostic string to a single short line."""
    text = " ".join(str(text).split())
    if len(text) <= limit:
        return text
    return "%s [+%d more chars]" % (text[:limit], len(text) - limit)


class Warnings:
    """Two-tier, bounded warning collector.

    High-priority warnings carry metric and fidelity information; they
    are emitted first and can never be pushed out by floods of
    low-priority scan noise, which the parsers group into single
    warnings and which fill only the slots the high tier leaves.
    """

    def __init__(self):
        self.high = []
        self.low = []

    def add(self, message, high=False):
        target = self.high if high else self.low
        if len(target) < MAX_WARNINGS:
            target.append(_excerpt(message, MAX_WARNING_CHARS))

    @property
    def items(self):
        kept_high = min(len(self.high), MAX_WARNINGS)
        kept_low = min(len(self.low), max(MAX_WARNINGS - kept_high, 0))
        dropped = (len(self.high) - kept_high) + (len(self.low) - kept_low)
        collected = self.high[:kept_high] + self.low[:kept_low]
        if dropped:
            collected.append("%d additional warning(s) suppressed" % dropped)
        return collected

    def extend_truncated(self, count):
        self.add(
            "%d input string(s) longer than %d characters were truncated "
            "in this report" % (count, MAX_STR_CHARS),
            high=True,
        )

    def extend_null_efficacy(self):
        self.add(
            "no tested mutants (killed+lived=0): efficacy cannot be "
            "computed and is shown as null",
            high=True,
        )


class _ScanNotes:
    """Grouped counters for low-priority scan diagnostics (never fatal)."""

    def __init__(self):
        self.symlinks = []
        self.nonregular = []
        self.span_symlinks = []
        self.span_nonregular = []
        self.span_unreadable = []
        self.span_bad_version = []
        self.span_bad_shape = []
        self.span_bad_entries = []
        self.source_symlinks = []
        self.source_nonregular = []
        self.source_missing = []
        self.source_unreadable = []
        self.source_too_large = []
        self.diff_span = []
        self.diff_stale = []
        self.span_oversize = []
        self.diff_oversize = []
        self.stats_multiple = []
        self.tests_bad_entries = []

    @staticmethod
    def _line(entries, headline, fmt=str):
        shown = ", ".join(fmt(entry) for entry in entries[:2])
        more = "" if len(entries) <= 2 else " (+%d more)" % (len(entries) - 2)
        return "%s (%s%s)" % (headline, _excerpt(shown, 200), more)

    def emit(self, warnings):
        groups = (
            (self.symlinks,
             "skipped %d symlink(s) in the input tree; their contents are "
             "never read", str),
            (self.nonregular,
             "skipped %d non-regular file(s) in the input tree", str),
            (self.span_symlinks,
             "skipped %d symlinked span file(s); those lines stay null",
             str),
            (self.span_nonregular,
             "skipped %d span path(s) that are not regular files", str),
            (self.span_unreadable,
             "treated %d span file(s) as absent after a read or parse "
             "failure, the way tagged mutmut degrades",
             lambda item: "%s (%s)" % (item[0], _excerpt(item[1], 80))),
            (self.span_bad_version,
             "treated %d span file(s) as absent because their version is "
             "not 1",
             lambda item: "%s (version %s)" % (item[0], item[1])),
            (self.span_bad_shape,
             "treated %d span file(s) as absent: not the tagged "
             "{version, spans} JSON object", str),
            (self.source_symlinks,
             "skipped %d symlinked generated source file(s); their diffs "
             "stay null", str),
            (self.source_nonregular,
             "skipped %d generated source path(s) that are not regular "
             "files; their diffs stay null", str),
            (self.source_missing,
             "%d meta file(s) have no generated source file next to them; "
             "those diffs stay null", str),
            (self.source_unreadable,
             "treated %d generated source file(s) as absent after a read "
             "or decode failure; those diffs stay null",
             lambda item: "%s (%s)" % (item[0], _excerpt(item[1], 80))),
            (self.source_too_large,
             "skipped %d generated source file(s) over the size limit; "
             "those diffs stay null (sizes shown per file)",
             lambda item: "%s (%d bytes, over %d)" % (
                 item[0], item[1], MAX_SOURCE_BYTES)),
        )
        for entries, headline, fmt in groups:
            if entries:
                warnings.add(
                    self._line(entries, headline % len(entries), fmt),
                    high=False,
                )
        for entries, headline, fmt in (
            (self.span_bad_entries,
             "ignored %d malformed span entries",
             lambda item: "%s: %d bad" % (item[0], item[1])),
            (self.diff_span,
             "withheld %d diff(s) for mutant key(s) without a usable "
             "span pair",
             lambda item: "%s: %d mutant(s)" % (item[0], item[1])),
            (self.diff_stale,
             "withheld %d diff(s) whose span index does not match the "
             "generated source at the expected generated function name "
             "(stale index)",
             lambda item: "%s: %d mutant(s)" % (item[0], item[1])),
            (self.span_oversize,
             "withheld %d diff(s) whose span snippet exceeds the "
             + str(MAX_SPAN_LINES) + "-line snippet bound",
             lambda item: "%s: %d mutant(s)" % (item[0], item[1])),
            (self.diff_oversize,
             "withheld %d diff(s) over the " + str(MAX_DIFF_LINES)
             + "-line or " + str(MAX_DIFF_CHARS) + "-char diff bound",
             lambda item: "%s: %d mutant(s)" % (item[0], item[1])),
            (self.tests_bad_entries,
             "ignored %d malformed tests_by_mangled_function_name "
             "entries",
             lambda item: "%s: %d bad" % (item[0], item[1])),
        ):
            if entries:
                total = sum(count for _, count in entries)
                warnings.add(
                    self._line(entries, headline % total, fmt),
                    high=False,
                )
        for entries, headline in (
            (self.stats_multiple,
             "found several mutmut-stats.json sidecars; using the first "
             "in scan order"),
        ):
            if entries:
                warnings.add(
                    self._line(entries, headline, str), high=False,
                )


def _is_int(value):
    """True for real JSON integers (bool is an int subclass: excluded)."""
    return isinstance(value, int) and not isinstance(value, bool)


def _bounded_str(value, truncated):
    """Return the payload-safe rendering of a string plus truncation flag."""
    text = str(value)
    if len(text) > MAX_STR_CHARS:
        truncated[0] += 1
        text = text[:MAX_STR_CHARS] + " [+truncated]"
    return text


def _suspicious_name(name):
    """True for absolute paths or names containing a '..' segment."""
    return os.path.isabs(name) or ".." in name.replace("\\", "/").split("/")


def _safe_name(name, index):
    """Validate a report-supplied file name: data-only, never opened."""
    if not isinstance(name, str) or not name:
        raise ReportError(
            "file entry %d has an invalid file_name (expected a non-empty "
            "string)" % index
        )
    return name


def _load_json_file(path, what, max_bytes=MAX_INPUT_BYTES):
    """Read and parse a JSON file with bounded, graceful failures."""
    try:
        if os.path.isdir(path):
            raise ReportError("%s is a directory, not a %s file" % (path, what))
        info = os.stat(path)
    except ReportError:
        raise
    except OSError as exc:
        raise ReportError("cannot access %s %s: %s" % (what, path, exc))
    if not stat.S_ISREG(info.st_mode):
        raise ReportError("%s %s is not a regular file" % (what, path))
    if info.st_size > max_bytes:
        raise ReportError(
            "%s %s is %d bytes, over the %d byte limit"
            % (what, path, info.st_size, max_bytes)
        )
    try:
        with open(path, "rb") as handle:
            raw = handle.read(max_bytes + 1)
    except OSError as exc:
        raise ReportError("cannot read %s %s: %s" % (what, path, exc))
    if len(raw) > max_bytes:
        raise ReportError(
            "%s %s exceeds the %d byte limit" % (what, path, max_bytes)
        )
    try:
        return json.loads(raw.decode("utf-8"))
    except (ValueError, UnicodeDecodeError) as exc:
        raise ReportError("%s %s is not valid JSON: %s" % (what, path, exc))


def _ratio(numerator, denominator):
    """Percentage ratio rounded for display, or None when undefined."""
    if denominator <= 0:
        return None
    return round(numerator * 100.0 / denominator, 2)


def _compare_ratio(reported, recomputed, warnings, label, formula):
    """Warn when a reported ratio disagrees with the recomputed one."""
    if not isinstance(reported, (int, float)) or isinstance(reported, bool):
        return
    if recomputed is None or abs(reported - recomputed) <= 0.01:
        return
    warnings.add(
        "reported %s=%s does not match recomputed %s (%s); the recomputed "
        "value is used" % (label, reported, recomputed, formula),
        high=True,
    )


def _metrics(counts, warnings, coverage=None):
    """Assemble the exact metrics object from recomputed counts."""
    total = counts.get("total", 0)
    killed = counts.get("KILLED", 0)
    lived = counts.get("LIVED", 0)
    not_covered = counts.get("NOT_COVERED", 0)
    other = total - killed - lived - not_covered
    efficacy = _ratio(killed, killed + lived)
    if efficacy is None:
        warnings.extend_null_efficacy()
    return {
        "total": total,
        "killed": killed,
        "lived": lived,
        "not_covered": not_covered,
        "other": max(other, 0),
        "efficacy": efficacy,
        "coverage": coverage,
    }


def parse_gremlins(path):
    """Parse a Gremlins v0.6.0 JSON report into a normalized payload."""
    warnings = Warnings()
    data = _load_json_file(path, "gremlins report")
    if not isinstance(data, dict):
        raise ReportError(
            "gremlins report must be a JSON object, found %s"
            % type(data).__name__
        )
    files = data.get("files")
    if not isinstance(files, list):
        raise ReportError("gremlins report has no 'files' list")
    truncated = [0]
    counts = {"total": 0, "KILLED": 0, "LIVED": 0, "NOT_COVERED": 0}
    other_status = {}
    unknown_status = {}
    suspicious = []
    mutations = []
    for index, entry in enumerate(files):
        if index >= MAX_MUTATION_RECORDS:
            raise ReportError(
                "gremlins report exceeds the %d file entry limit"
                % MAX_MUTATION_RECORDS
            )
        if not isinstance(entry, dict):
            raise ReportError("file entry %d is not an object" % index)
        name = _safe_name(entry.get("file_name"), index)
        if _suspicious_name(name):
            suspicious.append(name)
        records = entry.get("mutations")
        if not isinstance(records, list):
            raise ReportError(
                "file entry %d (%s) has no 'mutations' list"
                % (index, _excerpt(name))
            )
        for record in records:
            if not isinstance(record, dict):
                raise ReportError(
                    "malformed mutation record in %s: not an object"
                    % _excerpt(name)
                )
            status_raw = record.get("status")
            if not isinstance(status_raw, str):
                raise ReportError(
                    "malformed mutation record in %s: missing or non-string "
                    "status" % _excerpt(name)
                )
            mut_type = record.get("type")
            if not isinstance(mut_type, str):
                raise ReportError(
                    "malformed mutation record in %s: missing or non-string "
                    "type" % _excerpt(name)
                )
            status = _GREMLINS_STATUS.get(status_raw.strip().upper())
            if status is None:
                status = "OTHER"
                unknown_status[status_raw] = unknown_status.get(status_raw, 0) + 1
            counts["total"] += 1
            if counts["total"] > MAX_MUTATION_RECORDS:
                raise ReportError(
                    "gremlins report exceeds the %d mutation record limit"
                    % MAX_MUTATION_RECORDS
                )
            if status in counts:
                counts[status] += 1
            else:
                other_status[status] = other_status.get(status, 0) + 1
            line = record.get("line")
            column = record.get("column")
            for label, value in (("line", line), ("column", column)):
                if value is not None and (not _is_int(value) or value < 0):
                    raise ReportError(
                        "malformed mutation record in %s: %s is not a "
                        "positive integer" % (_excerpt(name), label)
                    )
            mutations.append(
                {
                    "file": _bounded_str(name, truncated),
                    "line": line,
                    "column": column,
                    "type": _bounded_str(mut_type, truncated),
                    "status": status,
                    "id": None,
                }
            )
    if counts["total"] == 0:
        raise ReportError(
            "gremlins report enumerates 0 mutation records; refusing to "
            "generate an empty report — check the unleash scope instead of "
            "trusting the headline counters"
        )
    module = data.get("go_module")
    if not isinstance(module, str) or not module:
        module = path
    scope = _bounded_str(_excerpt(module, 120), truncated)
    tested = counts["KILLED"] + counts["LIVED"]
    not_covered = counts["NOT_COVERED"]
    not_viable = other_status.get("NOT_VIABLE", 0)
    runnable = other_status.get("RUNNABLE", 0)
    # Coverage per the tagged v0.6.0 formulas: (killed+lived) over its
    # own denominator, or the dry-run runnable formula when nothing
    # was tested but mutants are runnable.
    if tested > 0:
        coverage = _ratio(tested, tested + not_covered)
        coverage_formula = "(killed+lived)/(killed+lived+not_covered)"
    elif runnable > 0:
        coverage = _ratio(runnable, runnable + not_covered)
        coverage_formula = "runnable/(runnable+not_covered) (dry-run semantics)"
        warnings.add(
            "no tested mutants (killed+lived=0) but %d RUNNABLE record(s): "
            "coverage follows the gremlins dry-run formula, runnable/"
            "(runnable+not_covered)" % runnable,
            high=True,
        )
    elif not_covered > 0:
        coverage = 0.0
        coverage_formula = "(killed+lived)/(killed+lived+not_covered)"
    else:
        coverage = None
        coverage_formula = "(killed+lived)/(killed+lived+not_covered)"
        warnings.add(
            "coverage cannot be computed (no tested, runnable or "
            "not-covered mutants); shown as null",
            high=True,
        )
    # Cross-check the headline counters against the tagged formulas.
    expected_total = tested + not_viable
    reported_total = data.get("mutants_total")
    if _is_int(reported_total):
        if reported_total == expected_total and reported_total != counts["total"]:
            warnings.add(
                "mutants_total=%d counts killed+lived+not_viable (the "
                "gremlins v0.6.0 headline), while %d mutation records were "
                "enumerated (%d killed, %d lived, %d not_viable, %d "
                "not_covered, %d other); metrics here are recomputed from "
                "the enumerated records"
                % (reported_total, counts["total"], counts["KILLED"],
                   counts["LIVED"], not_viable, not_covered,
                   counts["total"] - tested - not_covered),
                high=True,
            )
        elif reported_total == counts["total"] and reported_total != expected_total:
            warnings.add(
                "mutants_total=%d matches the %d enumerated records but not "
                "the killed+lived+not_viable=%d headline formula; metrics "
                "are recomputed from the enumerated records"
                % (reported_total, counts["total"], expected_total),
                high=True,
            )
        elif reported_total != expected_total and reported_total != counts["total"]:
            warnings.add(
                "mutants_total=%d disagrees with the %d enumerated mutation "
                "records and the killed+lived+not_viable=%d headline "
                "formula; metrics are recomputed from the enumerated records"
                % (reported_total, counts["total"], expected_total),
                high=True,
            )
    for key, label, recomputed in (
        ("mutants_killed", "mutants_killed", counts["KILLED"]),
        ("mutants_lived", "mutants_lived", counts["LIVED"]),
        ("mutants_not_covered", "mutants_not_covered", not_covered),
        ("mutants_not_viable", "mutants_not_viable", not_viable),
    ):
        reported = data.get(key)
        if _is_int(reported) and reported != recomputed:
            warnings.add(
                "reported %s=%d does not match the %d records recomputed "
                "from files.mutations; the recomputed value is used"
                % (label, reported, recomputed),
                high=True,
            )
    _compare_ratio(
        data.get("test_efficacy"),
        _ratio(counts["KILLED"], tested),
        warnings,
        "test_efficacy",
        "killed/(killed+lived)",
    )
    _compare_ratio(
        data.get("mutations_coverage"),
        coverage,
        warnings,
        "mutations_coverage",
        coverage_formula,
    )
    for status, number in unknown_status.items():
        warnings.add(
            "unknown mutation status %s on %d record(s); preserved as OTHER"
            % (_excerpt(status, 80), number),
            high=True,
        )
    for status, reason in (
        ("NOT_VIABLE", "gremlins could not apply them"),
        ("TIMED_OUT", "gremlins timed them out"),
        ("SKIPPED", "gremlins skipped them"),
        ("RUNNABLE", "gremlins dry-run: enumerated but never run"),
    ):
        number = other_status.get(status, 0)
        if number:
            warnings.add(
                "%d mutant(s) with status %s (%s); counted under other"
                % (number, status, reason),
                high=True,
            )
    if suspicious:
        examples = ", ".join(_excerpt(item, 60) for item in suspicious[:2])
        more = "" if len(suspicious) <= 2 else " (+%d more)" % (len(suspicious) - 2)
        warnings.add(
            "%d file entry name(s) look suspicious (absolute paths or "
            "containing '..'; for example %s%s); they are shown as data "
            "only and never read from disk"
            % (len(suspicious), _excerpt(examples, 200), more),
            high=False,
        )
    if truncated[0]:
        warnings.extend_truncated(truncated[0])
    metrics = _metrics(counts, warnings, coverage=coverage)
    return {
        "tool": "gremlins",
        "scope": scope,
        "source": _excerpt(path, MAX_STR_CHARS),
        "metrics": metrics,
        "warnings": warnings.items,
        "mutations": mutations,
    }


def _generated_mutant_name(key):
    """The generated-function tail of a mutmut 3.8.1 mutant key.

    Keys are ``<module.dots>.<generated function name>`` where the
    generated name starts with ``x_`` (plain functions) or ``xǁ`` (class
    methods, ``ǁ`` = U+01C1) — e.g. ``scripts.calc.x_main__mutmut_1`` or
    ``pkg.mod.xǁFooǁbar__mutmut_3``. Scanning the dot parts from the end
    finds the generated name even when module parts start with ``x_``
    themselves; the name is exactly what a ``.spans`` file is keyed by.
    """
    for part in reversed(key.split(".")):
        if part.startswith("x_") or part.startswith("xǁ"):
            return part
    return None


def _load_spans(meta_path, root, notes):
    """Optional generated-name -> (start, end) line map for one source file.

    Tagged mutmut 3.8.1 writes ``mutants/<source-path>.spans`` as
    ``{"version": 1, "spans": {<generated function name>: [start, end]}}``
    (1-based, inclusive, indexing the *mutated* file). A missing file, a
    version other than 1 or an unreadable file means "no spans" — the
    same degradation the tagged loader performs — and entries are
    validated individually so one malformed value cannot drop the rest.
    Only the start line feeds the payload's best-effort ``line`` field,
    exactly as before; both values feed the optional diff verification.
    """
    candidate = meta_path[: -len(".meta")] + ".spans"
    rel = os.path.relpath(candidate, root)
    if os.path.islink(candidate):
        notes.span_symlinks.append(rel)
        return {}
    try:
        info = os.stat(candidate)
    except OSError:
        return {}
    if not stat.S_ISREG(info.st_mode):
        notes.span_nonregular.append(rel)
        return {}
    try:
        raw = _load_json_file(candidate, "mutmut spans")
    except ReportError as exc:
        notes.span_unreadable.append((rel, exc))
        return {}
    if not isinstance(raw, dict):
        notes.span_bad_shape.append(rel)
        return {}
    version = raw.get("version")
    if not (_is_int(version) and version == 1):
        notes.span_bad_version.append((rel, version))
        return {}
    spans_map = raw.get("spans")
    if not isinstance(spans_map, dict):
        notes.span_bad_shape.append(rel)
        return {}
    spans = {}
    bad_entries = 0
    for name, value in spans_map.items():
        if (
            isinstance(name, str)
            and isinstance(value, list)
            and len(value) == 2
            and _is_int(value[0])
            and _is_int(value[1])
            and value[0] >= 1
        ):
            spans[name] = (value[0], value[1])
        else:
            bad_entries += 1
    if bad_entries:
        notes.span_bad_entries.append((rel, bad_entries))
    return spans


def _load_generated_source(meta_path, root, notes):
    """The mutated source lines for one meta file, or None.

    Tagged mutmut writes the generated mutants next to the meta file:
    ``mutants/<source-path>.meta`` describes ``mutants/<source-path>``.
    The file is read once per meta file (never once per mutant), with
    the same never-follow-symlinks, regular-files-only, bounded-size
    policy as the spans loader, and is decoded as text — never
    executed. Missing, unreadable or oversized sources only mean null
    diffs for that file's mutants.
    """
    candidate = meta_path[: -len(".meta")]
    rel = os.path.relpath(candidate, root)
    if os.path.islink(candidate):
        notes.source_symlinks.append(rel)
        return None
    try:
        info = os.stat(candidate)
    except OSError:
        notes.source_missing.append(rel)
        return None
    if not stat.S_ISREG(info.st_mode):
        notes.source_nonregular.append(rel)
        return None
    if info.st_size > MAX_SOURCE_BYTES:
        notes.source_too_large.append((rel, info.st_size))
        return None
    try:
        with open(candidate, "rb") as handle:
            raw = handle.read(MAX_SOURCE_BYTES + 1)
    except OSError as exc:
        notes.source_unreadable.append((rel, exc))
        return None
    if len(raw) > MAX_SOURCE_BYTES:
        notes.source_too_large.append((rel, len(raw)))
        return None
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError as exc:
        notes.source_unreadable.append((rel, exc))
        return None
    # Mirror a text-mode read (universal newlines) so line numbers match
    # what the tagged reader would see in the same file.
    return text.replace("\r\n", "\n").replace("\r", "\n").split("\n")


# Python 3.12+ tokenizes f-strings into start/middle/end tokens.
_FSTRING_START = getattr(tokenize, "FSTRING_START", None)
_FSTRING_END = getattr(tokenize, "FSTRING_END", None)


def _string_interior_rows(text):
    """1-based rows inside multi-line string literals, or None.

    Tagged mutmut re-renders a class method one indent level shallower
    (libCST re-computes statement indentation at the new nesting), but
    lines inside a multi-line string literal keep their original
    columns. This reproduces that rule with stdlib ``tokenize`` only:
    every row strictly after the first row of a multi-line STRING token
    (or of a FSTRING_START..FSTRING_END block, on Python 3.12+) keeps
    its raw indentation. None means the text does not tokenize, which
    the caller treats as an unverified (stale) span.
    """
    keep = set()
    source = text if text.endswith("\n") else text + "\n"
    fstring_rows = None
    try:
        for tok in tokenize.generate_tokens(io.StringIO(source).readline):
            if tok.type == tokenize.STRING and tok.start[0] != tok.end[0]:
                keep.update(range(tok.start[0] + 1, tok.end[0] + 1))
            elif (
                _FSTRING_START is not None
                and tok.type == _FSTRING_START
                and fstring_rows is None
            ):
                fstring_rows = tok.start[0]
            elif _FSTRING_END is not None and tok.type == _FSTRING_END:
                if fstring_rows is not None:
                    keep.update(range(fstring_rows + 1, tok.end[0] + 1))
                    fstring_rows = None
    except (tokenize.TokenError, SyntaxError, ValueError):
        return None
    return keep


def _generated_snippet(generated_name, spans, source_lines):
    """(renamed function text, failure reason or None) for one span.

    Follows the tagged 3.8.1 ``show`` reconstruction: read the span
    lines exactly as written, ``str.strip()`` them (the tagged reader
    parses the function standalone and strips the rendered code),
    verify the first line really is ``def <generated-name>(`` or
    ``async def <generated-name>(`` — the staleness and key/file check;
    a span that points anywhere else is stale, never trusted — then
    rename the function to the original name and, for class methods
    (``xǁClassǁmethod``), shift every line left by the method's indent
    the way the tagged libCST re-render does, keeping multi-line string
    interiors untouched.
    """
    span = spans.get(generated_name)
    if span is None:
        return None, "span"
    start, end = span
    if end < start or end > len(source_lines):
        return None, "stale"
    if end - start + 1 > MAX_SPAN_LINES:
        return None, "span_oversize"
    text = "\n".join(source_lines[start - 1 : end])
    stripped = text.strip()
    match = re.match(
        r"(?:async[ \t]+)?def[ \t]+(%s)[ \t]*\(" % re.escape(generated_name),
        stripped,
    )
    if match is None:
        return None, "stale"
    # A span whose text is not a standalone function (truncated body,
    # mid-function start) also fails the tagged reader's own index
    # path with a parser error; refuse instead of guessing. Genuine
    # generated mutants always parse.
    try:
        ast.parse(stripped)
    except (SyntaxError, ValueError):
        return None, "stale"
    mangled = generated_name.partition("__mutmut_")[0]
    if CLASS_NAME_SEPARATOR in mangled:
        indent = ""
        for raw_line in text.split("\n"):
            if raw_line.strip():
                indent = re.match(r"[ \t]*", raw_line).group(0)
                break
        if not indent:
            return None, "stale"
        keep = _string_interior_rows(stripped)
        if keep is None:
            return None, "stale"
        body = stripped.split("\n")
        stripped = "\n".join(
            line
            if row in keep or not line.startswith(indent)
            else line[len(indent) :]
            for row, line in enumerate(body, start=1)
        )
    if CLASS_NAME_SEPARATOR in mangled:
        common = mangled[mangled.rindex(CLASS_NAME_SEPARATOR) + 1 :]
    else:
        common = mangled[2:]
    return (
        stripped[: match.start(1)] + common + stripped[match.end(1) :],
        None,
    )


def _mutant_diff(tail, spans, source_lines, source_file, orig_cache):
    """(exact unified diff or None, failure reason or None).

    Reproduces the tagged 3.8.1 ``show`` diff byte for byte: both the
    ``__mutmut_orig`` and the ``__mutmut_N`` spans are read out of the
    generated file, renamed to the original function name and compared
    with ``difflib.unified_diff`` (``lineterm=""``, both file labels
    the source path, joined with newlines). ``orig_cache`` memoizes the
    per-function original snippet so a function with many mutants
    parses it once per meta file. An empty string is a verified diff
    with no textual difference; None is unverified, never guessed. The
    one known cosmetic deviation: for sources indented in other than
    4-space steps the tagged libCST re-render can shift continuation
    lines differently (both diff sides equally); every real artifact
    checked so far uses 4-space indentation.
    """
    if tail is None:
        return None, "span"
    mangled, sep, number = tail.partition("__mutmut_")
    if not mangled or not sep or not number.isdigit():
        return None, "span"
    if mangled not in orig_cache:
        orig_cache[mangled] = _generated_snippet(
            mangled + "__mutmut_orig", spans, source_lines
        )
    original, reason = orig_cache[mangled]
    if reason is not None:
        return None, reason
    mutant, reason = _generated_snippet(tail, spans, source_lines)
    if reason is not None:
        return None, reason
    diff = "\n".join(
        unified_diff(
            original.split("\n"),
            mutant.split("\n"),
            fromfile=source_file,
            tofile=source_file,
            lineterm="",
        )
    )
    if diff.count("\n") + 1 > MAX_DIFF_LINES or len(diff) > MAX_DIFF_CHARS:
        return None, "diff_oversize"
    return diff, None


def _load_tests_stats(paths, root, notes):
    """(status, tests_map, function_hashes) for the optional sidecar.

    The tagged release writes ``mutants/mutmut-stats.json`` with
    ``tests_by_mangled_function_name`` (mangled, module-qualified
    function keys — a mutant key minus its ``__mutmut_N`` suffix — to
    test id lists) and ``function_hashes`` for staleness checks. The
    sidecar is optional: "absent" or an unusable file only means null
    test associations; entries are validated individually so one
    malformed value cannot drop the rest. Nothing here is fatal and
    the file is never executed.
    """
    if not paths:
        return "absent", None, None
    rel = os.path.relpath(paths[0], root)
    if len(paths) > 1:
        notes.stats_multiple.append(
            "%d sidecar(s), using %s" % (len(paths), rel)
        )
    try:
        data = _load_json_file(paths[0], "mutmut stats sidecar")
    except ReportError as exc:
        return ("bad", exc), None, None
    if not isinstance(data, dict):
        return ("bad", "not a JSON object"), None, None
    raw_map = data.get("tests_by_mangled_function_name")
    if not isinstance(raw_map, dict):
        return ("bad", "no tests_by_mangled_function_name map"), None, None
    tests_map = {}
    bad_entries = 0
    for name, value in raw_map.items():
        if (
            isinstance(name, str)
            and name
            and isinstance(value, list)
            and all(isinstance(item, str) for item in value)
        ):
            tests_map[name] = value
        else:
            bad_entries += 1
    if bad_entries:
        notes.tests_bad_entries.append((rel, bad_entries))
    hashes = data.get("function_hashes")
    if not isinstance(hashes, dict):
        hashes = None
    return "ok", tests_map, hashes


def _mutant_tests(key, tail, tests_map, tests_hashes, meta_hashes, truncated):
    """(bounded test id list or None, withheld, truncated-list flags).

    A missing ``tests_by_mangled_function_name`` entry means unknown
    (None) — never an empty list, which the sidecar records as a real
    ``[]``. When both the sidecar's ``function_hashes`` and the meta
    file's ``hash_by_function_name`` carry a function's hash and they
    disagree, the association is stale and withheld as None, exactly
    the way the tagged loader refuses to reuse stats across changed
    functions. Lists over the per-mutant bound are cut to a prefix
    and flagged.
    """
    if tests_map is None:
        return None, False, False
    base = key.partition("__mutmut_")[0]
    listed = tests_map.get(base)
    if listed is None:
        return None, False, False
    mangled = tail.partition("__mutmut_")[0] if tail else None
    if (
        tests_hashes is not None
        and meta_hashes is not None
        and mangled
        and tests_hashes.get(base) is not None
        and meta_hashes.get(mangled) is not None
        and tests_hashes[base] != meta_hashes[mangled]
    ):
        return None, True, False
    cut = len(listed) > MAX_TESTS_PER_MUTANT
    if cut:
        listed = listed[:MAX_TESTS_PER_MUTANT]
    return [_bounded_str(item, truncated) for item in listed], False, cut


def _mutant_status(code, unknown_codes):
    """Map one mutmut exit code to its status label (grouped warnings)."""
    if code is None:
        return "UNCHECKED"
    if _is_int(code):
        status = _MUTMUT_STATUS.get(code)
        if status is not None:
            return status
        unknown_codes[code] = unknown_codes.get(code, 0) + 1
        # Tagged mutmut classifies unknown exit codes as suspicious via
        # its defaultdict; reproduce that instead of a generic bucket.
        return "SUSPICIOUS"
    # Off-schema values are counted by the caller for a grouped warning.
    return "OTHER"


def _parse_stats_data(data):
    """Recognize the tagged mutmut-cicd-stats counters, or return None.

    The tagged ``save_cicd_stats`` export carries exactly ``killed``,
    ``survived``, ``total``, ``no_tests``, ``skipped``, ``suspicious``,
    ``timeout``, ``check_was_interrupted_by_user`` and ``segfault``; its
    ``total`` also counts the ``not_checked`` and ``caught_by_type_check``
    mutants the export omits, so ``total`` may exceed the itemized sum by
    a non-negative remainder — an exact sum is only required when those
    two keys are present (then every mutant is itemized).
    """
    if not isinstance(data, dict):
        return None
    buckets = {}
    recognized = False
    for key, value in data.items():
        bucket = _STATS_FIELDS.get(str(key).lower())
        if bucket is None:
            continue
        if not _is_int(value) or value < 0:
            raise ReportError(
                "stats counter %s must be a non-negative integer, found %s"
                % (key, _excerpt(value, 40))
            )
        buckets[bucket] = value
        recognized = True
    if not recognized or "killed" not in buckets or "lived" not in buckets:
        return None
    itemizes_omitted = "not_checked" in buckets or "typecheck" in buckets
    for bucket in _STATS_OTHER_BUCKETS:
        buckets.setdefault(bucket, 0)
    buckets.setdefault("not_covered", 0)
    itemized_sum = (
        buckets["killed"] + buckets["lived"]
        + sum(buckets[bucket] for bucket in _STATS_OTHER_BUCKETS)
    )
    total = buckets.get("total")
    if total is None:
        total = itemized_sum
        remainder = 0
    else:
        remainder = total - itemized_sum
        if remainder < 0 or (itemizes_omitted and remainder != 0):
            raise ReportError(
                "incoherent stats: counters sum to %d but total says %d"
                % (itemized_sum, total)
            )
    buckets["total"] = total
    buckets["remainder"] = remainder
    return buckets


def parse_mutmut(path):
    """Parse mutmut 3.8.1 artifacts (meta files, or the stats export)."""
    warnings = Warnings()
    if os.path.isfile(path):
        return _build_stats_payload(path, warnings)
    if not os.path.isdir(path):
        raise ReportError("mutmut input %s does not exist" % path)
    notes = _ScanNotes()
    metas = []
    stats_files = []
    tests_stats_files = []
    for dirpath, dirnames, filenames in os.walk(path, followlinks=False):
        dirnames.sort()
        for name in sorted(filenames):
            full = os.path.join(dirpath, name)
            if os.path.islink(full):
                notes.symlinks.append(os.path.relpath(full, path))
                continue
            if not os.path.isfile(full):
                notes.nonregular.append(os.path.relpath(full, path))
                continue
            if name.endswith(".meta"):
                metas.append(full)
            elif name == STATS_FILE_NAME:
                stats_files.append(full)
            elif name == TESTS_STATS_FILE_NAME:
                tests_stats_files.append(full)
    if not metas:
        if not stats_files:
            raise ReportError(
                "no mutmut data under %s: no *.meta files and no %s — "
                "refusing to fabricate a report" % (path, STATS_FILE_NAME)
            )
        return _build_stats_payload(stats_files[0], warnings)
    if len(metas) > MAX_MUTATION_RECORDS:
        raise ReportError(
            "mutmut input holds %d meta files, over the %d limit"
            % (len(metas), MAX_MUTATION_RECORDS)
        )
    return _build_meta_payload(path, metas, warnings, notes, tests_stats_files)


def _build_stats_payload(stats_path, warnings):
    """Aggregate-only payload from an exported mutmut-cicd-stats.json."""
    warnings.add(
        "aggregate-only metrics from %s: no per-mutant records exist, so "
        "the mutations table is empty" % STATS_FILE_NAME,
        high=True,
    )
    warnings.add(
        "mutmut results carry no coverage measurement; coverage is null",
        high=True,
    )
    data = _load_json_file(stats_path, "mutmut stats export")
    buckets = _parse_stats_data(data)
    if buckets is None:
        # A user may pass the per-test sidecar directly; name the
        # confusion instead of a generic schema error.
        looks_per_test = os.path.basename(stats_path) == TESTS_STATS_FILE_NAME or (
            isinstance(data, dict) and "tests_by_mangled_function_name" in data
        )
        if looks_per_test:
            raise ReportError(
                "%s is the per-test stats sidecar, not a %s aggregate "
                "export; pass the mutants/ directory holding the *.meta "
                "files instead" % (TESTS_STATS_FILE_NAME, STATS_FILE_NAME)
            )
        keys = sorted(str(key) for key in data) if isinstance(data, dict) else []
        raise ReportError(
            "unrecognized %s schema: expected counters such as killed/"
            "survived/total, found keys: %s"
            % (STATS_FILE_NAME, _excerpt(", ".join(keys[:10]) or "none", 120))
        )
    if isinstance(data, dict):
        unknown = [
            str(key) for key in data if str(key).lower() not in _STATS_FIELDS
        ]
        if unknown:
            warnings.add(
                "%s has unrecognized keys (%s); they were ignored"
                % (STATS_FILE_NAME, _excerpt(", ".join(unknown[:5]), 120)),
                high=True,
            )
    if buckets["remainder"]:
        warnings.add(
            "%s total=%d includes %d mutant(s) its exported counters do "
            "not itemize (save_cicd_stats omits not_checked and "
            "caught_by_type_check); counted under other"
            % (STATS_FILE_NAME, buckets["total"], buckets["remainder"]),
            high=True,
        )
    if buckets["total"] == 0:
        raise ReportError(
            "%s reports 0 mutants; refusing to generate an empty report"
            % STATS_FILE_NAME
        )
    counts = {
        "total": buckets["total"],
        "KILLED": buckets["killed"],
        "LIVED": buckets["lived"],
        "NOT_COVERED": buckets["not_covered"],
    }
    metrics = _metrics(counts, warnings, coverage=None)
    metrics["other"] = (
        sum(buckets[bucket] for bucket in _STATS_OTHER_BUCKETS)
        + buckets["remainder"]
    )
    return {
        "tool": "mutmut",
        "scope": _excerpt(stats_path, MAX_STR_CHARS),
        "source": "%s (aggregate only)" % STATS_FILE_NAME,
        "metrics": metrics,
        "warnings": warnings.items,
        "mutations": [],
    }


def _build_meta_payload(root, metas, warnings, notes, tests_stats_paths):
    """Full payload from per-source-file *.meta artifacts."""
    warnings.add(
        "mutmut 3.8.1 meta files do not record mutation operator types; "
        "the type field is generic ('mutmut')",
        high=True,
    )
    warnings.add(
        "mutmut results carry no coverage measurement; coverage is null",
        high=True,
    )
    truncated = [0]
    counts = {"total": 0, "KILLED": 0, "LIVED": 0, "NOT_COVERED": 0}
    status_extra = {}
    unknown_codes = {}
    malformed_values = 0
    spanned_lines = 0
    span_misses = 0
    diff_verified = 0
    tests_associated = 0
    tests_withheld = 0
    tests_lists_cut = 0
    tests_status, tests_map, tests_hashes = _load_tests_stats(
        tests_stats_paths, root, notes
    )
    mutations = []
    for meta_path in metas:
        meta = _load_json_file(meta_path, "mutmut meta file")
        if not isinstance(meta, dict):
            raise ReportError(
                "meta file %s is not a JSON object" % _excerpt(
                    os.path.relpath(meta_path, root), 160)
            )
        key_map = meta.get("exit_code_by_key")
        if not isinstance(key_map, dict):
            raise ReportError(
                "meta file %s has no exit_code_by_key map" % _excerpt(
                    os.path.relpath(meta_path, root), 160)
            )
        rel = os.path.relpath(meta_path, root)
        if rel.endswith(".meta"):
            rel = rel[: -len(".meta")]
        source_file = rel.replace(os.sep, "/")
        spans = _load_spans(meta_path, root, notes)
        source_lines = _load_generated_source(meta_path, root, notes)
        meta_hashes = meta.get("hash_by_function_name")
        if not isinstance(meta_hashes, dict):
            meta_hashes = None
        orig_cache = {}
        file_diff_fail = {"span": 0, "stale": 0,
                          "span_oversize": 0, "diff_oversize": 0}
        for key, code in key_map.items():
            if not isinstance(key, str) or not key:
                raise ReportError(
                    "meta file %s has a non-string mutant key" % _excerpt(rel, 160)
                )
            status = _mutant_status(code, unknown_codes)
            if not _is_int(code) and code is not None:
                malformed_values += 1
            counts["total"] += 1
            if counts["total"] > MAX_MUTATION_RECORDS:
                raise ReportError(
                    "mutmut meta files exceed the %d mutant record limit"
                    % MAX_MUTATION_RECORDS
                )
            if status in counts:
                counts[status] += 1
            else:
                status_extra[status] = status_extra.get(status, 0) + 1
            line = None
            generated = _generated_mutant_name(key)
            if generated is not None and spans.get(generated) is not None:
                line = spans[generated][0]
                spanned_lines += 1
            else:
                span_misses += 1
            diff = None
            if source_lines is not None:
                diff, reason = _mutant_diff(
                    generated, spans, source_lines, source_file, orig_cache
                )
                if reason is not None:
                    file_diff_fail[reason] += 1
                else:
                    diff_verified += 1
            tests, withheld, cut = _mutant_tests(
                key,
                generated,
                tests_map,
                tests_hashes,
                meta_hashes,
                truncated,
            )
            if tests is not None:
                tests_associated += 1
            if withheld:
                tests_withheld += 1
            if cut:
                tests_lists_cut += 1
            mutations.append(
                {
                    "file": _bounded_str(source_file, truncated),
                    "line": line,
                    "column": None,
                    "type": "mutmut",
                    "status": status,
                    "id": _bounded_str(key, truncated),
                    "diff": diff,
                    "tests": tests,
                }
            )
        for reason, entries in (
            ("span", notes.diff_span),
            ("stale", notes.diff_stale),
            ("span_oversize", notes.span_oversize),
            ("diff_oversize", notes.diff_oversize),
        ):
            if file_diff_fail[reason]:
                entries.append((source_file, file_diff_fail[reason]))
    if counts["total"] == 0:
        raise ReportError(
            "the %d mutmut meta file(s) enumerate 0 mutant entries; "
            "refusing to generate an empty report" % len(metas)
        )
    if unknown_codes:
        codes = ", ".join(
            "%s (%d)" % (code, number)
            for code, number in sorted(unknown_codes.items())
        )
        warnings.add(
            "unrecognized exit codes on %d mutant(s): %s — classified "
            "SUSPICIOUS, matching mutmut's own fallback for unknown codes"
            % (sum(unknown_codes.values()), _excerpt(codes, 200)),
            high=True,
        )
    if malformed_values:
        warnings.add(
            "%d exit_code_by_key value(s) are not integers or null; "
            "preserved as OTHER" % malformed_values,
            high=True,
        )
    for status, number in sorted(status_extra.items()):
        if status == "UNCHECKED":
            warnings.add(
                "%d mutant(s) have no recorded exit code (unchecked); "
                "counted under other" % number,
                high=True,
            )
        elif status == "NO_TESTS":
            warnings.add(
                "%d mutant(s) exited with no-tests codes (5/33) — check "
                "test collection; counted under other" % number,
                high=True,
            )
        elif status == "CHECK_INTERRUPTED":
            warnings.add(
                "%d mutant(s) exited with code 2 (check interrupted by "
                "user); counted under other" % number,
                high=True,
            )
        elif status == "SUSPICIOUS":
            warnings.add(
                "%d mutant(s) are classified suspicious (code 35 or an "
                "unrecognized code); counted under other" % number,
                high=True,
            )
        elif status == "SEGFAULT":
            warnings.add(
                "%d mutant(s) ended in a segfault (-11/-9); counted under "
                "other" % number,
                high=True,
            )
        else:
            warnings.add(
                "%d mutant(s) exited with %s; counted under other"
                % (number, status),
                high=True,
            )
    if spanned_lines:
        warnings.add(
            "%d mutant line(s) come from span data that indexes the "
            "mutated source file: they are best-effort approximations"
            % spanned_lines,
            high=True,
        )
    if span_misses:
        warnings.add(
            "%d of %d mutant key(s) could not be matched to a span entry "
            "(no spans file, a missing entry or an unparsable key); their "
            "line is null" % (span_misses, counts["total"]),
            high=True,
        )
    warnings.add(
        "%d of %d mutant key(s) have an exact original-vs-mutated unified "
        "diff reproduced from the generated source and span index with "
        "the same read-only algorithm mutmut 3.8.1 `show` uses; the rest "
        "are null (no usable span pair, no readable generated source, an "
        "index that does not match the file or a size bound) — never "
        "guessed" % (diff_verified, counts["total"]),
        high=True,
    )
    if tests_status == "absent":
        warnings.add(
            "no %s sidecar was found under the input; per-mutant test "
            "associations are unknown (null) — unknown is not zero tests"
            % TESTS_STATS_FILE_NAME,
            high=True,
        )
    elif isinstance(tests_status, tuple):
        warnings.add(
            "the %s sidecar is unusable (%s); per-mutant test "
            "associations are unknown (null) — unknown is not zero tests"
            % (TESTS_STATS_FILE_NAME, _excerpt(tests_status[1], 120)),
            high=True,
        )
    else:
        warnings.add(
            "per-mutant test associations come from the %s sidecar "
            "(tests_by_mangled_function_name, indexed by the mutant key "
            "without its __mutmut_N suffix); %d of %d mutant key(s) have "
            "an association — the rest are unknown (null), never zero "
            "tests" % (TESTS_STATS_FILE_NAME, tests_associated,
                       counts["total"]),
            high=True,
        )
    if tests_withheld:
        warnings.add(
            "withheld the test association of %d mutant key(s): the %s "
            "function hashes disagree with the meta file function hashes "
            "for their function (stale stats); shown as null"
            % (tests_withheld, TESTS_STATS_FILE_NAME),
            high=True,
        )
    if tests_lists_cut:
        warnings.add(
            "%d test association list(s) exceeded the %d-entry bound and "
            "were truncated; the tests shown are a prefix of the recorded "
            "association" % (tests_lists_cut, MAX_TESTS_PER_MUTANT),
            high=True,
        )
    notes.emit(warnings)
    if truncated[0]:
        warnings.extend_truncated(truncated[0])
    metrics = _metrics(counts, warnings, coverage=None)
    return {
        "tool": "mutmut",
        "scope": _excerpt(root, MAX_STR_CHARS),
        "source": "%d .meta file(s)" % len(metas),
        "metrics": metrics,
        "warnings": warnings.items,
        "mutations": mutations,
    }


def safe_json_dumps(payload):
    """JSON text that cannot break out of a <script> element.

    ``ensure_ascii`` escapes every non-ASCII code point (U+2028/U+2029
    included) as \\uXXXX; the ASCII specials ``<``, ``>`` and ``&`` are
    then escaped the same way, so no literal ``</script>`` sequence can
    appear inside the payload.
    """
    text = json.dumps(payload, ensure_ascii=True)
    return (
        text.replace("<", "\\u003c")
        .replace(">", "\\u003e")
        .replace("&", "\\u0026")
    )


_SCRIPT_BLOCK_RE = re.compile(
    r"<script\b[^>]*>.*?</script\s*>", re.DOTALL | re.IGNORECASE
)


def render_html(template_path, payload):
    """Substitute the single data-script placeholder in the template."""
    try:
        info = os.stat(template_path)
    except OSError as exc:
        raise ReportError("cannot access template %s: %s" % (template_path, exc))
    if not stat.S_ISREG(info.st_mode):
        raise ReportError(
            "template %s is not a regular file" % template_path
        )
    if info.st_size > MAX_TEMPLATE_BYTES:
        raise ReportError("template exceeds the %d byte limit" % MAX_TEMPLATE_BYTES)
    try:
        with open(template_path, "r", encoding="utf-8") as handle:
            template = handle.read(MAX_TEMPLATE_BYTES + 1)
    except (OSError, UnicodeDecodeError) as exc:
        raise ReportError("cannot read template %s: %s" % (template_path, exc))
    if len(template) > MAX_TEMPLATE_BYTES:
        raise ReportError("template exceeds the %d byte limit" % MAX_TEMPLATE_BYTES)
    data_blocks = []
    for match in _SCRIPT_BLOCK_RE.finditer(template):
        open_tag = match.group(0)[: match.group(0).index(">") + 1]
        if re.search(r"\bid\s*=\s*[\"']mutation-data[\"']", open_tag, re.IGNORECASE):
            data_blocks.append(match)
    if len(data_blocks) != 1:
        raise ReportError(
            "template contract violation: expected exactly one "
            "<script id=\"mutation-data\"> element, found %d"
            % len(data_blocks)
        )
    match = data_blocks[0]
    block = match.group(0)
    close_start = block.lower().rindex("</script")
    open_end = block.index(">") + 1
    open_tag = block[:open_end]
    body = block[open_end:close_start]
    if "application/json" not in open_tag.lower():
        raise ReportError(
            "template contract violation: the mutation-data script element "
            "is not type application/json"
        )
    occurrences = body.count(PLACEHOLDER)
    if occurrences != 1:
        raise ReportError(
            "template contract violation: expected exactly one %s "
            "placeholder inside the mutation-data script element, found %d"
            % (PLACEHOLDER, occurrences)
        )
    payload_text = safe_json_dumps(payload)
    new_block = open_tag + body.replace(PLACEHOLDER, payload_text, 1)
    new_block += block[close_start:]
    return template[: match.start()] + new_block + template[match.end():]


def write_html_exclusive(path, html_text):
    """Create the report exclusively with mode 0600. Error string or None.

    The destination must not exist and its parent directory must; no
    directories are created and nothing is overwritten. The partial file
    is removed on a failed write only when this invocation created it —
    if the exclusive create loses a race, the other process's file is
    never touched.
    """
    if not path:
        return "empty output path"
    if os.path.lexists(path):
        return "output path already exists, refusing to overwrite: %s" % path
    parent = os.path.dirname(path) or "."
    if not os.path.isdir(parent):
        return "output parent directory does not exist, refusing to create it: %s" % parent
    fd = None
    created = False
    try:
        fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
        created = True
        with os.fdopen(fd, "w", encoding="utf-8") as handle:
            fd = None
            handle.write(html_text)
    except FileExistsError:
        if fd is not None:
            try:
                os.close(fd)
            except OSError:
                pass
        return "output path already exists, refusing to overwrite: %s" % path
    except Exception as exc:
        if fd is not None:
            try:
                os.close(fd)
            except OSError:
                pass
        if created:
            try:
                os.unlink(path)
            except OSError:
                pass
        return "failed to write report: %s" % exc
    return None


def _format_metric(value):
    return "null" if value is None else str(value)


def build_parser():
    parser = argparse.ArgumentParser(
        prog=PROG,
        description=(
            "Convert existing Gremlins v0.6.0 JSON or mutmut 3.8.1 results "
            "into a standalone HTML report (no tool runs, no installs). "
            "Exit status reflects the conversion only: surviving mutants do "
            "not cause failure."
        ),
        epilog=(
            "inputs: gremlins expects the `unleash` JSON report file; "
            "mutmut expects the mutants/ directory holding *.meta files "
            "(any source extension, each with an exit_code_by_key map; "
            "optional sibling *.spans files give best-effort mutant lines; "
            "the sibling generated sources plus spans also give each "
            "mutant an exact original-vs-mutated diff, and an optional "
            "mutmut-stats.json sidecar gives per-mutant test ids — "
            "unverified mutants keep a null diff and unknown "
            "associations stay null, never fabricated), "
            "or an exported mutmut-cicd-stats.json file for aggregate-only "
            "metrics. output: a new HTML file, created exclusively with "
            "mode 0600 — it must not exist and its parent directory must "
            "(a .context/ destination is recommended since it is "
            "git-ignored). absent or malformed input is an error, never a "
            "fabricated green report."
        ),
    )
    parser.add_argument(
        "--tool",
        required=True,
        choices=["gremlins", "mutmut"],
        help="which mutation tool produced the input",
    )
    parser.add_argument(
        "--input",
        required=True,
        help=(
            "gremlins: path to the unleash JSON report file; mutmut: path "
            "to the mutants/ directory (or the mutmut-cicd-stats.json file)"
        ),
    )
    parser.add_argument(
        "--output",
        required=True,
        help=(
            "new HTML report path: must not exist, parent directory must "
            "exist; created with mode 0600, never overwritten"
        ),
    )
    parser.add_argument(
        "--template",
        default=DEFAULT_TEMPLATE,
        help=(
            "HTML template carrying a single __MUTATION_DATA__ placeholder "
            "inside <script id=\"mutation-data\" type=\"application/json\"> "
            "(default: %(default)s)"
        ),
    )
    return parser


def main(argv=None):
    parser = build_parser()
    args = parser.parse_args(argv)
    try:
        if args.tool == "gremlins":
            if os.path.isdir(args.input):
                raise ReportError(
                    "gremlins input must be the unleash JSON report file, "
                    "not a directory: %s" % args.input
                )
            payload = parse_gremlins(args.input)
        else:
            payload = parse_mutmut(args.input)
        html_text = render_html(args.template, payload)
        error = write_html_exclusive(args.output, html_text)
        if error is not None:
            raise ReportError(error)
    except ReportError as exc:
        sys.stderr.write("%s: error=%s\n" % (PROG, _excerpt(exc)))
        return 1
    metrics = payload["metrics"]
    print(
        "%s: tool=%s mutations=%s killed=%s lived=%s not_covered=%s "
        "other=%s efficacy=%s coverage=%s warnings=%d"
        % (
            PROG,
            payload["tool"],
            _format_metric(metrics["total"]),
            _format_metric(metrics["killed"]),
            _format_metric(metrics["lived"]),
            _format_metric(metrics["not_covered"]),
            _format_metric(metrics["other"]),
            _format_metric(metrics["efficacy"]),
            _format_metric(metrics["coverage"]),
            len(payload["warnings"]),
        )
    )
    print("%s: output=%s" % (PROG, args.output))
    return 0


if __name__ == "__main__":
    sys.exit(main())
