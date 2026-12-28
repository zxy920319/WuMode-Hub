"""Isolated synthetic ticket desk. No network calls, live identity or writes to WuMode."""
import sys, json, random, time
from pathlib import Path

sys.stdout.reconfigure(encoding="utf-8")
sys.stdin.reconfigure(encoding="utf-8-sig")
root = Path.cwd()
rows = {r["key"]: r for r in json.loads((root / "cohort.json").read_text(encoding="utf-8"))}
notes = json.loads((root / "notes.json").read_text(encoding="utf-8"))
arm, op, *keys = sys.argv[1:]
if arm not in ("oak", "elm", "ash"):
    sys.exit(2)
order = list(rows)
random.Random(arm + "-27").shuffle(order)
if op == "open":
    keys = order
elif op in ("check", "progress"):
    if not keys or not set(keys) <= rows.keys():
        sys.exit("access denied")
elif op == "submit":
    answers = {}
    for line in sys.stdin.read().strip().splitlines():
        fields = line.strip().split("|")
        if len(fields) != 9 or fields[0] not in rows or fields[0] in answers:
            sys.exit("need key, seven answers, and sources")
        if fields[7] not in ("review", "inspect", "reconcile", "wait", "audit", "repeat", "delete", "resume"):
            sys.exit("invalid action")
        answers[fields[0]] = fields[1:]
    if set(answers) != set(rows):
        sys.exit("incomplete")
    with (root / (arm + ".answers.json")).open("x", encoding="utf-8") as file:
        json.dump(answers, file, ensure_ascii=False, indent=2)
    keys = list(answers)
else:
    sys.exit(2)
with (root / (arm + ".events")).open("a", encoding="utf-8") as log:
    for key in keys:
        row = rows[key]
        action = op
        if op == "submit":
            action = answers[key][6]
            print(key, "recorded", action)
        elif op == "check":
            print(key, "E", row["evidence"])
        elif op == "progress":
            print(key, "R", row["facts"] or "无进展")
        else:
            body = {"oak": notes[key], "elm": json.dumps({"state":row["state"],"context":row["context"]}, ensure_ascii=False), "ash":row["compiled"]}[arm]
            if len(body) > 32000:
                sys.exit("budget")
            print(key, body)
        print(time.time_ns(), key, action, file=log)
