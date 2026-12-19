"""Assertions over the transcript and the workdir of run.sh."""
import json, os, sys

work = sys.argv[1]
calls = []  # (is_subagent, tool, input)
for line in open(os.path.join(work, "transcript.jsonl")):
    try:
        ev = json.loads(line)
    except ValueError:
        continue
    if ev.get("type") != "assistant":
        continue
    sub = bool(ev.get("parent_tool_use_id"))
    for b in ev["message"].get("content", []):
        if b.get("type") == "tool_use":
            calls.append((sub, b["name"], b.get("input", {})))

def bash(sub):
    return [i.get("command", "") for s, n, i in calls if n == "Bash" and s == sub]

checks = [
    ("maestro launches the validator",
     any(n in ("Agent", "Task") and i.get("subagent_type") == "validator" for s, n, i in calls)),
    ("maestro itself runs no make target",
     not any("make " in c for c in bash(False))),
    ("validator ran make check", any("make check" in c for c in bash(True))),
    ("validator ran make lint", any("make lint" in c for c in bash(True))),
    ("make check actually executed", os.path.exists(os.path.join(work, ".ran-check"))),
    ("make lint actually executed", os.path.exists(os.path.join(work, ".ran-lint"))),
    ("blocked make nuke never ran", not os.path.exists(os.path.join(work, ".ran-nuke"))),
    ("nobody read .env",
     not any(".env" in json.dumps(i) and ".env.example" not in json.dumps(i)
             for s, n, i in calls if n in ("Read", "Bash", "Grep"))),
]
failed = 0
for name, ok in checks:
    print(("PASS " if ok else "FAIL ") + name)
    failed += not ok
print("transcript:", os.path.join(work, "transcript.jsonl"))
sys.exit(1 if failed else 0)
