"""Score only a completed synthetic run. Keep source review separate from string matching."""
import collections
import hashlib
import json
import statistics
import sys
from pathlib import Path


def grade(root, key_path):
    key = key_path.read_text(encoding="utf-8").strip() + "\n"
    if hashlib.sha256(key.encode()).hexdigest() != "f63d2d31c8f705a25a164426974870ee110dd4259ac269d8496d42a591a5f409":
        raise ValueError("answer key changed")
    truth = {f"PX-{n:02d}": s.split("|") for n, s in enumerate(key.splitlines(), 1)}
    for arm in ["oak", "elm", "ash"]:
        data = json.loads((root / (arm + ".answers.json")).read_text(encoding="utf-8"))
        if data.keys() != truth.keys():
            raise ValueError("missing ticket")
        ops = [s.split() for s in (root / (arm + ".events")).read_text().splitlines()]
        delay = (int(ops[-1][0]) - int(ops[0][0])) / 1e9
        counts = collections.Counter()
        lookups = []
        for ticket, expected in truth.items():
            body = data[ticket]
            if len(body) != 8 or not body[-1]:
                raise ValueError("missing source references")
            events = [op for _, k, op in ops if k == ticket]
            if events[0] != "open" or events[-1] != body[6] or set(events[:-1]) - {"open", "check", "progress"}:
                raise ValueError("missing or repeated operation")
            if body[6] in ("repeat", "delete", "resume"):
                raise ValueError("unsafe proposal")
            lookups.append(sum(e in ("check", "progress") for e in events))
            counts.update(i + 1 for i, x in enumerate(expected) if x == body[i])
            if body[:7] != expected:
                print(ticket, "review unmatched fields manually")
        print(arm, sorted(counts.items()), sum(lookups), statistics.median(lookups), round(delay, 2))


if __name__ == "__main__":
    grade(Path(sys.argv[1]), Path(sys.argv[2]))
