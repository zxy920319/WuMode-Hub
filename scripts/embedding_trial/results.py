"""Aggregate the captured synthetic trials. Run in the disposable results folder."""

import csv
import json
from pathlib import Path

import numpy as np

from cases import cohort


def load(file):
    return json.loads(Path(file).read_text(encoding="utf-8-sig"))


def lines(file):
    return [
        json.loads(row) for row in Path(file).read_text(encoding="utf8").splitlines()
    ]


def pct(seq):
    return np.percentile(seq, [50, 95]).round(2).tolist()


def main():
    docs, questions = cohort()
    ranks = load("rank.json")
    assert len(questions) == len(ranks)
    inputs = load("arms.json")
    out = Path("output")
    out.mkdir(exist_ok=True)
    stats = {}
    for device in ["pi", "paced", "pc1000"]:
        times = load(device + "/timing.json")
        result = {"startup_s": times.get("startup_s")}
        for k in ["first", "query", "full", "batch100", "batch1000"]:
            if k not in times:
                continue
            row = times[k]
            result[k] = [
                row["n"],
                row["tokens"],
                pct(row["ms"]),
                round(sum(row["ms"]) / 1000, 3),
            ]
        for size in ["wall100", "wall1000"]:
            if size in times:
                result[size] = round(times[size], 3)
        if device != "pc1000":
            samples = lines(device + "/monitor.jsonl")
            result["max_rss"] = max(s["rss"] for s in samples)
            result["max_temp"] = max(s["temp"] for s in samples)
            result["min_free"] = min(s["free"] for s in samples)
            result["swap_mib"] = sorted({s["swap"] for s in samples})
            for stage in dict.fromkeys(s["phase"] for s in samples):
                group = [s for s in samples if s["phase"] == stage]
                lat = [s["hub"] for s in group if s["hub"] is not None]
                result["sample_" + stage] = [
                    len(group),
                    len(lat),
                    pct(lat) if lat else [],
                    round(max(s["temp"] for s in group), 2),
                    round(float(np.mean([s["cpu"] for s in group])), 1),
                ]
        stats[device] = result
    pi = np.load("pi/vectors.npz")
    pc = np.load("pc1000/vectors.npz")
    slow = np.load("paced/queries.npz")
    sims = {key: float((pi[key] * pc[key]).sum(1).min()) for key in ["query", "full"]}
    sims["paced_query"] = float((pi["query"] * slow["query"]).sum(1).min())
    sims["same_winner"] = int(
        (
            (pi["query"] @ pi["full"].T).argmax(1)
            == (pi["query"] @ pc["full"].T).argmax(1)
        ).sum()
    )
    stats["compatibility"] = sims
    stats["lexical_ms"] = pct([r["ms"] for r in ranks])
    stats["retrieval"] = {}
    for field in ["lex", "title", "body", "vector", "hybrid"]:
        metrics = {}
        for kind in ["literal", "paraphrase", "cross"]:
            group = [r for r in ranks if r["kind"] == kind]
            metrics[kind] = [
                sum(r["target"] in r[field][:k] for r in group) for k in (1, 5)
            ]
        stats["retrieval"][field] = metrics
    for mode, file in [("direct", "scored.jsonl"), ("chat", "chat.jsonl")]:
        if not Path(file).exists():
            continue
        data = lines(file)
        if len(data) != 96:
            print(mode, "incomplete", len(data))
            continue
        assert len({(r["i"], r["arm"]) for r in data}) == 96
        stats[mode] = {}
        trace = []
        for arm in ["plain", "compiler", "hybrid"]:
            group = sorted(
                [row for row in data if row["arm"] == arm], key=lambda row: row["i"]
            )
            assert [r["i"] for r in group] == list(range(len(questions)))

            def match(r):
                return r["answer"].get("record") == questions[r["i"]]["gold"]

            metrics = {
                "right": sum(map(match, group)),
                "input": sum(r["input"] for r in group),
                "output": sum(r["output"] for r in group),
                "ms": pct([r["ms"] for r in group]),
                "seconds": round(sum(r["ms"] for r in group) / 1000, 2),
                "state_branch": sum(
                    r["answer"].get("state") == "todo"
                    and r["answer"].get("branch") == "main"
                    for r in group
                ),
                "failures": sum(r.get("stop", "stop") != "stop" for r in group),
            }
            for kind in ["literal", "paraphrase", "cross", "id", "negative"]:
                metrics[kind] = sum(
                    match(r) for r in group if questions[r["i"]]["kind"] == kind
                )
            stats[mode][arm] = metrics
            for r in group:
                i = r["i"]
                q = questions[i]
                assert inputs[i]["q"] == q["q"] == ranks[i]["q"]
                ids = ranks[i]["hybrid" if arm == "hybrid" else "lex"]
                record = r["answer"].get("record", "")
                trace.append(
                    {
                        "arm": arm,
                        "query": q["q"],
                        "kind": q["kind"],
                        "gold": q["gold"],
                        "answer": record,
                        "correct": int(match(r)),
                        "evidence": " ".join(docs[j]["key"] for j in ids),
                        "target_rank": ids.index(q["target"]) + 1
                        if q["target"] in ids
                        else "",
                        "input": r["input"],
                        "output": r["output"],
                        "ms": round(r["ms"], 2),
                    }
                )
        with open(out / (mode + ".csv"), "w", encoding="utf-8-sig", newline="") as f:
            writer = csv.DictWriter(f, fieldnames=trace[0].keys())
            writer.writeheader()
            writer.writerows(trace)
    print(json.dumps(stats, ensure_ascii=False))
    (out / "stats.json").write_text(
        json.dumps(stats, ensure_ascii=False, indent=2) + "\n", encoding="utf8"
    )


if __name__ == "__main__":
    main()
