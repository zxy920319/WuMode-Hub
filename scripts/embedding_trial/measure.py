"""One-shot Linux benchmark, plus an optional PC encoder comparison."""

import os

os.environ["OPENBLAS_NUM_THREADS"] = "1"
import hashlib
import http.client
import json
import subprocess as sp
import sys
import threading
import time
from pathlib import Path

import numpy as np

from cases import cohort

MODEL = "06507c7b42688469c4e7298b0a1e16deff06caf291cf0a5b278c308249c3e439"
IMAGE = "ghcr.io/ggml-org/llama.cpp@sha256:5ade354692800aee8e0892f0652f2c23dd14aa098409d7b9339a681576fb7f9f"
NAME = "wm341-embed"
PREFIX = "Instruct: Given a question, retrieve relevant passages that answer the question\nQuery: "
PORT = 18341
PACED = "--paced" in sys.argv
clock = time.perf_counter
active_container = None
phase = "baseline"
halt = threading.Event()
stop = threading.Event()
docs, cases = cohort()
vectors = {}
timings = {}


def bench(label, data, batch=1):
    global phase
    phase = label
    out, ms, tokens = [], [], 0
    for i in range(0, len(data), batch):
        if halt.is_set():
            raise RuntimeError("safety stop")
        if PACED and i:
            time.sleep(0.7 if batch == 1 else 1.8)
            while (
                int(Path("/sys/class/thermal/thermal_zone0/temp").read_text()) > 71000
            ):
                if halt.wait(2):
                    raise RuntimeError("safety stop")
        if halt.is_set():
            raise RuntimeError("safety stop")
        c = http.client.HTTPConnection("127.0.0.1", PORT, timeout=60)
        body = json.dumps(
            {"input": data[i : i + batch], "model": "qwen3"}, ensure_ascii=False
        ).encode()
        begin = clock()
        c.request("POST", "/v1/embeddings", body, {"Content-Type": "application/json"})
        r = c.getresponse()
        res = json.loads(r.read())
        c.close()
        if r.status != 200:
            raise RuntimeError(str(res)[:240])
        ms.append((clock() - begin) * 1000)
        tokens += res["usage"]["prompt_tokens"]
        out.extend(
            x["embedding"] for x in sorted(res["data"], key=lambda x: x["index"])
        )
    mat = np.array(out, dtype="float32")
    assert mat.shape == (len(data), 1024) and np.isfinite(mat).all()
    mat /= np.linalg.norm(mat, axis=1, keepdims=True)
    timings[label] = {"n": len(data), "tokens": tokens, "ms": ms}
    Path("timing.json").write_text(json.dumps(timings))
    print(
        label,
        len(data),
        tokens,
        "p50/p95 ms",
        np.round(np.percentile(ms, [50, 95]), 2),
        "total s",
        round(sum(ms) / 1000, 2),
        flush=True,
    )
    return mat


def monitor(host):
    try:
        sample(host)
    finally:
        if not stop.is_set():
            halt.set()


def sample(host):
    swap = None
    prev = None
    with open("monitor.jsonl", "w") as f:
        while not stop.is_set():
            start = clock()
            mem = {
                p[0][:-1]: int(p[1]) // 1024
                for p in (
                    l.split() for l in Path("/proc/meminfo").read_text().splitlines()
                )
            }
            cpu = list(
                map(int, Path("/proc/stat").read_text().splitlines()[0].split()[1:9])
            )
            load = (
                0
                if not prev
                else 100 * (1 - (cpu[3] - prev[3]) / max(1, sum(cpu) - sum(prev)))
            )
            prev = cpu
            temp = int(Path("/sys/class/thermal/thermal_zone0/temp").read_text()) / 1000
            swap = swap or mem["SwapFree"]
            pid = Path("server.pid")
            rss = 0
            if pid.exists():
                try:
                    rss = (
                        int(
                            Path("/proc", pid.read_text().strip(), "statm")
                            .read_text()
                            .split()[1]
                        )
                        * os.sysconf("SC_PAGE_SIZE")
                        // 1048576
                    )
                except (ValueError, OSError, IndexError):
                    pass
            if temp >= 78 or mem["MemAvailable"] < 1800 or swap - mem["SwapFree"] > 64:
                halt.set()
            mark = phase
            try:
                c = http.client.HTTPSConnection(host, timeout=2)
                t = clock()
                c.request("GET", "/app/")
                r = c.getresponse()
                r.read()
                ms = (clock() - t) * 1000 if r.status == 200 else None
                c.close()
            except OSError:
                ms = None
            print(
                json.dumps(
                    {
                        "phase": mark,
                        "at": time.time(),
                        "temp": temp,
                        "cpu": load,
                        "free": mem["MemAvailable"],
                        "swap": mem["SwapTotal"] - mem["SwapFree"],
                        "rss": rss,
                        "hub": ms,
                    }
                ),
                file=f,
                flush=True,
            )
            if halt.is_set():
                print("stopping on resource pressure", flush=True)
                # Interrupt only the container started by this run.
                if active_container:
                    sp.run(["docker", "stop", "-t", "1", active_container], check=False)
                return
            stop.wait(max(0, 0.65 - (clock() - start)))


