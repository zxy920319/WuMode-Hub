"""Rehearse from a local bare snapshot. Never connect to a running Hub."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile


def git(repo, *args):
    return subprocess.check_output(
        ["git", "-C", str(repo), *args], text=True, encoding="utf-8"
    ).strip()


def inventory(repo):
    if git(repo, "rev-parse", "--is-bare-repository") != "true":
        raise ValueError("use an isolated bare snapshot")
    git(repo, "fsck", "--full", "--no-dangling")
    refs = git(repo, "for-each-ref", "--format=%(refname) %(objectname)",
               "refs/heads", "refs/tags")
    objects = sorted(git(repo, "rev-list", "--objects", "--branches", "--tags",
                         "--no-object-names").splitlines())
    return dict(main=git(repo, "rev-parse", "refs/heads/main^{commit}"),
                tree=git(repo, "rev-parse", "refs/heads/main^{tree}"),
                refs=refs.splitlines(), objects=len(objects),
                digest=hashlib.sha256("\n".join(objects).encode()).hexdigest())


def check_copy(repo, expected):
    if git(repo, "remote"):
        raise ValueError("destination has remotes")
    actual = inventory(repo)
    diff = [field for field in expected if expected[field] != actual[field]]
    if diff:
        raise ValueError("copy differs: " + ", ".join(diff))


def rehearse(source, target, indexed):
    source, target = source.resolve(), target.resolve()
    if source == target or source in target.parents or target in source.parents:
        raise ValueError("use separate directories")
    before = inventory(source)
    if before["main"] != indexed:
        raise ValueError("index differs from main")
    if target.exists():
        check_copy(target, before)
    else:
        with tempfile.TemporaryDirectory(dir=target.parent) as tmp:
            stage = Path(tmp) / "library.git"
            git(tmp, "clone", "--quiet", "--bare", "--no-local", str(source), str(stage))
            git(stage, "remote", "remove", "origin")
            check_copy(stage, before)
            if inventory(source) != before:
                raise ValueError("source changed")
            stage.rename(target)
    return dict(before, refs=len(before["refs"]))


def reference_status(link, live):
    """Compare only reference metadata from a fresh scoped Hub read."""
    if not live or live.get("authorized") is not True:
        return "unavailable"
    if live.get("withdrawn"):
        return "withdrawn"
    if not link.get("id") or not link.get("version") or any(
        link.get(k) != live.get(k) for k in ("id", "version", "attachment_refs")
    ):
        return "changed"
    return "current"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("target", type=Path)
    parser.add_argument("indexed")
    print(json.dumps(rehearse(**vars(parser.parse_args()))))
