#!/usr/bin/env python3
"""Unit tests for scripts/mutation_report.py (stdlib unittest only).

All mutation inputs are synthetic fixtures in temporary directories,
shaped exactly like the tagged upstream releases write them (Gremlins
v0.6.0 unleash JSON; mutmut 3.8.1 module-qualified ``x_``/``xǁ...`` keys,
``{"version": 1, "spans": ...}`` span files, generated mutant sources
with spans that carry their own blank separator lines, the
save_cicd_stats field set and the mutmut-stats.json sidecar), except
the read-only tests against the repo's real Gremlins report and the
real ontology mutmut artifacts (skipped when absent). The expected
diff literals were captured from the tagged mutmut 3.8.1 ``show``
implementation and verified byte-identical over the whole real
402-mutant artifact. No mutation campaign is run, no tool is executed,
no repository file is modified, and generated sources are never
imported. Run with:

    python3 scripts/test_mutation_report.py
"""

import errno
import glob
import io
import json
import os
import re
import stat
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from unittest import mock

HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(HERE)
sys.path.insert(0, HERE)

import mutation_report as helper  # noqa: E402

MODULE_PATH = os.path.join(HERE, "mutation_report.py")
REAL_TEMPLATE = helper.DEFAULT_TEMPLATE
# The real Gremlins unleash report(s) committed under .context/ (read-only).
REAL_GREMLINS = sorted(
    path
    for path in glob.glob(os.path.join(REPO_ROOT, ".context", "gremlins-*.json"))
    if not path.endswith(".summary.json")
)

DATA_SCRIPT_RE = re.compile(
    r'<script[^>]*\bid="mutation-data"[^>]*>(.*?)</script>', re.DOTALL
)

MINIMAL_TEMPLATE = (
    "<!DOCTYPE html>\n<html><body>\n"
    '    <script id="mutation-data" type="application/json">\n'
    "        __MUTATION_DATA__\n"
    "    </script>\n"
    "</body></html>\n"
)

PAYLOAD_KEYS = ["tool", "scope", "source", "metrics", "warnings", "mutations"]
METRICS_KEYS = [
    "total", "killed", "lived", "not_covered", "other", "efficacy", "coverage",
]
MUTATION_KEYS = ["file", "line", "column", "type", "status", "id"]
# mutmut meta records additionally carry the optional enrichment fields.
MUTMUT_MUTATION_KEYS = MUTATION_KEYS + ["diff", "tests"]

# The class-method separator mutmut 3.8.1 embeds in generated names.
SEP = "ǁ"

# The real ontology mutmut artifacts (read-only; skipped when absent),
# overridable for other machines.
REAL_MUTMUT = os.environ.get(
    "MUTATION_REPORT_REAL_MUTMUT",
    "/private/var/folders/40/5sbwyzsj6szgm4fqm62_74bh0000gn/T/opencode/"
    "ontology-mutmut-20261124135043-3120/mutants",
)

# A script-injection payload that must round-trip as data only.
ATTACK = "</script><img src=x onerror=alert(1)>"

# Expected unified diffs, captured from the tagged mutmut 3.8.1 show
# implementation (read-only get_diff_for_mutant) and reproduced by the
# converter's stdlib algorithm: the renamed def lines cancel, method
# statements render one indent shallower while multi-line docstring
# interiors keep their raw columns.
ADD_DIFF = (
    "--- scripts/calc.py\n"
    "+++ scripts/calc.py\n"
    "@@ -1,2 +1,2 @@\n"
    " def add(a, b):\n"
    "-    return a + b\n"
    "+    return a - b"
)
SCALE_DIFF = (
    "--- scripts/calc.py\n"
    "+++ scripts/calc.py\n"
    "@@ -2,4 +2,4 @@\n"
    '     """Scale a value.\n'
    " raw docstring interior keeps its column.\n"
    '         """\n'
    "-    return v * 2\n"
    "+    return v * 3"
)
FETCH_DIFF = (
    "--- scripts/calc.py\n"
    "+++ scripts/calc.py\n"
    "@@ -1,2 +1,2 @@\n"
    " async def fetch(q):\n"
    "-    return q\n"
    "+    return None"
)
UNTESTED_DIFF = (
    "--- scripts/calc.py\n"
    "+++ scripts/calc.py\n"
    "@@ -1,2 +1,2 @@\n"
    " def untested():\n"
    '-    return "safe"\n'
    '+    return "</script><img src=x onerror=alert(1)>"'
)
STALE_FN_DIFF = (
    "--- scripts/calc.py\n"
    "+++ scripts/calc.py\n"
    "@@ -1,2 +1,2 @@\n"
    " def stale(x):\n"
    "-    return x\n"
    "+    return None"
)
# Representative diffs from the real ontology artifact, byte-exact
# captures of tagged mutmut 3.8.1 show output.
REAL_DECODE_DIFF = (
    "--- src/ontology/core/vault_codec.py\n"
    "+++ src/ontology/core/vault_codec.py\n"
    "@@ -6,7 +6,7 @@\n"
    " \n"
    "     Two frontmatter layouts decode identically.\n"
    '     """\n'
    "-    slug = _slug_from_files(files)\n"
    "+    slug = None\n"
    "     index_text = _read_text(files, _INDEX)\n"
    "     if index_text is None:\n"
    '         raise ValueError("metric record has no index.md")'
)
REAL_PARSE_UNITS_DIFF = (
    "--- src/ontology/core/vault_codec.py\n"
    "+++ src/ontology/core/vault_codec.py\n"
    "@@ -2,7 +2,7 @@\n"
    '     """One-column CSV with header ``unit``. Empty/whitespace rows '
    'dropped."""\n'
    "     if not text.strip():\n"
    "         return []\n"
    "-    reader = csv.reader(io.StringIO(text))\n"
    "+    reader = None\n"
    "     rows = list(reader)\n"
    "     if not rows:\n"
    "         return []"
)
REAL_METHOD_DOCSTRING_DIFF = (
    "--- src/ontology/core/vault_codec.py\n"
    "+++ src/ontology/core/vault_codec.py\n"
    "@@ -5,7 +5,7 @@\n"
    "         order-insensitive: the on-disk CSV is sorted (a set, not a "
    "list), and\n"
    "         the diff must not fire on a reordering that normalize already "
    "absorbed.\n"
    '         """\n'
    "-    units = sorted({u.code for u in self.possible_units})\n"
    "+    units = None\n"
    "     return {\n"
    '         "name": self.name,\n'
    '         "code": self.code,'
)
REAL_METHOD_DICT_DIFF = (
    "--- src/ontology/core/vault_codec.py\n"
    "+++ src/ontology/core/vault_codec.py\n"
    "@@ -8,7 +8,7 @@\n"
    "     units = sorted({u.code for u in self.possible_units})\n"
    "     return {\n"
    '         "name": self.name,\n'
    '-        "code": self.code,\n'
    '+        "XXcodeXX": self.code,\n'
    '         "category": self.category,\n'
    '         "icon_key": self.icon_key,\n'
    '         "description": self.description or None,'
)
REAL_SLUGIFY_DIFF = (
    "--- src/ontology/core/vault_codec.py\n"
    "+++ src/ontology/core/vault_codec.py\n"
    "@@ -7,7 +7,7 @@\n"
    "     records written through the merge land in the same namespace as "
    "the\n"
    "     migration's output.\n"
    '     """\n'
    '-    normalized = unicodedata.normalize("NFKD", name)\n'
    "+    normalized = None\n"
    '     ascii_name = normalized.encode("ascii", "ignore").decode("ascii")'
    ".lower()\n"
    '     slug = re.sub(r"[^a-z0-9]+", "-", ascii_name).strip("-")\n'
    "     if not slug:"
)


def gremlins_fixture():
    """Synthetic Gremlins v0.6.0 report with every status family and a
    mutants_total computed by the tagged headline formula (killed +
    lived + not_viable = 3) while 5 records are enumerated."""
    return {
        "go_module": "demo",
        "files": [
            {
                "file_name": "a.go",
                "mutations": [
                    {"type": "CONDITIONALS_NEGATION", "status": "KILLED",
                     "line": 10, "column": 2},
                    {"type": "ARITHMETIC_BASE", "status": "LIVED",
                     "line": 20, "column": 4},
                    {"type": "CONDITIONALS_BOUNDARY", "status": "NOT COVERED",
                     "line": 30, "column": 6},
                ],
            },
            {
                "file_name": "b.go",
                "mutations": [
                    {"type": "INCREMENT_DECREMENT", "status": "NOT VIABLE",
                     "line": 5, "column": 1},
                    {"type": "CONDITIONALS_NEGATION", "status": "WEIRD",
                     "line": 7, "column": 1},
                ],
            },
        ],
        "test_efficacy": 50.0,
        "mutations_coverage": 80.0,
        "mutants_total": 3,
        "mutants_killed": 1,
        "mutants_lived": 1,
        "mutants_not_viable": 1,
        "mutants_not_covered": 1,
    }


def clean_gremlins_fixture():
    """A gremlins report whose headline counters all agree with both the
    records and the tagged v0.6.0 formulas (no discrepancy warnings)."""
    return {
        "go_module": "demo",
        "files": [
            {
                "file_name": "a.go",
                "mutations": [
                    {"type": "CONDITIONALS_NEGATION", "status": "KILLED",
                     "line": 10, "column": 2},
                    {"type": "ARITHMETIC_BASE", "status": "LIVED",
                     "line": 20, "column": 4},
                ],
            },
            {
                "file_name": "b.go",
                "mutations": [
                    {"type": "CONDITIONALS_NEGATION", "status": "KILLED",
                     "line": 7, "column": 1},
                    {"type": "INCREMENT_DECREMENT", "status": "NOT VIABLE",
                     "line": 5, "column": 1},
                ],
            },
        ],
        "test_efficacy": 66.67,
        "mutations_coverage": 100.0,
        "mutants_total": 4,
        "mutants_killed": 2,
        "mutants_lived": 1,
        "mutants_not_viable": 1,
        "mutants_not_covered": 0,
    }


