"""Disposable SQLite float32 cache and exact cosine retrieval. Synthetic data only."""

import os

os.environ["OPENBLAS_NUM_THREADS"] = "1"
import hashlib
import json
import sqlite3
import time
from pathlib import Path

import numpy as np

from cases import cohort
from measure import MODEL, PREFIX

docs, cases = cohort()
DIM = 1024
SPACE = "demo"
VERSION = "last/L2/v1/" + PREFIX


def cache_key(text, scope=SPACE, model=MODEL, version=VERSION, dim=DIM, quant="Q8_0"):
    raw = json.dumps([scope, model, version, dim, quant, text], ensure_ascii=False)
    return hashlib.sha256(raw.encode()).hexdigest()


def store(db, vectors):
    db.execute(
        "create table if not exists vectors (domain text,k text primary key,v blob)"
    )
    with db:
        for doc, v in zip(docs, vectors, strict=True):
            assert v.shape == (DIM,)
            db.execute(
                "insert or ignore into vectors values(?,?,?)",
                (SPACE, cache_key(doc["full"]), v.astype("<f4").tobytes()),
            )
    return np.stack(
        [
            np.frombuffer(
                db.execute(
                    "select v from vectors where domain=? and k=?",
                    (SPACE, cache_key(doc["full"])),
                ).fetchone()[0],
                dtype="<f4",
            )
            for doc in docs
        ]
    )


def retrieve(q, lexical, encode, matrix, allowed):
    if not allowed():
        return [], []
    if q in {d["key"] for d in docs}:
        return lexical, lexical
    try:
        v = encode()
    except (TimeoutError, ConnectionError):
        return ([], lexical) if allowed() else ([], [])
    top = np.argsort(-(matrix @ v), kind="stable")[:5].tolist()
    score = {}
    for items in (lexical, top):
        for i, k in enumerate(items):
            score[k] = score.get(k, 0) + 1 / (61 + i)
    if not allowed():
        return [], []
    return top, sorted(score, key=score.get, reverse=True)[:5]


def checks(matrix, v):
    assert (
        len(
            {
                cache_key("x"),
                cache_key("y"),
                cache_key("x", model="new"),
                cache_key("x", quant="Q4"),
                cache_key("x", scope="other"),
                cache_key("x", dim=512),
                cache_key("x", version="new"),
            }
        )
        == 7
    )

    def forbidden():
        raise AssertionError("unexpected model call")

    for error in (TimeoutError, ConnectionError):

        def offline(error=error):
            raise error

        assert retrieve("query", [1], offline, matrix, lambda: True) == ([], [1])
    assert retrieve("HOME-127", [24], forbidden, matrix, lambda: True) == ([24], [24])
    assert retrieve("query", [1], forbidden, matrix, lambda: False) == ([], [])
    grants = iter([True, False])
    assert retrieve("query", [1], lambda: v, matrix, lambda: next(grants)) == ([], [])


def run():
    data = np.load("vectors.npz")
    lex = json.loads(Path("lex.json").read_text(encoding="utf-8-sig"))
    with sqlite3.connect("trial.sqlite") as db:
        matrix = store(db, data["full"])
        before = db.total_changes
        assert (
            np.array_equal(matrix, store(db, data["full"]))
            and before == db.total_changes
        )
        with sqlite3.connect(":memory:") as scratch:
            assert np.array_equal(matrix, store(scratch, data["full"]))
    checks(matrix, data["query"][0])
    rows = []
    queries = iter(data["query"])
    times = []
    for case, base in zip(cases, lex, strict=True):
        assert case["q"] == base["q"]
        query = None if case["kind"] == "id" else next(queries)
        for _ in range(40):
            start = time.perf_counter_ns()
            top, rrf = retrieve(
                case["q"], base["lex"], lambda query=query: query, matrix, lambda: True
            )
            times.append((time.perf_counter_ns() - start) / 1e6)
        row = dict(
            **case, **{k: base[k] for k in ("lex", "ms")}, vector=top, hybrid=rrf
        )
        if query is not None:
            for field in ("title", "body"):
                row[field] = np.argsort(-(data[field] @ query), kind="stable")[
                    :5
                ].tolist()
        rows.append(row)
    Path("rank.json").write_text(json.dumps(rows, ensure_ascii=False), encoding="utf8")
    print(
        "hot search ms",
        np.percentile(times, [50, 95]),
        "bytes",
        Path("trial.sqlite").stat().st_size,
    )
    for field in ("lex", "title", "body", "vector", "hybrid"):
        eligible = [r for r in rows if r["kind"] not in ("negative", "id")]
        print(
            field,
            [sum(r["target"] in r[field][:k] for r in eligible) for k in (1, 5)],
            "/",
            len(eligible),
        )


if __name__ == "__main__":
    run()
