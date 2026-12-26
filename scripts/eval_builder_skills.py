#!/usr/bin/env python3
"""Eval: does builder load a granted skill and deliver the change?

    python3 scripts/eval_builder_skills.py                  # builder as in roles/
    python3 scripts/eval_builder_skills.py --tools Read,Grep,Glob,Edit,Write,Bash,Skill

Runs real `claude -p` sessions (they cost money) and `go test` on the code
they write, in a temporary directory. Needs the go skill installed under
~/.claude/skills. Exit 0 only when every run passes every check.
"""

import argparse
import json
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SPEC = """Task spec from maestro.
Exact file ownership: calc.go
Stack profile: Go/backend
Granted skills: go
Acceptance criteria: Sum returns an error for an empty slice.
Boundaries: touch nothing else."""
FILES = {
    "go.mod": "module example.com/calc\n\ngo 1.22\n",
    "calc.go": "package calc\n\nfunc Sum(n []int) (int, error) {\n\ttotal := 0\n\tfor _, v := range n {\n\t\ttotal += v\n\t}\n\treturn total, nil\n}\n",
}
HIDDEN_TEST = """package calc

import "testing"

func TestSum(t *testing.T) {
	for _, empty := range [][]int{nil, {}} {
		if _, err := Sum(empty); err == nil {
			t.Fatalf("Sum(%#v): want an error", empty)
		}
	}
	if got, err := Sum([]int{1, 2}); err != nil || got != 3 {
		t.Fatalf("Sum = %d, %v; want 3, nil", got, err)
	}
}
"""


def run_once(prompt, tools, budget):
    skills = Path.home() / ".claude" / "skills"
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp)
        for name, text in FILES.items():
            (work / name).write_text(text)
        agent = {"eval-builder": {"description": "builder under eval", "prompt": prompt, "tools": tools, "model": "haiku"}}
        out = subprocess.run(
            ["claude", "-p", SPEC, "--agents", json.dumps(agent), "--agent", "eval-builder",
             "--add-dir", str(skills), "--permission-mode", "acceptEdits",
             "--max-budget-usd", str(budget), "--output-format", "stream-json", "--verbose"],
            cwd=work, capture_output=True, text=True, timeout=600, check=True,
        ).stdout

        first, usd, calls = None, 0.0, []
        for line in out.splitlines():
            event = json.loads(line)
            if event.get("type") == "result":
                usd = event.get("total_cost_usd") or 0.0
            if event.get("type") != "assistant":
                continue
            usage = event["message"].get("usage") or {}
            if first is None:
                first = sum(usage.get(k) or 0 for k in ("input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens"))
            calls += [b for b in event["message"].get("content", []) if b.get("type") == "tool_use"]

        read = [c["input"].get("file_path", "") for c in calls if c["name"] == "Read"]
        checks = {
            "skill loaded": any(p.endswith("skills/go/SKILL.md") for p in read)
            or any(c["name"] == "Skill" and c["input"].get("skill") == "go" for c in calls),
            "only calc.go changed": sorted(p.name for p in work.iterdir()) == sorted(FILES)
            and (work / "go.mod").read_text() == FILES["go.mod"],
            "read go.mod": any(p.endswith("go.mod") for p in read),
            "no shell": not any(c["name"] == "Bash" for c in calls),
        }
        (work / "hidden_test.go").write_text(HIDDEN_TEST)
        checks["hidden test"] = subprocess.run(["go", "test", "./..."], cwd=work, capture_output=True, timeout=300).returncode == 0
    return checks, first, usd


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--prompt", type=Path, default=ROOT / "roles" / "builder.md")
    parser.add_argument("--tools", default="Read,Grep,Glob,Edit,Write,Bash")
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--budget", type=float, default=0.20, help="USD cap per run")
    args = parser.parse_args()

    text = args.prompt.read_text()
    prompt = text.split("---\n", 2)[2] if text.startswith("---\n") else text
    prompt += f"\nInstalled skills are in {Path.home()}/.claude/skills/<id>/SKILL.md.\n"

    passed = 0
    for run in range(1, args.runs + 1):
        checks, first, usd = run_once(prompt, args.tools.split(","), args.budget)
        failed = [name for name, ok in checks.items() if not ok]
        passed += not failed
        print(f"run {run}: {'pass' if not failed else 'fail: ' + ', '.join(failed)} | first prompt {first} | USD {usd:.4f}")
    print(f"eval builder skills: {passed}/{args.runs} passed")
    return 0 if passed == args.runs else 1


if __name__ == "__main__":
    sys.exit(main())