def trial(pc=False):
    global phase
    queries = [PREFIX + x["q"] for x in cases if x["kind"] != "id"]
    bench("first", [queries[0]])
    bench("warmup", queries[:3])
    vectors["query"] = bench("query", queries * 2)[: len(queries)]
    if PACED:
        np.savez("queries.npz", query=vectors["query"])
    for field in [] if PACED else ["full"] if pc else ["full", "title", "body"]:
        vectors[field] = bench(field, [doc[field] for doc in docs], 4)
        np.savez("vectors.npz", **vectors)
    for count in [100] if PACED else [100, 1000]:
        corpus = [docs[i % len(docs)]["full"] + " 批次 " + str(i) for i in range(count)]
        start = clock()
        bench("batch" + str(count), corpus, 4 if PACED else 8)
        timings["wall" + str(count)] = clock() - start
        Path("timing.json").write_text(json.dumps(timings))
    phase = "idle"
    if not pc:
        time.sleep(10)


def main(host):
    global phase, active_container
    with open("qwen.gguf", "rb") as f:
        assert hashlib.file_digest(f, "sha256").hexdigest() == MODEL
    thread = threading.Thread(target=monitor, args=(host,), daemon=True)
    thread.start()
    try:
        time.sleep(20)
        if (
            halt.is_set()
            or not thread.is_alive()
            or int(Path("/sys/class/thermal/thermal_zone0/temp").read_text()) > 67500
        ):
            raise RuntimeError("monitor stopped")
        phase = "startup"
        begin = clock()
        threads = "1" if PACED else "2"
        cid = sp.check_output(
            [
                "docker",
                "run",
                "--rm",
                "-d",
                "--name",
                NAME,
                "--cpus",
                threads,
                "--read-only",
                "--cap-drop",
                "ALL",
                "--security-opt",
                "no-new-privileges",
                "-p",
                f"127.0.0.1:{PORT}:8080",
                "-v",
                str(Path("qwen.gguf").resolve()) + ":/model.gguf:ro",
                IMAGE,
                "-m",
                "/model.gguf",
                "--embedding",
                "--pooling",
                "last",
                "-t",
                threads,
                "-tb",
                threads,
                "-c",
                "2048",
                "-b",
                "512",
                "-ub",
                "512",
                "-np",
                "1",
                "--host",
                "0.0.0.0",
                "--port",
                "8080",
            ],
            text=True,
        ).strip()
        try:
            active_container = cid
            Path("server.pid").write_text(
                sp.check_output(
                    ["docker", "inspect", "--format", "{{.State.Pid}}", cid], text=True
                )
            )
            for _ in range(120):
                try:
                    conn = http.client.HTTPConnection("127.0.0.1", PORT, timeout=2)
                    conn.request("GET", "/health")
                    if conn.getresponse().status == 200:
                        break
                except OSError:
                    pass
                time.sleep(0.25)
            else:
                raise RuntimeError("not ready")
            timings["startup_s"] = clock() - begin
            print("startup", timings["startup_s"], flush=True)
            trial()
        finally:
            with open("server.log", "w") as f:
                sp.run(["docker", "logs", cid], stdout=f, stderr=f, check=False)
            sp.run(["docker", "stop", "-t", "2", cid], check=False)
    finally:
        stop.set()
        thread.join(4)


if __name__ == "__main__":
    if sys.argv[1] == "pc":
        trial(True)
    else:
        main(sys.argv[1])
