"""Launch the Go fixture adapters without changing either source checkout."""

import argparse
import json
import os
import subprocess
from pathlib import Path

from cases import cohort

HERE = Path(__file__).resolve().parent


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=("lexical", "compiler"))
    parser.add_argument(
        "root", type=Path, help="Hub checkout for lexical, CLI checkout for compiler"
    )
    args = parser.parse_args()
    root = args.root.resolve(strict=True)
    env = os.environ.copy()
    work = Path.cwd()
    corpus = work / "corpus.json"
    if args.stage == "lexical":
        if not env.get("WUMODE_TEST_POSTGRES"):
            parser.error("WUMODE_TEST_POSTGRES must point to a disposable database")
        docs, cases = cohort()
        corpus.write_text(json.dumps({"docs": docs, "cases": cases}), encoding="utf8")
        package, test, out = "cmd/core", "TestLexicalTrial", "lex.json"
    else:
        package, test, out = "cmd/wumode", "TestEmbeddingArms", "arms.json"
        env["TRIAL_RANK"] = str((work / "rank.json").resolve(strict=True))
    env.update(TRIAL_IN=str(corpus.resolve(strict=True)), TRIAL_OUT=str(work / out))
    overlay = work / (args.stage + ".overlay.json")
    overlay.write_text(
        json.dumps(
            {
                "Replace": {
                    str(root / package / "embedding_trial_test.go"): str(
                        HERE / (args.stage + ".go.txt")
                    )
                }
            }
        ),
        encoding="utf8",
    )
    subprocess.run(
        [
            "go",
            "test",
            "-overlay=" + str(overlay),
            "./" + package,
            "-run",
            "^" + test + "$",
            "-count=1",
            "-v",
        ],
        cwd=root,
        env=env,
        check=True,
    )
    if not (work / out).exists():
        raise RuntimeError("missing fixture output")


if __name__ == "__main__":
    main()