class MutationReportTest(unittest.TestCase):
    maxDiff = None

    def setUp(self):
        self._tmp = tempfile.TemporaryDirectory(prefix="mutation-report-test-")
        self.tmp = self._tmp.name
        self.out = os.path.join(self.tmp, "report.html")

    def tearDown(self):
        self._tmp.cleanup()

    # -- helpers ----------------------------------------------------------

    def run_main(self, *argv):
        """Run helper.main() in-process, capturing stdout/stderr/exit."""
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            code = helper.main(list(argv))
        return code, out.getvalue(), err.getvalue()

    def run_cli(self, *argv):
        """Run the real CLI as a subprocess (exit codes incl. argparse's)."""
        return subprocess.run(
            [sys.executable, MODULE_PATH, *argv],
            capture_output=True, text=True, timeout=120,
        )

    def write_json(self, name, data):
        path = os.path.join(self.tmp, name)
        with open(path, "w", encoding="utf-8") as handle:
            json.dump(data, handle)
        return path

    def write_gremlins(self, data, name="gremlins.json"):
        return self.write_json(name, data)

    def template(self):
        """The delivered template, or a placeholder fixture until it lands."""
        if os.path.isfile(REAL_TEMPLATE):
            return REAL_TEMPLATE
        path = os.path.join(self.tmp, "placeholder-template.html")
        with open(path, "w", encoding="utf-8") as handle:
            handle.write(MINIMAL_TEMPLATE)
        return path

    def write_template(self, body=None, name="template.html"):
        path = os.path.join(self.tmp, name)
        with open(path, "w", encoding="utf-8") as handle:
            handle.write(body if body is not None else MINIMAL_TEMPLATE)
        return path

    def convert_gremlins(self, data, name="gremlins.json", template=None):
        """Write a fixture, convert it, return (code, stdout, stderr)."""
        source = self.write_gremlins(data, name)
        return self.run_main(
            "--tool", "gremlins", "--input", source, "--output", self.out,
            "--template", template or self.template(),
        )

    def payload(self, path=None):
        """Extract and parse the injected JSON payload from the HTML."""
        with open(path or self.out, "r", encoding="utf-8") as handle:
            html = handle.read()
        blocks = DATA_SCRIPT_RE.findall(html)
        self.assertEqual(len(blocks), 1)
        return html, json.loads(blocks[0].strip())

    def assert_shape(self, payload):
        self.assertEqual(list(payload.keys()), PAYLOAD_KEYS)
        self.assertEqual(list(payload["metrics"].keys()), METRICS_KEYS)
        # Gremlins records keep exactly the six base keys; mutmut meta
        # records additionally carry the optional diff/tests fields.
        expected = (
            MUTMUT_MUTATION_KEYS if payload["tool"] == "mutmut"
            else MUTATION_KEYS
        )
        for mutation in payload["mutations"]:
            self.assertEqual(list(mutation.keys()), expected)

    # -- real report, read-only -------------------------------------------

    @unittest.skipUnless(
        REAL_GREMLINS and os.path.isfile(REAL_TEMPLATE),
        "no real gremlins report or delivered template available",
    )
    def test_real_gremlins_report_read_only(self):
        source = REAL_GREMLINS[0]
        with open(source, "rb") as handle:
            before = handle.read()
        code, out, err = self.run_main(
            "--tool", "gremlins", "--input", source, "--output", self.out,
        )
        self.assertEqual(code, 0, err)
        # Read-only: the input is byte-identical afterwards.
        with open(source, "rb") as handle:
            self.assertEqual(handle.read(), before)
        self.assertEqual(stat.S_IMODE(os.stat(self.out).st_mode), 0o600)
        html, payload = self.payload()
        self.assert_shape(payload)
        self.assertEqual(payload["tool"], "gremlins")
        self.assertEqual(payload["scope"], "agentkit")
        self.assertIn(os.path.basename(source), payload["source"])
        # Metrics recomputed from the 63 enumerated records.
        self.assertEqual(
            payload["metrics"],
            {"total": 63, "killed": 61, "lived": 1, "not_covered": 1,
             "other": 0, "efficacy": 98.39, "coverage": 98.41},
        )
        self.assertEqual(len(payload["mutations"]), 63)
        # The known v0.6.0 discrepancy: mutants_total=62 follows the
        # tagged killed+lived+not_viable headline while 63 records are
        # enumerated (1 NOT COVERED). No other warning fires.
        self.assertEqual(len(payload["warnings"]), 1)
        warning = payload["warnings"][0]
        self.assertIn("mutants_total=62", warning)
        self.assertIn("killed+lived+not_viable", warning)
        self.assertIn("63 mutation records", warning)
        self.assertIn("enumerated", warning)
        statuses = {mutation["status"] for mutation in payload["mutations"]}
        self.assertEqual(statuses, {"KILLED", "LIVED", "NOT_COVERED"})
        files = {mutation["file"] for mutation in payload["mutations"]}
        self.assertEqual(files, {"kit.go", "validate.go"})
        # The data script carries JSON, never the placeholder.
        self.assertNotIn(helper.PLACEHOLDER, DATA_SCRIPT_RE.search(html).group(1))
        self.assertIn("mutations=63", out)
        self.assertIn("killed=61", out)
        self.assertIn("warnings=1", out)

    # -- synthetic gremlins ------------------------------------------------

    def test_gremlins_synthetic_recomputes_metrics_and_warns(self):
        code, out, err = self.convert_gremlins(gremlins_fixture())
        self.assertEqual(code, 0, err)
        html, payload = self.payload()
        self.assert_shape(payload)
        self.assertEqual(
            payload["metrics"],
            # 5 enumerated records: 1 killed, 1 lived, 1 not covered,
            # 1 NOT_VIABLE and 1 unknown status both under other; the
            # tagged coverage denominator is killed+lived+not_covered.
            {"total": 5, "killed": 1, "lived": 1, "not_covered": 1,
             "other": 2, "efficacy": 50.0, "coverage": 66.67},
        )
        statuses = [mutation["status"] for mutation in payload["mutations"]]
        self.assertEqual(
            statuses, ["KILLED", "LIVED", "NOT_COVERED", "NOT_VIABLE", "OTHER"]
        )
        self.assertEqual(
            [mutation["file"] for mutation in payload["mutations"]],
            ["a.go", "a.go", "a.go", "b.go", "b.go"],
        )
        self.assertEqual(payload["scope"], "demo")
        joined = "\n".join(payload["warnings"])
        # The headline-vs-records distinction is named explicitly.
        self.assertIn(
            "mutants_total=3 counts killed+lived+not_viable", joined
        )
        self.assertIn("5 mutation records were enumerated", joined)
        # Reported coverage disagrees with the recomputed value.
        self.assertIn(
            "mutations_coverage=80.0 does not match recomputed 66.67", joined
        )
        self.assertIn("(killed+lived)/(killed+lived+not_covered)", joined)
        self.assertIn("NOT_VIABLE", joined)
        self.assertIn("unknown mutation status WEIRD on 1 record", joined)
        # The per-bucket counters match, so no mismatch warnings for them.
        self.assertNotIn("mutants_killed", joined)
        self.assertIn("mutations=5", out)

    def test_gremlins_counters_matching_records_produce_no_discrepancy(self):
        code, out, err = self.convert_gremlins(clean_gremlins_fixture())
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(
            payload["metrics"],
            {"total": 4, "killed": 2, "lived": 1, "not_covered": 0,
             "other": 1, "efficacy": 66.67, "coverage": 100.0},
        )
        joined = "\n".join(payload["warnings"])
        # Only the intrinsic NOT_VIABLE explanation remains: every
        # headline counter now matches the records and the formulas.
        self.assertIn("NOT_VIABLE", joined)
        self.assertNotIn("mutants_total", joined)
        self.assertNotIn("mutations_coverage", joined)
        self.assertNotIn("test_efficacy", joined)
        self.assertNotIn("unknown mutation status", joined)
        self.assertIn("warnings=1", out)

    def test_gremlins_generic_total_mismatch(self):
        data = gremlins_fixture()
        data["mutants_total"] = 4  # neither the 5 records nor the 3 formula
        code, _, err = self.convert_gremlins(data)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        joined = "\n".join(payload["warnings"])
        self.assertIn(
            "mutants_total=4 disagrees with the 5 enumerated mutation "
            "records and the killed+lived+not_viable=3 headline formula",
            joined,
        )

    def test_gremlins_timed_out_and_skipped_are_preserved(self):
        data = {
            "go_module": "demo",
            "files": [
                {"file_name": "a.go", "mutations": [
                    {"type": "T", "status": "KILLED", "line": 1, "column": 1},
                    {"type": "T", "status": "TIMED OUT", "line": 2, "column": 1},
                    {"type": "T", "status": "SKIPPED", "line": 3, "column": 1},
                ]},
            ],
        }
        code, _, err = self.convert_gremlins(data)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(
            payload["metrics"],
            {"total": 3, "killed": 1, "lived": 0, "not_covered": 0,
             "other": 2, "efficacy": 100.0, "coverage": 100.0},
        )
        statuses = [mutation["status"] for mutation in payload["mutations"]]
        self.assertEqual(statuses, ["KILLED", "TIMED_OUT", "SKIPPED"])
        joined = "\n".join(payload["warnings"])
        self.assertIn("1 mutant(s) with status TIMED_OUT", joined)
        self.assertIn("gremlins timed them out", joined)
        self.assertIn("1 mutant(s) with status SKIPPED", joined)

    def test_gremlins_dry_run_runnable_coverage(self):
        # Nothing tested, mutants RUNNABLE: the tagged dry-run formula
        # runnable/(runnable+not_covered) governs coverage.
        data = {
            "go_module": "demo",
            "files": [
                {"file_name": "a.go", "mutations": [
                    {"type": "T", "status": "RUNNABLE", "line": 1, "column": 1},
                    {"type": "T", "status": "RUNNABLE", "line": 2, "column": 1},
                    {"type": "T", "status": "NOT COVERED", "line": 3, "column": 1},
                ]},
            ],
            "mutants_total": 0,
        }
        code, _, err = self.convert_gremlins(data)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(
            payload["metrics"],
            {"total": 3, "killed": 0, "lived": 0, "not_covered": 1,
             "other": 2, "efficacy": None, "coverage": 66.67},
        )
        joined = "\n".join(payload["warnings"])
        self.assertIn("dry-run formula", joined)
        self.assertIn("2 RUNNABLE record(s)", joined)
        self.assertIn("2 mutant(s) with status RUNNABLE", joined)

    def test_gremlins_only_not_covered_gives_null_efficacy(self):
        data = {
            "go_module": "demo",
            "files": [
                {"file_name": "a.go", "mutations": [
                    {"type": "T", "status": "NOT COVERED", "line": 1, "column": 1},
                ]},
            ],
        }
        code, _, err = self.convert_gremlins(data)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertIsNone(payload["metrics"]["efficacy"])
        self.assertEqual(payload["metrics"]["coverage"], 0.0)
        self.assertIn("efficacy cannot be computed", "\n".join(payload["warnings"]))

    def test_gremlins_suspicious_file_name_is_data_only(self):
        data = gremlins_fixture()
        data["files"][0]["file_name"] = "/etc/passwd"
        code, _, err = self.convert_gremlins(data)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertIn("/etc/passwd", {m["file"] for m in payload["mutations"]})
        self.assertIn("suspicious", "\n".join(payload["warnings"]))
        self.assertIn("never read from disk", "\n".join(payload["warnings"]))

    def test_gremlins_suspicious_names_are_grouped_not_flooded(self):
        data = {
            "go_module": "demo",
            "files": [
                {"file_name": "/abs/%d.go" % index, "mutations": [
                    {"type": "T", "status": "KILLED", "line": 1, "column": 1},
                ]}
                for index in range(60)
            ],
        }
        code, _, err = self.convert_gremlins(data)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(payload["metrics"]["total"], 60)
        # One grouped warning, not sixty.
        self.assertEqual(len(payload["warnings"]), 1)
        warning = payload["warnings"][0]
        self.assertIn("60 file entry name(s) look suspicious", warning)
        self.assertIn("never read from disk", warning)

    def test_gremlins_oversized_strings_are_truncated(self):
        data = gremlins_fixture()
        data["files"][0]["mutations"][0]["type"] = "T" * 700
        code, _, err = self.convert_gremlins(data)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        mutation = payload["mutations"][0]
        self.assertTrue(mutation["type"].endswith("[+truncated]"))
        self.assertLessEqual(len(mutation["type"]), helper.MAX_STR_CHARS + 20)
        self.assertIn("truncated", "\n".join(payload["warnings"]))

    def test_gremlins_record_cap_is_a_graceful_error(self):
        with mock.patch.object(helper, "MAX_MUTATION_RECORDS", 3):
            code, _, err = self.convert_gremlins(gremlins_fixture())
        self.assertEqual(code, 1)
        self.assertIn("error=", err)
        self.assertIn("limit", err)
        self.assertFalse(os.path.exists(self.out))

    # -- gremlins: no false green on malformed schemas -----------------------

    def assert_gremlins_error(self, data, message):
        code, out, err = self.convert_gremlins(data)
        self.assertEqual(code, 1)
        self.assertIn("mutation-report: error=", err)
        self.assertIn(message, err)
        self.assertNotIn("mutation-report: tool=", out)
        self.assertFalse(os.path.exists(self.out))

    def test_gremlins_rejects_invalid_json(self):
        path = os.path.join(self.tmp, "broken.json")
        with open(path, "w", encoding="utf-8") as handle:
            handle.write("{not json at all")
        code, _, err = self.run_main(
            "--tool", "gremlins", "--input", path, "--output", self.out,
            "--template", self.template(),
        )
        self.assertEqual(code, 1)
        self.assertIn("not valid JSON", err)
        self.assertFalse(os.path.exists(self.out))

    def test_gremlins_rejects_non_object_root(self):
        self.assert_gremlins_error(["not", "an", "object"], "JSON object")

    def test_gremlins_rejects_missing_files_list(self):
        self.assert_gremlins_error({"go_module": "x"}, "no 'files' list")

    def test_gremlins_rejects_non_list_files(self):
        self.assert_gremlins_error({"files": {"a": 1}}, "no 'files' list")

    def test_gremlins_rejects_non_object_file_entry(self):
        self.assert_gremlins_error({"files": ["x"]}, "file entry 0 is not an object")

    def test_gremlins_rejects_missing_or_invalid_file_name(self):
        self.assert_gremlins_error(
            {"files": [{"mutations": []}]}, "invalid file_name"
        )
        self.assert_gremlins_error(
            {"files": [{"file_name": 5, "mutations": []}]}, "invalid file_name"
        )

    def test_gremlins_rejects_missing_mutations_list(self):
        self.assert_gremlins_error(
            {"files": [{"file_name": "a.go"}]}, "no 'mutations' list"
        )
        self.assert_gremlins_error(
            {"files": [{"file_name": "a.go", "mutations": "x"}]},
            "no 'mutations' list",
        )

    def test_gremlins_rejects_malformed_mutation_records(self):
        base = {"files": [{"file_name": "a.go", "mutations": None}]}
        for record, message in (
            ("x", "not an object"),
            ({}, "missing or non-string status"),
            ({"status": 1, "type": "T"}, "missing or non-string status"),
            ({"status": "KILLED"}, "missing or non-string type"),
            ({"status": "KILLED", "type": "T", "line": "10"},
             "line is not a positive integer"),
            ({"status": "KILLED", "type": "T", "column": True},
             "column is not a positive integer"),
        ):
            data = dict(base)
            data["files"] = [dict(base["files"][0], mutations=[record])]
            self.assert_gremlins_error(data, message)

    def test_gremlins_rejects_empty_report_as_no_false_green(self):
        for data in (
            {"files": []},
            {"files": [{"file_name": "a.go", "mutations": []}]},
        ):
            code, out, err = self.convert_gremlins(data)
            self.assertEqual(code, 1)
            self.assertIn("0 mutation records", err)
            self.assertIn("refusing to generate an empty report", err)
            self.assertFalse(os.path.exists(self.out))

    def test_gremlins_rejects_missing_input_file(self):
        code, _, err = self.run_main(
            "--tool", "gremlins", "--input",
            os.path.join(self.tmp, "nope.json"), "--output", self.out,
            "--template", self.template(),
        )
        self.assertEqual(code, 1)
        self.assertIn("cannot access", err)

    def test_gremlins_rejects_directory_input(self):
        code, _, err = self.run_main(
            "--tool", "gremlins", "--input", self.tmp, "--output", self.out,
            "--template", self.template(),
        )
        self.assertEqual(code, 1)
        self.assertIn("JSON report file", err)
        self.assertIn("not a directory", err)

    @unittest.skipUnless(hasattr(os, "mkfifo"), "platform without mkfifo")
    def test_gremlins_rejects_non_regular_input_file(self):
        # A named pipe must fail fast instead of blocking the reader.
        path = os.path.join(self.tmp, "pipe.json")
        os.mkfifo(path)
        code, _, err = self.run_main(
            "--tool", "gremlins", "--input", path, "--output", self.out,
            "--template", self.template(),
        )
        self.assertEqual(code, 1)
        self.assertIn("not a regular file", err)
        self.assertFalse(os.path.exists(self.out))

    # -- XSS / script-injection safety -------------------------------------

    def test_payload_cannot_break_out_of_the_script_element(self):
        attack = '</script><img src=x onerror=alert(1)>'
        template_path = self.template()
        with open(template_path, "r", encoding="utf-8") as handle:
            template_closes = handle.read().count("</script>")
        data = gremlins_fixture()
        data["files"][0]["file_name"] = attack
        data["files"][0]["mutations"][0]["type"] = "T\u2028END"
        code, _, err = self.convert_gremlins(data, template=template_path)
        self.assertEqual(code, 0, err)
        html, payload = self.payload()
        # The attack string round-trips as data, fully escaped.
        self.assertEqual(payload["mutations"][0]["file"], attack)
        self.assertEqual(payload["mutations"][0]["type"], "T\u2028END")
        self.assertIn("\\u003c/script\\u003e", DATA_SCRIPT_RE.search(html).group(1))
        # No literal </script> was added by the payload: only the
        # template's own script elements close.
        self.assertEqual(html.count("</script>"), template_closes)
        self.assertGreaterEqual(template_closes, 1)
        self.assertNotIn(attack, html)
        # Line separators are escaped too, never raw in the output bytes.
        self.assertNotIn("\u2028".encode("utf-8"), html.encode("utf-8"))

    def test_safe_json_dumps_escapes_script_breakers(self):
        text = helper.safe_json_dumps({"a": "</script>&\u2028\u2029"})
        self.assertNotIn("<", text)
        self.assertNotIn(">", text)
        self.assertNotIn("&", text)
        self.assertNotIn("\u2028", text)
        self.assertEqual(json.loads(text)["a"], "</script>&\u2028\u2029")

    # -- template contract ---------------------------------------------------

    def test_template_without_placeholder_is_an_error(self):
        path = self.write_template(
            '<script id="mutation-data" type="application/json"></script>'
        )
        code, _, err = self.convert_gremlins(
            gremlins_fixture(), template=path
        )
        self.assertEqual(code, 1)
        self.assertIn("found 0", err)
        self.assertIn("__MUTATION_DATA__", err)

    def test_template_with_duplicate_placeholder_is_an_error(self):
        path = self.write_template(
            '<script id="mutation-data" type="application/json">'
            "__MUTATION_DATA__ __MUTATION_DATA__</script>"
        )
        code, _, err = self.convert_gremlins(gremlins_fixture(), template=path)
        self.assertEqual(code, 1)
        self.assertIn("found 2", err)

    def test_template_without_data_script_is_an_error(self):
        path = self.write_template("<html><body>no data script</body></html>")
        code, _, err = self.convert_gremlins(gremlins_fixture(), template=path)
        self.assertEqual(code, 1)
        self.assertIn("expected exactly one", err)
        self.assertIn("mutation-data", err)

    def test_template_with_wrong_script_type_is_an_error(self):
        path = self.write_template(
            '<script id="mutation-data" type="text/javascript">'
            "__MUTATION_DATA__</script>"
        )
        code, _, err = self.convert_gremlins(gremlins_fixture(), template=path)
        self.assertEqual(code, 1)
        self.assertIn("not type application/json", err)

    def test_template_placeholder_outside_data_script_is_untouched(self):
        # The delivered template quotes __MUTATION_DATA__ in its fallback
        # check; only the placeholder inside the data element is replaced.
        body = (
            '<script id="mutation-data" type="application/json">'
            "__MUTATION_DATA__</script>\n"
            "<script>if (raw === '__MUTATION_DATA__') throw new Error('x');</script>"
        )
        path = self.write_template(body)
        code, _, err = self.convert_gremlins(gremlins_fixture(), template=path)
        self.assertEqual(code, 0, err)
        html, _ = self.payload()
        self.assertEqual(html.count("'__MUTATION_DATA__'"), 1)

    def test_template_missing_file_is_an_error(self):
        code, _, err = self.convert_gremlins(
            gremlins_fixture(),
            template=os.path.join(self.tmp, "no-template.html"),
        )
        self.assertEqual(code, 1)
        self.assertIn("cannot access template", err)

    # -- exclusive output policy ---------------------------------------------

    def test_output_is_created_with_mode_0600(self):
        code, _, err = self.convert_gremlins(gremlins_fixture())
        self.assertEqual(code, 0, err)
        self.assertEqual(stat.S_IMODE(os.stat(self.out).st_mode), 0o600)

    def test_output_refuses_to_clobber_existing_file(self):
        with open(self.out, "w", encoding="utf-8") as handle:
            handle.write("DO NOT CLOBBER")
        code, out, err = self.convert_gremlins(gremlins_fixture())
        self.assertEqual(code, 1)
        with open(self.out, "r", encoding="utf-8") as handle:
            self.assertEqual(handle.read(), "DO NOT CLOBBER")
        self.assertIn("refusing to overwrite", err)

    def test_output_parent_directory_must_exist(self):
        target = os.path.join(self.tmp, "no-such-dir", "report.html")
        source = self.write_gremlins(gremlins_fixture())
        code, _, err = self.run_main(
            "--tool", "gremlins", "--input", source, "--output", target,
            "--template", self.template(),
        )
        self.assertEqual(code, 1)
        self.assertFalse(os.path.exists(os.path.join(self.tmp, "no-such-dir")))
        self.assertIn("refusing to create it", err)

    def test_output_create_race_never_touches_the_other_file(self):
        victim = "RACE VICTIM: DO NOT DELETE"
        real_open = os.open

        def racing_open(path, *args, **kwargs):
            if os.fspath(path) == self.out:
                with open(self.out, "w", encoding="utf-8") as handle:
                    handle.write(victim)
                raise FileExistsError(errno.EEXIST, "simulated create race", path)
            return real_open(path, *args, **kwargs)

        with mock.patch.object(os, "open", racing_open):
            code, _, err = self.convert_gremlins(gremlins_fixture())
        self.assertEqual(code, 1)
        with open(self.out, "r", encoding="utf-8") as handle:
            self.assertEqual(handle.read(), victim)
        self.assertIn("refusing to overwrite", err)

    def test_partial_write_failure_cleans_up(self):
        class Exploder:
            def __enter__(self):
                raise OSError("simulated write failure")

            def __exit__(self, *exc):
                return False

        with mock.patch.object(os, "fdopen", lambda *a, **k: Exploder()):
            code, _, err = self.convert_gremlins(gremlins_fixture())
        self.assertEqual(code, 1)
        self.assertFalse(os.path.exists(self.out))
        self.assertIn("simulated write failure", err)

    # -- mutmut meta files -----------------------------------------------------

    def make_mutmut_tree(self):
        """Synthetic mutmut 3.8.1 mutants/ tree shaped exactly like the
        tagged release writes it: module-qualified keys (x_ functions,
        xǁClassǁmethod methods), <stem>.spans files carrying
        {"version": 1, "spans": {...}} keyed by generated function names,
        the full exit-code table, and the tagged extra meta keys."""
        root = os.path.join(self.tmp, "mutants")
        scripts = os.path.join(root, "scripts")
        pkg = os.path.join(root, "pkg")
        os.makedirs(scripts)
        os.makedirs(pkg)
        with open(os.path.join(scripts, "calc.py.meta"), "w",
                  encoding="utf-8") as h:
            json.dump({
                "exit_code_by_key": {
                    "scripts.calc.x_main__mutmut_1": 0,
                    "scripts.calc.x_main__mutmut_2": 1,
                    "scripts.calc.x_helper__mutmut_1": 3,
                    "scripts.calc.x_helper__mutmut_2": None,
                    "scripts.calc.x_helper__mutmut_3": 36,
                    "scripts.calc.x%sCalc%sadd__mutmut_1" % (SEP, SEP): 2,
                    "scripts.calc.x%sCalc%sadd__mutmut_2" % (SEP, SEP): 99,
                    "scripts.calc.x_unspanned__mutmut_1": 5,
                },
                # Tagged meta files carry more than exit_code_by_key.
                "hash_by_function_name": {"x_main__mutmut_orig": "deadbeef"},
            }, h)
        with open(os.path.join(scripts, "calc.py.spans"), "w",
                  encoding="utf-8") as h:
            json.dump({
                "version": 1,
                "spans": {
                    "x_main__mutmut_1": [10, 12],
                    "x_main__mutmut_2": [14, 20],
                    "x_helper__mutmut_1": [30, 31],
                    "x_helper__mutmut_2": [33, 40],
                    "x_helper__mutmut_3": [42, 45],
                    "x%sCalc%sadd__mutmut_1" % (SEP, SEP): [50, 55],
                    "x%sCalc%sadd__mutmut_2" % (SEP, SEP): [57, 60],
                    "x_main__mutmut_orig": [22, 28],
                },
            }, h)
        with open(os.path.join(pkg, "mod.py.meta"), "w", encoding="utf-8") as h:
            json.dump({"exit_code_by_key": {
                "pkg.mod.x%sFoo%sbar__mutmut_3" % (SEP, SEP): 1,
                "pkg.mod.x_baz__mutmut_1": 35,
                "pkg.mod.x_baz__mutmut_2": 37,
                "pkg.mod.x_baz__mutmut_3": -11,
                "pkg.mod.x_baz__mutmut_4": "bad",
                "pkg.mod.x_baz__mutmut_5": 255,
                "pkg.mod.x_baz__mutmut_6": -24,
                "pkg.mod.x_baz__mutmut_7": 24,
                "pkg.mod.x_baz__mutmut_8": 152,
                "pkg.mod.x_baz__mutmut_9": 33,
                "pkg.mod.x_baz__mutmut_10": 34,
            }}, h)
        # No spans file for pkg/mod.py: spans are optional, lines null.
        with open(os.path.join(root, "lib.py.meta"), "w", encoding="utf-8") as h:
            json.dump({"exit_code_by_key": {"lib.x_lib__mutmut_1": 1}}, h)
        return root

    def convert_mutmut(self, root):
        return self.run_main(
            "--tool", "mutmut", "--input", root, "--output", self.out,
            "--template", self.template(),
        )

    def test_mutmut_generated_name_extraction(self):
        named = helper._generated_mutant_name
        self.assertEqual(named("scripts.calc.x_main__mutmut_1"),
                         "x_main__mutmut_1")
        self.assertEqual(
            named("pkg.mod.x%sFoo%sbar__mutmut_3" % (SEP, SEP)),
            "x%sFoo%sbar__mutmut_3" % (SEP, SEP),
        )
        self.assertEqual(named("x_solo__mutmut_5"), "x_solo__mutmut_5")
        # Scanning from the end survives modules that start with x_.
        self.assertEqual(named("x_pkg.x_main__mutmut_1"), "x_main__mutmut_1")
        self.assertIsNone(named("main__mutmut_1"))
        self.assertIsNone(named("scripts.calc.main"))

    def test_mutmut_meta_full_mapping(self):
        code, out, err = self.convert_mutmut(self.make_mutmut_tree())
        self.assertEqual(code, 0, err)
        html, payload = self.payload()
        self.assert_shape(payload)
        self.assertEqual(payload["tool"], "mutmut")
        self.assertEqual(payload["source"], "3 .meta file(s)")
        self.assertEqual(
            payload["metrics"],
            {"total": 20, "killed": 4, "lived": 1, "not_covered": 0,
             "other": 15, "efficacy": 80.0, "coverage": None},
        )
        # mutmut never fabricates NOT_COVERED statuses or coverage.
        statuses = {m["status"] for m in payload["mutations"]}
        self.assertNotIn("NOT_COVERED", statuses)
        self.assertEqual(
            statuses,
            {"LIVED", "KILLED", "UNCHECKED", "TIMEOUT", "CHECK_INTERRUPTED",
             "SUSPICIOUS", "NO_TESTS", "TYPECHECK_CAUGHT", "SEGFAULT",
             "OTHER", "SKIPPED"},
        )
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertEqual(by_id["scripts.calc.x_main__mutmut_1"]["status"], "LIVED")
        self.assertEqual(by_id["scripts.calc.x_main__mutmut_2"]["status"], "KILLED")
        self.assertEqual(by_id["scripts.calc.x_helper__mutmut_1"]["status"], "KILLED")
        self.assertEqual(by_id["scripts.calc.x_helper__mutmut_2"]["status"], "UNCHECKED")
        self.assertEqual(by_id["scripts.calc.x_helper__mutmut_3"]["status"], "TIMEOUT")
        method_one = "scripts.calc.x%sCalc%sadd__mutmut_1" % (SEP, SEP)
        method_two = "scripts.calc.x%sCalc%sadd__mutmut_2" % (SEP, SEP)
        self.assertEqual(by_id[method_one]["status"], "CHECK_INTERRUPTED")
        self.assertEqual(by_id[method_two]["status"], "SUSPICIOUS")
        self.assertEqual(by_id["scripts.calc.x_unspanned__mutmut_1"]["status"],
                         "NO_TESTS")
        bar_method = "pkg.mod.x%sFoo%sbar__mutmut_3" % (SEP, SEP)
        self.assertEqual(by_id[bar_method]["status"], "KILLED")
        self.assertEqual(by_id["pkg.mod.x_baz__mutmut_1"]["status"], "SUSPICIOUS")
        self.assertEqual(by_id["pkg.mod.x_baz__mutmut_2"]["status"],
                        "TYPECHECK_CAUGHT")
        self.assertEqual(by_id["pkg.mod.x_baz__mutmut_3"]["status"], "SEGFAULT")
        self.assertEqual(by_id["pkg.mod.x_baz__mutmut_4"]["status"], "OTHER")
        for suffix in ("5", "6", "7", "8"):
            self.assertEqual(
                by_id["pkg.mod.x_baz__mutmut_" + suffix]["status"], "TIMEOUT")
        self.assertEqual(by_id["pkg.mod.x_baz__mutmut_9"]["status"], "NO_TESTS")
        self.assertEqual(by_id["pkg.mod.x_baz__mutmut_10"]["status"], "SKIPPED")
        self.assertEqual(by_id["lib.x_lib__mutmut_1"]["status"], "KILLED")
        # Source file paths derive from the meta paths.
        self.assertEqual(by_id["scripts.calc.x_main__mutmut_1"]["file"],
                         "scripts/calc.py")
        self.assertEqual(by_id[bar_method]["file"], "pkg/mod.py")
        self.assertEqual(by_id["lib.x_lib__mutmut_1"]["file"], "lib.py")
        # Spans map module-qualified keys through their generated-name
        # tails; a missing spans file or entry means line null.
        self.assertEqual(by_id["scripts.calc.x_main__mutmut_1"]["line"], 10)
        self.assertEqual(by_id["scripts.calc.x_main__mutmut_2"]["line"], 14)
        self.assertEqual(by_id[method_one]["line"], 50)
        self.assertEqual(by_id[method_two]["line"], 57)
        self.assertIsNone(by_id["scripts.calc.x_unspanned__mutmut_1"]["line"])
        self.assertIsNone(by_id[bar_method]["line"])
        self.assertIsNone(by_id["lib.x_lib__mutmut_1"]["line"])
        self.assertIsNone(by_id["scripts.calc.x_main__mutmut_1"]["column"])
        self.assertEqual(by_id["scripts.calc.x_main__mutmut_1"]["type"], "mutmut")
        joined = "\n".join(payload["warnings"])
        self.assertIn("unrecognized exit codes on 1 mutant(s): 99 (1)", joined)
        self.assertIn("SUSPICIOUS, matching mutmut's own fallback", joined)
        self.assertIn("not integers or null", joined)
        self.assertIn("no recorded exit code (unchecked)", joined)
        self.assertIn("no-tests codes (5/33)", joined)
        self.assertIn("check interrupted by user", joined)
        self.assertIn("classified suspicious", joined)
        self.assertIn("ended in a segfault", joined)
        self.assertIn("5 mutant(s) exited with TIMEOUT", joined)
        self.assertIn("7 mutant line(s) come from span data", joined)
        self.assertIn("best-effort approximations", joined)
        self.assertIn("13 of 20 mutant key(s) could not be matched", joined)
        self.assertIn("no coverage measurement", joined)
        self.assertIn("type field is generic", joined)
        # No generated sources and no stats sidecar in this tree: the
        # enrichment fields exist on every record but stay null, and
        # the payload says so instead of guessing.
        self.assertTrue(all(m["diff"] is None for m in payload["mutations"]))
        self.assertTrue(all(m["tests"] is None for m in payload["mutations"]))
        self.assertIn(
            "0 of 20 mutant key(s) have an exact original-vs-mutated "
            "unified diff", joined,
        )
        self.assertIn("never guessed", joined)
        self.assertIn("no mutmut-stats.json sidecar was found", joined)
        self.assertIn("unknown is not zero tests", joined)
        # The tagged extra meta key is tolerated silently.
        self.assertNotIn("hash_by_function_name", joined)

    def test_mutmut_without_spans_gives_null_lines(self):
        root = os.path.join(self.tmp, "mutants")
        os.makedirs(root)
        with open(os.path.join(root, "solo.py.meta"), "w", encoding="utf-8") as h:
            json.dump({"exit_code_by_key": {"x_f__mutmut_1": 1}}, h)
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertIsNone(payload["mutations"][0]["line"])
        self.assertEqual(payload["metrics"]["killed"], 1)
        self.assertIn("1 of 1 mutant key(s) could not be matched",
                      "\n".join(payload["warnings"]))

    def test_mutmut_spans_version_mismatch_is_treated_as_absent(self):
        root = os.path.join(self.tmp, "mutants")
        os.makedirs(root)
        with open(os.path.join(root, "solo.py.meta"), "w", encoding="utf-8") as h:
            json.dump({"exit_code_by_key": {"solo.x_f__mutmut_1": 1}}, h)
        with open(os.path.join(root, "solo.py.spans"), "w", encoding="utf-8") as h:
            json.dump({"version": 2, "spans": {"x_f__mutmut_1": [5, 6]}}, h)
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertIsNone(payload["mutations"][0]["line"])
        joined = "\n".join(payload["warnings"])
        self.assertIn("version is not 1", joined)
        self.assertIn("(version 2)", joined)

    def test_mutmut_malformed_spans_json_is_treated_as_absent(self):
        root = os.path.join(self.tmp, "mutants")
        os.makedirs(root)
        with open(os.path.join(root, "solo.py.meta"), "w", encoding="utf-8") as h:
            json.dump({"exit_code_by_key": {"solo.x_f__mutmut_1": 1}}, h)
        with open(os.path.join(root, "solo.py.spans"), "w", encoding="utf-8") as h:
            h.write("{broken")
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertIsNone(payload["mutations"][0]["line"])
        joined = "\n".join(payload["warnings"])
        self.assertIn("treated 1 span file(s) as absent", joined)
        self.assertIn("read or parse failure", joined)

    def test_mutmut_spans_with_wrong_shape_is_treated_as_absent(self):
        root = os.path.join(self.tmp, "mutants")
        os.makedirs(root)
        with open(os.path.join(root, "solo.py.meta"), "w", encoding="utf-8") as h:
            json.dump({"exit_code_by_key": {"solo.x_f__mutmut_1": 1}}, h)
        with open(os.path.join(root, "solo.py.spans"), "w", encoding="utf-8") as h:
            json.dump({"version": 1, "spans": ["not-a-map"]}, h)
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertIsNone(payload["mutations"][0]["line"])
        joined = "\n".join(payload["warnings"])
        self.assertIn("not the tagged {version, spans} JSON object", joined)

    def test_mutmut_malformed_span_entries_are_ignored(self):
        root = os.path.join(self.tmp, "mutants")
        os.makedirs(root)
        with open(os.path.join(root, "solo.py.meta"), "w", encoding="utf-8") as h:
            json.dump({"exit_code_by_key": {
                "solo.x_f__mutmut_1": 1, "solo.x_g__mutmut_1": 1,
            }}, h)
        with open(os.path.join(root, "solo.py.spans"), "w", encoding="utf-8") as h:
            json.dump({"version": 1, "spans": {
                "x_f__mutmut_1": "not-a-span", "x_g__mutmut_1": [3, 4],
            }}, h)
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertIsNone(by_id["solo.x_f__mutmut_1"]["line"])
        self.assertEqual(by_id["solo.x_g__mutmut_1"]["line"], 3)
        self.assertIn("ignored 1 malformed span entries",
                      "\n".join(payload["warnings"]))

    def test_mutmut_symlinked_spans_file_is_skipped(self):
        root = os.path.join(self.tmp, "mutants")
        os.makedirs(root)
        with open(os.path.join(root, "solo.py.meta"), "w", encoding="utf-8") as h:
            json.dump({"exit_code_by_key": {"solo.x_f__mutmut_1": 1}}, h)
        real = os.path.join(self.tmp, "real-spans.json")
        with open(real, "w", encoding="utf-8") as h:
            json.dump({"version": 1, "spans": {"x_f__mutmut_1": [9, 10]}}, h)
        os.symlink(real, os.path.join(root, "solo.py.spans"))
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertIsNone(payload["mutations"][0]["line"])
        self.assertIn("skipped 1 symlinked span file(s)",
                      "\n".join(payload["warnings"]))

    def assert_mutmut_error(self, build, message):
        root = build()
        code, out, err = self.convert_mutmut(root)
        self.assertEqual(code, 1)
        self.assertIn("mutation-report: error=", err)
        self.assertIn(message, err)
        self.assertNotIn("mutation-report: tool=", out)
        self.assertFalse(os.path.exists(self.out))

    def test_mutmut_absent_data_is_an_error_not_a_fabricated_report(self):
        def build():
            root = os.path.join(self.tmp, "mutants")
            os.makedirs(root, exist_ok=True)
            return root

        self.assert_mutmut_error(build, "no mutmut data")
        self.assert_mutmut_error(build, "refusing to fabricate")

    def test_mutmut_missing_input_is_an_error(self):
        code, _, err = self.run_main(
            "--tool", "mutmut", "--input",
            os.path.join(self.tmp, "no-mutants-dir"), "--output", self.out,
            "--template", self.template(),
        )
        self.assertEqual(code, 1)
        self.assertIn("does not exist", err)

    def test_mutmut_empty_meta_maps_are_an_error(self):
        def build():
            root = os.path.join(self.tmp, "mutants")
            os.makedirs(root, exist_ok=True)
            with open(os.path.join(root, "a.py.meta"), "w", encoding="utf-8") as h:
                json.dump({"exit_code_by_key": {}}, h)
            return root

        self.assert_mutmut_error(build, "enumerate 0 mutant entries")
        self.assert_mutmut_error(build, "refusing to generate an empty report")

    def test_mutmut_malformed_meta_files_are_errors(self):
        def fresh_root():
            root = os.path.join(self.tmp, "mutants")
            os.makedirs(root, exist_ok=True)
            return root

        def build_invalid_json():
            root = fresh_root()
            with open(os.path.join(root, "a.py.meta"), "w", encoding="utf-8") as h:
                h.write("{broken")
            return root

        def build_missing_map():
            root = fresh_root()
            with open(os.path.join(root, "a.py.meta"), "w", encoding="utf-8") as h:
                json.dump({"something": 1}, h)
            return root

        def build_non_object():
            root = fresh_root()
            with open(os.path.join(root, "a.py.meta"), "w", encoding="utf-8") as h:
                json.dump([1, 2], h)
            return root

        self.assert_mutmut_error(build_invalid_json, "not valid JSON")
        self.assert_mutmut_error(build_missing_map, "no exit_code_by_key")
        self.assert_mutmut_error(build_non_object, "not a JSON object")

    def test_mutmut_skips_symlinked_meta_files(self):
        root = self.make_mutmut_tree()
        link = os.path.join(root, "link.py.meta")
        os.symlink(os.path.join(root, "lib.py.meta"), link)
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        # The symlink is reported once and skipped, not traversed.
        joined = "\n".join(payload["warnings"])
        self.assertIn("skipped 1 symlink(s) in the input tree", joined)
        self.assertIn("link.py.meta", joined)
        self.assertIn("never read", joined)
        self.assertNotIn("link.py", {m["file"] for m in payload["mutations"]})
        self.assertEqual(payload["metrics"]["total"], 20)

    @unittest.skipUnless(hasattr(os, "mkfifo"), "platform without mkfifo")
    def test_mutmut_skips_non_regular_meta_files(self):
        root = self.make_mutmut_tree()
        os.mkfifo(os.path.join(root, "pipe.py.meta"))
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        joined = "\n".join(payload["warnings"])
        self.assertIn("skipped 1 non-regular file(s) in the input tree", joined)
        self.assertIn("pipe.py.meta", joined)
        self.assertEqual(payload["metrics"]["total"], 20)

    def test_mutmut_record_cap_is_a_graceful_error(self):
        root = self.make_mutmut_tree()
        with mock.patch.object(helper, "MAX_MUTATION_RECORDS", 3):
            code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 1)
        self.assertIn("limit", err)
        self.assertFalse(os.path.exists(self.out))

    def test_mutmut_low_priority_flood_never_suppresses_metric_warnings(self):
        root = self.make_mutmut_tree()
        for index in range(80):
            os.symlink(
                os.path.join(root, "lib.py.meta"),
                os.path.join(root, "link%d.py.meta" % index),
            )
        with mock.patch.object(helper, "MAX_WARNINGS", 4):
            code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(payload["metrics"]["total"], 20)
        joined = "\n".join(payload["warnings"])
        # The fidelity warnings survive the symlink flood; the grouped
        # scan note is dropped with an explicit suppression marker.
        self.assertIn("type field is generic", joined)
        self.assertIn("no coverage measurement", joined)
        self.assertIn("additional warning(s) suppressed", joined)
        self.assertNotIn("skipped 80 symlink", joined)

    # -- mutmut per-mutant enrichment: exact diffs + tests -------------------

    def make_enriched_mutmut_tree(self):
        """Synthetic mutants/ tree with generated sources laid out the
        way tagged mutmut 3.8.1 writes them (spans carry their own
        blank separator lines), a class method with a multi-line
        docstring, an async mutant, a no-op mutant whose diff is
        legitimately empty, and a mutmut-stats.json sidecar mixing
        associated, verified-empty, unknown and stale functions. The
        first source line would kill the test process if the file were
        ever executed instead of read as text."""
        root = os.path.join(self.tmp, "mutants")
        scripts = os.path.join(root, "scripts")
        # Callable repeatedly within one test: every artifact is
        # rewritten below, so a rebuilt tree starts clean.
        os.makedirs(scripts, exist_ok=True)
        src_lines = [
            "raise SystemExit(47)  # generated sources are never executed",
        ]
        spans = {}

        def add_func(name, header, body):
            spans[name] = [len(src_lines) + 1, len(src_lines) + 3 + len(body)]
            src_lines.extend(["", "", header, *body])

        def add_method(name, header, body):
            spans[name] = [len(src_lines) + 1, len(src_lines) + 2 + len(body)]
            src_lines.extend(["", header, *body])

        add_func("x_add__mutmut_orig", "def x_add__mutmut_orig(a, b):",
                 ["    return a + b"])
        add_func("x_add__mutmut_1", "def x_add__mutmut_1(a, b):",
                 ["    return a - b"])
        add_func("x_add__mutmut_2", "def x_add__mutmut_2(a, b):",
                 ["    return a + b"])
        src_lines.extend(["", "", "class Calc:"])
        add_method("x%sCalc%sscale__mutmut_orig" % (SEP, SEP),
                   "    def x%sCalc%sscale__mutmut_orig(self, v):" % (SEP, SEP),
                   ['        """Scale a value.',
                    "raw docstring interior keeps its column.",
                    '        """',
                    "        return v * 2"])
        add_method("x%sCalc%sscale__mutmut_1" % (SEP, SEP),
                   "    def x%sCalc%sscale__mutmut_1(self, v):" % (SEP, SEP),
                   ['        """Scale a value.',
                    "raw docstring interior keeps its column.",
                    '        """',
                    "        return v * 3"])
        add_func("x_fetch__mutmut_orig", "async def x_fetch__mutmut_orig(q):",
                 ["    return q"])
        add_func("x_fetch__mutmut_1", "async def x_fetch__mutmut_1(q):",
                 ["    return None"])
        add_func("x_untested__mutmut_orig", "def x_untested__mutmut_orig():",
                 ['    return "safe"'])
        add_func("x_untested__mutmut_1", "def x_untested__mutmut_1():",
                 ['    return "%s"' % ATTACK])
        add_func("x_stale__mutmut_orig", "def x_stale__mutmut_orig(x):",
                 ["    return x"])
        add_func("x_stale__mutmut_1", "def x_stale__mutmut_1(x):",
                 ["    return None"])
        with open(os.path.join(scripts, "calc.py"), "w",
                  encoding="utf-8") as handle:
            handle.write("\n".join(src_lines) + "\n")
        with open(os.path.join(scripts, "calc.py.meta"), "w",
                  encoding="utf-8") as handle:
            json.dump({
                "exit_code_by_key": {
                    "scripts.calc.x_add__mutmut_1": 0,
                    "scripts.calc.x_add__mutmut_2": 1,
                    "scripts.calc.x%sCalc%sscale__mutmut_1" % (SEP, SEP): 1,
                    "scripts.calc.x_fetch__mutmut_1": 3,
                    "scripts.calc.x_untested__mutmut_1": 1,
                    "scripts.calc.x_stale__mutmut_1": 0,
                },
                "hash_by_function_name": {
                    "x_add": "h-add",
                    "x%sCalc%sscale" % (SEP, SEP): "h-scale",
                    "x_fetch": "h-fetch",
                    "x_untested": "h-untested",
                    "x_stale": "h-stale-meta",
                },
            }, handle)
        with open(os.path.join(scripts, "calc.py.spans"), "w",
                  encoding="utf-8") as handle:
            json.dump({"version": 1, "spans": spans}, handle)
        with open(os.path.join(root, helper.TESTS_STATS_FILE_NAME), "w",
                  encoding="utf-8") as handle:
            json.dump({
                "tests_by_mangled_function_name": {
                    "scripts.calc.x_add": [
                        "tests/test_calc.py::test_add",
                        "tests/" + ATTACK,
                    ],
                    "scripts.calc.x%sCalc%sscale" % (SEP, SEP): [
                        "tests/test_calc.py::test_scale",
                    ],
                    "scripts.calc.x_fetch": [],
                    "scripts.calc.x_stale": [
                        "tests/test_calc.py::test_stale",
                    ],
                    "scripts.calc.x_other": [
                        "tests/test_calc.py::test_other",
                    ],
                },
                "function_hashes": {
                    "scripts.calc.x_add": "h-add",
                    "scripts.calc.x%sCalc%sscale" % (SEP, SEP): "h-scale",
                    "scripts.calc.x_fetch": "h-fetch",
                    "scripts.calc.x_stale": "h-stale-stats",
                },
            }, handle)
        return root

    def convert_enriched(self, root=None):
        return self.run_main(
            "--tool", "mutmut", "--input", root or self.make_enriched_mutmut_tree(),
            "--output", self.out, "--template", self.template(),
        )

    def test_mutmut_enrichment_exact_diffs_and_test_associations(self):
        root = self.make_enriched_mutmut_tree()
        code, out, err = self.convert_enriched(root)
        # The generated source was read as text, never imported: the
        # conversion completes although the file raises SystemExit.
        self.assertEqual(code, 0, err)
        html, payload = self.payload()
        self.assert_shape(payload)
        self.assertEqual(payload["metrics"]["total"], 6)
        by_id = {m["id"]: m for m in payload["mutations"]}
        add_one = by_id["scripts.calc.x_add__mutmut_1"]
        self.assertEqual(add_one["status"], "LIVED")
        self.assertEqual(add_one["diff"], ADD_DIFF)
        self.assertEqual(add_one["tests"],
                         ["tests/test_calc.py::test_add", "tests/" + ATTACK])
        self.assertEqual(add_one["line"], 6)
        # A no-op mutant is verified with an empty diff, not null.
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_2"]["diff"], "")
        # A class method: statements render one indent shallower while
        # the multi-line docstring interior keeps its raw column.
        scale = by_id["scripts.calc.x%sCalc%sscale__mutmut_1" % (SEP, SEP)]
        self.assertEqual(scale["diff"], SCALE_DIFF)
        self.assertIn("raw docstring interior keeps its column.",
                      scale["diff"])
        self.assertEqual(scale["tests"], ["tests/test_calc.py::test_scale"])
        # An async function renames and diffs like any other.
        self.assertEqual(by_id["scripts.calc.x_fetch__mutmut_1"]["diff"],
                         FETCH_DIFF)
        # A verified empty association is [], not null.
        self.assertEqual(by_id["scripts.calc.x_fetch__mutmut_1"]["tests"], [])
        # Script injection through the diff and the tests stays data.
        self.assertEqual(by_id["scripts.calc.x_untested__mutmut_1"]["diff"],
                         UNTESTED_DIFF)
        self.assertIsNone(by_id["scripts.calc.x_untested__mutmut_1"]["tests"])
        # No wrong mapping: x_other's association never leaks onto a
        # mutant of another function, and a function missing from the
        # sidecar stays unknown rather than borrowing one.
        for mutation in payload["mutations"]:
            self.assertNotIn("test_other", mutation["tests"] or [])
        joined = "\n".join(payload["warnings"])
        self.assertIn("4 of 6 mutant key(s) have an association", joined)
        self.assertIn("unknown (null), never zero tests", joined)
        # The stale hash withholds only the association, never the diff.
        stale = by_id["scripts.calc.x_stale__mutmut_1"]
        self.assertEqual(stale["diff"], STALE_FN_DIFF)
        self.assertIsNone(stale["tests"])
        self.assertIn("withheld the test association of 1 mutant key(s)",
                      joined)
        self.assertIn("stale stats", joined)
        self.assertIn("6 of 6 mutant key(s) have an exact "
                      "original-vs-mutated unified diff", joined)
        # The generated source is byte-identical afterwards.
        with open(os.path.join(root, "scripts", "calc.py"), "rb") as handle:
            self.assertIn(b"raise SystemExit(47)", handle.read())

    def test_mutmut_enrichment_xss_stays_inside_the_script_element(self):
        template_path = self.template()
        with open(template_path, "r", encoding="utf-8") as handle:
            template_closes = handle.read().count("</script>")
        code, _, err = self.convert_enriched()
        self.assertEqual(code, 0, err)
        html, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        # The attack round-trips as data through both new fields.
        self.assertIn(ATTACK, by_id["scripts.calc.x_untested__mutmut_1"]["diff"])
        self.assertIn("tests/" + ATTACK,
                      by_id["scripts.calc.x_add__mutmut_1"]["tests"])
        # Only the template's own script elements close.
        self.assertEqual(html.count("</script>"), template_closes)
        self.assertNotIn(ATTACK, html)
        self.assertIn("\\u003c/script\\u003e",
                      DATA_SCRIPT_RE.search(html).group(1))

    def test_mutmut_diff_stale_spans_are_refused(self):
        root = self.make_enriched_mutmut_tree()
        spans_path = os.path.join(root, "scripts", "calc.py.spans")
        with open(spans_path, encoding="utf-8") as handle:
            spans = json.load(handle)
        # Point the mutant span at its def line only: the name check
        # still passes, but a function without a body cannot parse —
        # the tagged reader's own index path fails the same way.
        start, _end = spans["spans"]["x_add__mutmut_1"]
        spans["spans"]["x_add__mutmut_1"] = [start + 2, start + 2]
        with open(spans_path, "w", encoding="utf-8") as handle:
            json.dump(spans, handle)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertIsNone(by_id["scripts.calc.x_add__mutmut_1"]["diff"])
        # The line still comes from the (start of the) span entry.
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_1"]["line"], start + 2)
        joined = "\n".join(payload["warnings"])
        self.assertIn("withheld 1 diff(s) whose span index does not match",
                      joined)
        self.assertIn("stale index", joined)
        # Every other mutant keeps its verified diff.
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_2"]["diff"], "")

    def test_mutmut_diff_bodyless_span_is_refused(self):
        root = self.make_enriched_mutmut_tree()
        spans_path = os.path.join(root, "scripts", "calc.py.spans")
        with open(spans_path, encoding="utf-8") as handle:
            spans = json.load(handle)
        # A span collapsed onto a blank separator line strips to text
        # that does not start with the generated def; refused like any
        # stale index.
        start, _end = spans["spans"]["x_stale__mutmut_1"]
        spans["spans"]["x_stale__mutmut_1"] = [start + 1, start + 1]
        with open(spans_path, "w", encoding="utf-8") as handle:
            json.dump(spans, handle)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertIsNone(by_id["scripts.calc.x_stale__mutmut_1"]["diff"])
        self.assertIn("span index does not match",
                      "\n".join(payload["warnings"]))

    def test_mutmut_diff_out_of_bounds_and_reversed_spans_are_refused(self):
        root = self.make_enriched_mutmut_tree()
        spans_path = os.path.join(root, "scripts", "calc.py.spans")
        with open(spans_path, encoding="utf-8") as handle:
            spans = json.load(handle)
        spans["spans"]["x_add__mutmut_1"] = [5, 999999]  # beyond EOF
        spans["spans"]["x_fetch__mutmut_1"] = [40, 39]  # end < start
        with open(spans_path, "w", encoding="utf-8") as handle:
            json.dump(spans, handle)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertIsNone(by_id["scripts.calc.x_add__mutmut_1"]["diff"])
        self.assertIsNone(by_id["scripts.calc.x_fetch__mutmut_1"]["diff"])
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_2"]["diff"], "")

    def test_mutmut_diff_requires_both_spans_of_the_pair(self):
        root = self.make_enriched_mutmut_tree()
        spans_path = os.path.join(root, "scripts", "calc.py.spans")
        with open(spans_path, encoding="utf-8") as handle:
            spans = json.load(handle)
        del spans["spans"]["x_add__mutmut_orig"]
        with open(spans_path, "w", encoding="utf-8") as handle:
            json.dump(spans, handle)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertIsNone(by_id["scripts.calc.x_add__mutmut_1"]["diff"])
        self.assertIsNone(by_id["scripts.calc.x_add__mutmut_2"]["diff"])
        self.assertIn("without a usable span pair",
                      "\n".join(payload["warnings"]))

    def test_mutmut_diff_missing_generated_source_keeps_lines(self):
        root = self.make_enriched_mutmut_tree()
        os.unlink(os.path.join(root, "scripts", "calc.py"))
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        # Spans still give best-effort lines without the source file.
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_1"]["line"], 6)
        self.assertTrue(all(m["diff"] is None for m in payload["mutations"]))
        joined = "\n".join(payload["warnings"])
        self.assertIn("1 meta file(s) have no generated source file next "
                      "to them", joined)
        self.assertIn("0 of 6 mutant key(s) have an exact "
                      "original-vs-mutated unified diff", joined)

    def test_mutmut_diff_symlinked_generated_source_is_skipped(self):
        root = self.make_enriched_mutmut_tree()
        source = os.path.join(root, "scripts", "calc.py")
        real = os.path.join(self.tmp, "real-calc.py")
        os.rename(source, real)
        os.symlink(real, source)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertTrue(all(m["diff"] is None for m in payload["mutations"]))
        joined = "\n".join(payload["warnings"])
        self.assertIn("skipped 1 symlinked generated source file(s)", joined)
        self.assertIn("their diffs stay null", joined)

    @unittest.skipUnless(hasattr(os, "mkfifo"), "platform without mkfifo")
    def test_mutmut_diff_non_regular_generated_source_is_skipped(self):
        root = self.make_enriched_mutmut_tree()
        source = os.path.join(root, "scripts", "calc.py")
        os.unlink(source)
        os.mkfifo(source)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertTrue(all(m["diff"] is None for m in payload["mutations"]))
        joined = "\n".join(payload["warnings"])
        self.assertIn("skipped 1 generated source path(s) that are not "
                      "regular files", joined)

    def test_mutmut_diff_bounds_withhold_oversized_snippets_and_diffs(self):
        root = self.make_enriched_mutmut_tree()
        with mock.patch.object(helper, "MAX_SPAN_LINES", 4):
            code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        # The 6-line method spans exceed a 4-line bound; the 4-line
        # function spans survive.
        self.assertIsNone(
            by_id["scripts.calc.x%sCalc%sscale__mutmut_1" % (SEP, SEP)]["diff"]
        )
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_1"]["diff"],
                         ADD_DIFF)
        self.assertIn("withheld 1 diff(s) whose span snippet exceeds the "
                      "4-line snippet bound",
                      "\n".join(payload["warnings"]))
        # A diff just over the line bound is withheld whole, never cut;
        # the no-op empty diff is one line and survives.
        os.unlink(self.out)
        with mock.patch.object(helper, "MAX_DIFF_LINES", 3):
            code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertIsNone(by_id["scripts.calc.x_add__mutmut_1"]["diff"])
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_2"]["diff"], "")
        joined = "\n".join(payload["warnings"])
        self.assertIn(
            "withheld 5 diff(s) over the 3-line or %d-char diff bound"
            % helper.MAX_DIFF_CHARS, joined,
        )

    def test_mutmut_oversized_generated_source_is_skipped(self):
        root = self.make_enriched_mutmut_tree()
        with mock.patch.object(helper, "MAX_SOURCE_BYTES", 16):
            code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertTrue(all(m["diff"] is None for m in payload["mutations"]))
        joined = "\n".join(payload["warnings"])
        self.assertIn("skipped 1 generated source file(s) over the size "
                      "limit", joined)

    def test_mutmut_tests_sidecar_absent_means_unknown(self):
        root = self.make_enriched_mutmut_tree()
        os.unlink(os.path.join(root, helper.TESTS_STATS_FILE_NAME))
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertTrue(all(m["tests"] is None for m in payload["mutations"]))
        # Diffs do not depend on the sidecar.
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_1"]["diff"],
                         ADD_DIFF)
        joined = "\n".join(payload["warnings"])
        self.assertIn("no mutmut-stats.json sidecar was found", joined)
        self.assertIn("unknown is not zero tests", joined)

    def test_mutmut_tests_sidecar_unreadable_or_malformed_is_unknown(self):
        for content in ('"{broken"', '{"no_such_map": {}}', "[1, 2]"):
            root = self.make_enriched_mutmut_tree()
            with open(os.path.join(root, helper.TESTS_STATS_FILE_NAME), "w",
                      encoding="utf-8") as handle:
                handle.write(content)
            code, _, err = self.convert_enriched(root)
            self.assertEqual(code, 0, err)
            _, payload = self.payload()
            self.assertTrue(
                all(m["tests"] is None for m in payload["mutations"]))
            joined = "\n".join(payload["warnings"])
            self.assertIn("sidecar is unusable", joined)
            self.assertIn("unknown is not zero tests", joined)
            os.unlink(self.out)

    def test_mutmut_tests_symlinked_sidecar_is_never_followed(self):
        root = self.make_enriched_mutmut_tree()
        sidecar = os.path.join(root, helper.TESTS_STATS_FILE_NAME)
        real = os.path.join(self.tmp, "real-stats.json")
        os.rename(sidecar, real)
        os.symlink(real, sidecar)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertTrue(all(m["tests"] is None for m in payload["mutations"]))
        joined = "\n".join(payload["warnings"])
        self.assertIn("skipped 1 symlink(s) in the input tree", joined)
        self.assertIn("no mutmut-stats.json sidecar was found", joined)

    def test_mutmut_tests_malformed_sidecar_entries_are_ignored(self):
        root = self.make_enriched_mutmut_tree()
        sidecar = os.path.join(root, helper.TESTS_STATS_FILE_NAME)
        with open(sidecar, encoding="utf-8") as handle:
            stats = json.load(handle)
        stats["tests_by_mangled_function_name"]["scripts.calc.x_add"] = \
            "not-a-list"
        stats["tests_by_mangled_function_name"]["scripts.calc.x_fetch"] = \
            ["ok", 5]
        with open(sidecar, "w", encoding="utf-8") as handle:
            json.dump(stats, handle)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        # The malformed entries degrade to unknown; the rest survive.
        self.assertIsNone(by_id["scripts.calc.x_add__mutmut_1"]["tests"])
        self.assertIsNone(by_id["scripts.calc.x_fetch__mutmut_1"]["tests"])
        self.assertEqual(by_id["scripts.calc.x_stale__mutmut_1"]["tests"], None)
        self.assertEqual(
            by_id["scripts.calc.x%sCalc%sscale__mutmut_1" % (SEP, SEP)]["tests"],
            ["tests/test_calc.py::test_scale"],
        )
        joined = "\n".join(payload["warnings"])
        self.assertIn("ignored 2 malformed tests_by_mangled_function_name "
                      "entries", joined)

    def test_mutmut_tests_several_sidecars_uses_first_and_warns(self):
        root = self.make_enriched_mutmut_tree()
        nested = os.path.join(root, "scripts")
        with open(os.path.join(nested, helper.TESTS_STATS_FILE_NAME), "w",
                  encoding="utf-8") as handle:
            json.dump({"tests_by_mangled_function_name": {}}, handle)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        # The scan order prefers the shallow (root) sidecar.
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_1"]["tests"],
                         ["tests/test_calc.py::test_add", "tests/" + ATTACK])
        joined = "\n".join(payload["warnings"])
        self.assertIn("found several mutmut-stats.json sidecars", joined)
        self.assertIn("using the first in scan order", joined)

    def test_mutmut_tests_list_bounds_are_disclosed(self):
        root = self.make_enriched_mutmut_tree()
        with mock.patch.object(helper, "MAX_TESTS_PER_MUTANT", 1):
            code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertEqual(by_id["scripts.calc.x_add__mutmut_1"]["tests"],
                         ["tests/test_calc.py::test_add"])
        joined = "\n".join(payload["warnings"])
        # Both x_add mutant keys share the 2-entry association list,
        # so both are cut to the same 1-entry prefix.
        self.assertIn("2 test association list(s) exceeded the 1-entry "
                      "bound", joined)
        self.assertIn("prefix of the recorded association", joined)
        # A single over-long test id is truncated like any input string.
        os.unlink(self.out)
        root = self.make_enriched_mutmut_tree()
        sidecar = os.path.join(root, helper.TESTS_STATS_FILE_NAME)
        with open(sidecar, encoding="utf-8") as handle:
            stats = json.load(handle)
        stats["tests_by_mangled_function_name"]["scripts.calc.x_add"] = \
            ["tests/test_calc.py::" + "x" * 700]
        with open(sidecar, "w", encoding="utf-8") as handle:
            json.dump(stats, handle)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        by_id = {m["id"]: m for m in payload["mutations"]}
        self.assertTrue(by_id["scripts.calc.x_add__mutmut_1"]["tests"][0]
                        .endswith("[+truncated]"))
        self.assertIn("longer than %d characters" % helper.MAX_STR_CHARS,
                      "\n".join(payload["warnings"]))

    def test_mutmut_tests_no_cross_function_mapping(self):
        # A stats file whose only entry maps a different function must
        # not lend its tests to any mutant.
        root = self.make_enriched_mutmut_tree()
        sidecar = os.path.join(root, helper.TESTS_STATS_FILE_NAME)
        with open(sidecar, "w", encoding="utf-8") as handle:
            json.dump({"tests_by_mangled_function_name": {
                "scripts.calc.x_other": ["tests/test_calc.py::test_other"],
            }}, handle)
        code, _, err = self.convert_enriched(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        for mutation in payload["mutations"]:
            self.assertIsNone(mutation["tests"])
            self.assertNotIn("test_other", mutation["tests"] or [])
        joined = "\n".join(payload["warnings"])
        self.assertIn("0 of 6 mutant key(s) have an association", joined)

    def test_mutmut_tests_sidecar_rejected_as_direct_input(self):
        # Passing the per-test sidecar instead of a mutants directory
        # names the confusion instead of a generic schema error.
        root = self.make_enriched_mutmut_tree()
        sidecar = os.path.join(root, helper.TESTS_STATS_FILE_NAME)
        code, _, err = self.run_main(
            "--tool", "mutmut", "--input", sidecar, "--output", self.out,
            "--template", self.template(),
        )
        self.assertEqual(code, 1)
        self.assertIn("per-test stats sidecar", err)
        self.assertIn("pass the mutants/ directory", err)
        self.assertFalse(os.path.exists(self.out))

    def test_mutmut_gremlins_records_keep_the_base_schema(self):
        # Gremlins records never gain the enrichment fields.
        code, _, err = self.convert_gremlins(gremlins_fixture())
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        for mutation in payload["mutations"]:
            self.assertEqual(list(mutation.keys()), MUTATION_KEYS)

    @unittest.skipUnless(
        os.path.isdir(REAL_MUTMUT) and os.path.isfile(REAL_TEMPLATE),
        "no real mutmut artifacts or delivered template available",
    )
    def test_real_mutmut_artifacts_parse_only(self):
        """Read-only, in-memory validation of the real ontology
        artifacts: parse only, no report is written, and the generated
        sources plus sidecars are byte-identical afterwards."""
        meta_path = os.path.join(
            REAL_MUTMUT, "src", "ontology", "core", "vault_codec.py.meta"
        )
        spans_path = meta_path[: -len(".meta")] + ".spans"
        source_path = meta_path[: -len(".meta")]
        sidecar = os.path.join(REAL_MUTMUT, helper.TESTS_STATS_FILE_NAME)
        def snapshot():
            out = []
            for path in (meta_path, spans_path, source_path, sidecar):
                info = os.stat(path)
                out.append((path, info.st_size, info.st_mtime_ns))
            return out
        before = snapshot()
        payload = helper.parse_mutmut(REAL_MUTMUT)
        self.assertEqual(snapshot(), before)
        self.assert_shape(payload)
        self.assertEqual(
            payload["metrics"],
            {"total": 402, "killed": 266, "lived": 94, "not_covered": 0,
             "other": 42, "efficacy": 73.89, "coverage": None},
        )
        mutations = payload["mutations"]
        self.assertEqual(len(mutations), 402)
        # Every mutant's diff verifies against the real spans/sources.
        self.assertTrue(all(m["diff"] is not None for m in mutations))
        self.assertEqual(
            sum(1 for m in mutations if m["tests"] is not None), 360
        )
        # 42 no-tests mutants keep unknown associations, not [].
        no_tests = [m for m in mutations if m["status"] == "NO_TESTS"]
        self.assertEqual(len(no_tests), 42)
        self.assertTrue(all(m["tests"] is None for m in no_tests))
        by_id = {m["id"]: m for m in mutations}
        # Byte-exact reproduction of tagged mutmut 3.8.1 show output
        # for representative mutants (top-level, private, class method
        # with docstring context, class method with dict context,
        # no-tests).
        self.assertEqual(
            by_id["ontology.core.vault_codec.x_decode_metric__mutmut_1"]
            ["diff"],
            REAL_DECODE_DIFF,
        )
        self.assertEqual(
            by_id["ontology.core.vault_codec.x__parse_units_csv__mutmut_2"]
            ["diff"],
            REAL_PARSE_UNITS_DIFF,
        )
        self.assertEqual(
            by_id["ontology.core.vault_codec.x%sMetricRecordPayload%s"
                  "to_snapshot_body__mutmut_1" % (SEP, SEP)]["diff"],
            REAL_METHOD_DOCSTRING_DIFF,
        )
        self.assertEqual(
            by_id["ontology.core.vault_codec.x%sMetricRecordPayload%s"
                  "to_snapshot_body__mutmut_5" % (SEP, SEP)]["diff"],
            REAL_METHOD_DICT_DIFF,
        )
        self.assertEqual(
            by_id["ontology.core.vault_codec.x_slugify__mutmut_1"]["diff"],
            REAL_SLUGIFY_DIFF,
        )
        # The stats sidecar associations round-trip exactly.
        self.assertEqual(
            by_id["ontology.core.vault_codec.x_slugify__mutmut_1"]["tests"],
            None,
        )
        self.assertEqual(
            by_id["ontology.core.vault_codec.x_decode_metric__mutmut_1"]
            ["tests"],
            by_id["ontology.core.vault_codec.x_decode_metric__mutmut_2"]
            ["tests"],
        )
        joined = "\n".join(payload["warnings"])
        self.assertIn("402 of 402 mutant key(s) have an exact "
                      "original-vs-mutated unified diff", joined)
        self.assertIn("360 of 402 mutant key(s) have an association", joined)
        self.assertNotIn("withheld the test association", joined)

    # -- mutmut aggregate stats -------------------------------------------------

    def make_stats_dir(self, stats):
        root = os.path.join(self.tmp, "mutants")
        os.makedirs(root, exist_ok=True)
        with open(os.path.join(root, helper.STATS_FILE_NAME), "w",
                  encoding="utf-8") as handle:
            json.dump(stats, handle)
        return root

    def test_mutmut_stats_tagged_export_converts(self):
        # The exact save_cicd_stats field set, verbatim from the tag.
        root = self.make_stats_dir({
            "killed": 7, "survived": 3, "total": 12, "no_tests": 1,
            "skipped": 1, "suspicious": 0, "timeout": 0,
            "check_was_interrupted_by_user": 0, "segfault": 0,
        })
        code, out, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assert_shape(payload)
        self.assertEqual(
            payload["metrics"],
            {"total": 12, "killed": 7, "lived": 3, "not_covered": 0,
             "other": 2, "efficacy": 70.0, "coverage": None},
        )
        self.assertEqual(payload["mutations"], [])
        joined = "\n".join(payload["warnings"])
        self.assertIn("aggregate-only metrics", joined)
        self.assertIn("mutations table is empty", joined)
        self.assertIn("no coverage measurement", joined)
        self.assertNotIn("do not itemize", joined)
        self.assertIn("mutations=12", out)

    def test_mutmut_stats_only_aggregate_metrics(self):
        root = self.make_stats_dir({"total": 10, "killed": 7, "survived": 3})
        code, out, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assert_shape(payload)
        self.assertEqual(
            payload["metrics"],
            {"total": 10, "killed": 7, "lived": 3, "not_covered": 0,
             "other": 0, "efficacy": 70.0, "coverage": None},
        )
        self.assertEqual(payload["mutations"], [])
        joined = "\n".join(payload["warnings"])
        self.assertIn("aggregate-only metrics", joined)
        self.assertIn("mutations table is empty", joined)
        self.assertIn("no coverage measurement", joined)
        self.assertIn("mutations=10", out)

    def test_mutmut_stats_unitemized_remainder_converts_with_warning(self):
        # total counts not_checked/caught_by_type_check mutants the export
        # omits: a non-negative remainder converts, attributed to other.
        root = self.make_stats_dir({
            "killed": 7, "survived": 3, "total": 15, "no_tests": 1,
            "skipped": 1, "suspicious": 0, "timeout": 0,
            "check_was_interrupted_by_user": 0, "segfault": 0,
        })
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(payload["metrics"]["total"], 15)
        self.assertEqual(payload["metrics"]["other"], 5)
        joined = "\n".join(payload["warnings"])
        self.assertIn("total=15 includes 3 mutant(s)", joined)
        self.assertIn("do not itemize", joined)
        self.assertIn("not_checked", joined)

    def test_mutmut_stats_itemized_buckets_require_exact_total(self):
        # When the export does itemize not_checked, the sum must match.
        coherent = self.make_stats_dir({
            "killed": 7, "survived": 1, "total": 10, "not_checked": 2,
        })
        code, _, err = self.convert_mutmut(coherent)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(payload["metrics"]["total"], 10)
        self.assertEqual(payload["metrics"]["other"], 2)
        self.assertNotIn("do not itemize", "\n".join(payload["warnings"]))

        # A fresh destination for the incoherent variant.
        os.unlink(self.out)
        self.assert_mutmut_error(
            lambda: self.make_stats_dir({
                "killed": 7, "survived": 1, "total": 12, "not_checked": 2,
            }),
            "incoherent stats",
        )

    def test_mutmut_stats_file_accepted_directly_as_input(self):
        stats_path = self.write_json("mutmut-cicd-stats.json",
                                     {"killed": 4, "survived": 1, "skipped": 2})
        code, out, err = self.run_main(
            "--tool", "mutmut", "--input", stats_path, "--output", self.out,
            "--template", self.template(),
        )
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(payload["metrics"]["total"], 7)
        self.assertEqual(payload["metrics"]["other"], 2)
        self.assertEqual(payload["metrics"]["efficacy"], 80.0)

    def test_mutmut_stats_negative_remainder_is_an_error(self):
        self.assert_mutmut_error(
            lambda: self.make_stats_dir({"total": 5, "killed": 7, "survived": 1}),
            "incoherent stats",
        )

    def test_mutmut_stats_unrecognized_schema_is_an_error(self):
        self.assert_mutmut_error(
            lambda: self.make_stats_dir({"foo": 1, "bar": 2}),
            "unrecognized",
        )
        self.assert_mutmut_error(
            lambda: self.make_stats_dir([1, 2]),
            "unrecognized",
        )

    def test_mutmut_stats_zero_mutants_is_an_error(self):
        self.assert_mutmut_error(
            lambda: self.make_stats_dir({"killed": 0, "survived": 0}),
            "0 mutants",
        )

    def test_mutmut_stats_negative_counter_is_an_error(self):
        self.assert_mutmut_error(
            lambda: self.make_stats_dir({"total": 5, "killed": -1, "survived": 5}),
            "non-negative integer",
        )

    def test_mutmut_stats_unknown_keys_warn_but_convert(self):
        root = self.make_stats_dir(
            {"total": 2, "killed": 1, "survived": 1, "surprise": 99}
        )
        code, _, err = self.convert_mutmut(root)
        self.assertEqual(code, 0, err)
        _, payload = self.payload()
        self.assertEqual(payload["metrics"]["total"], 2)
        self.assertIn("unrecognized keys (surprise)",
                      "\n".join(payload["warnings"]))

    # -- CLI behavior -------------------------------------------------------------

    def test_cli_help_and_usage(self):
        result = self.run_cli("--help")
        self.assertEqual(result.returncode, 0)
        for flag in ("--tool", "--input", "--output", "--template"):
            self.assertIn(flag, result.stdout)
        self.assertIn("gremlins", result.stdout)
        self.assertIn("mutmut", result.stdout)

        result = self.run_cli()
        self.assertEqual(result.returncode, 2)
        self.assertIn("--tool", result.stderr)

        result = self.run_cli("--tool", "bogus", "--input", "x", "--output", "y")
        self.assertEqual(result.returncode, 2)
        self.assertIn("invalid choice", result.stderr)

    def test_cli_end_to_end_gremlins(self):
        source = self.write_gremlins(gremlins_fixture())
        result = self.run_cli(
            "--tool", "gremlins", "--input", source, "--output", self.out,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stderr, "")
        self.assertIn("mutation-report: tool=gremlins", result.stdout)
        self.assertIn("mutations=5", result.stdout)
        self.assertIn("mutation-report: output=%s" % self.out, result.stdout)
        self.assertEqual(stat.S_IMODE(os.stat(self.out).st_mode), 0o600)

    def test_cli_error_goes_to_stderr_with_exit_one(self):
        result = self.run_cli(
            "--tool", "gremlins", "--input", os.path.join(self.tmp, "gone.json"),
            "--output", self.out,
        )
        self.assertEqual(result.returncode, 1)
        self.assertIn("mutation-report: error=", result.stderr)
        self.assertNotIn("mutation-report: tool=", result.stdout)
        self.assertFalse(os.path.exists(self.out))

    def test_cli_stdout_stays_bounded(self):
        data = gremlins_fixture()
        # 300 records with a hostile long type string each.
        data["files"][0]["mutations"] = [
            {"type": "X" * 700, "status": "KILLED", "line": i, "column": 1}
            for i in range(300)
        ]
        source = self.write_gremlins(data)
        result = self.run_cli(
            "--tool", "gremlins", "--input", source, "--output", self.out,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertLess(len(result.stdout), 400)
        self.assertLess(len(result.stderr), 400)
        # The hostile strings live escaped in the payload, truncated.
        _, payload = self.payload()
        self.assertTrue(payload["mutations"][0]["type"].endswith("[+truncated]"))


if __name__ == "__main__":
    unittest.main(verbosity=2)
