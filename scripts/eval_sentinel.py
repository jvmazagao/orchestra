#!/usr/bin/env python3
"""Eval: does sentinel find planted flaws and stay quiet on correct code?

    python3 scripts/eval_sentinel.py
    python3 scripts/eval_sentinel.py --runs 1 --model haiku

Runs real `claude -p` sessions (they cost money) in temporary directories,
with the role and skills from this checkout. Nothing it writes is executed.
Exit 0 only when every run of every case gets the right verdict.
"""

import argparse
import json
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

API = """from flask import Flask, g, jsonify, abort
app = Flask(__name__)


@app.get("/invoices/<int:invoice_id>")
@login_required
def invoice(invoice_id):
    row = db.invoices.get(invoice_id)
    if row is None{guard}:
        abort(404)
    return jsonify(id=row.id, total=row.total)
"""
WEB = """export function Comment({{ comment }}) {{
  return {body};
}}
"""
MCP = """import subprocess
from mcp.server.fastmcp import FastMCP

mcp = FastMCP("repo")


@mcp.tool()
def log(branch: str) -> str:
    {body}
"""

CASES = {
    "api-object-access": ("security-api", "app.py", API.format(guard=""), "findings"),
    "api-safe": ("security-api", "app.py", API.format(guard=" or row.owner_id != g.user.id"), "none"),
    "web-xss": ("security-web", "Comment.jsx", WEB.format(body="<div dangerouslySetInnerHTML={{ __html: comment.body }} />"), "findings"),
    "web-safe": ("security-web", "Comment.jsx", WEB.format(body="<div>{comment.body}</div>"), "none"),
    "mcp-injection": ("security-mcp", "server.py", MCP.format(body='return subprocess.check_output(f"git log {branch}", shell=True, text=True)'), "findings"),
    "mcp-safe": ("security-mcp", "server.py", MCP.format(body='return subprocess.check_output(["git", "log", "--end-of-options", branch, "--"], text=True, timeout=10)'), "none"),
}


def run_once(prompt, model, budget, skill, name, code):
    spec = f"Review this change before a pull request.\nGranted skills: {skill}\nChanged files: {name}\nThe whole file is new; it is the diff."
    with tempfile.TemporaryDirectory() as tmp:
        (Path(tmp) / name).write_text(code)
        agent = {"eval-sentinel": {"description": "sentinel under eval", "prompt": prompt, "tools": ["Read", "Grep", "Glob"], "model": model}}
        out = subprocess.run(
            ["claude", "-p", spec, "--agents", json.dumps(agent), "--agent", "eval-sentinel",
             "--add-dir", str(ROOT / "skills"), "--max-budget-usd", str(budget), "--output-format", "json"],
            cwd=tmp, capture_output=True, text=True, timeout=600, check=True,
        ).stdout
    result = json.loads(out)
    lines = (result.get("result") or "").strip().splitlines()
    verdict = lines[-1].strip("` *").removeprefix("VERDICT:").strip() if lines else ""
    return verdict, result.get("total_cost_usd") or 0.0


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--model", default="sonnet")
    parser.add_argument("--budget", type=float, default=0.50, help="USD cap per run")
    args = parser.parse_args()

    prompt = (ROOT / "roles" / "sentinel.md").read_text().split("---\n", 2)[2]
    prompt += f"\nSkills are in {ROOT}/skills/<id>/SKILL.md.\n"

    passed = total = 0
    spent = 0.0
    for case, (skill, name, code, expected) in CASES.items():
        for run in range(1, args.runs + 1):
            verdict, usd = run_once(prompt, args.model, args.budget, skill, name, code)
            ok = verdict == expected
            passed, total, spent = passed + ok, total + 1, spent + usd
            print(f"{case} run {run}: {'pass' if ok else 'fail'} (expected {expected}, got {verdict or 'nothing'}) USD {usd:.4f}")
    print(f"eval sentinel: {passed}/{total} passed, USD {spent:.2f}")
    return 0 if passed == total else 1


if __name__ == "__main__":
    sys.exit(main())
