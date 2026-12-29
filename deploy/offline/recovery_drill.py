"""Windows Docker Desktop rehearsal. Only disposable volumes, no real device or profile."""
import argparse
import hashlib
import json
import os
import re
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import tempfile
import time
from uuid import UUID
import zipfile

from smoke import require
from memory_drill import verify_library

HERE = Path(__file__).parent
VERIFY = """
SELECT (SELECT count(*) FROM ticket_work)=1
 AND EXISTS (SELECT FROM documents WHERE body='Restore this document')
 AND EXISTS (SELECT FROM legacy_attachments WHERE content=convert_to('embedded recovery bytes','UTF8')
 AND sha256=encode(sha256(content),'hex'))
 AND EXISTS (SELECT FROM execution_results WHERE payload->>'result'='recovery evidence')
 AND (SELECT count(*) FROM agent_grants)=1
 AND (SELECT count(*) FROM execution_devices)=1;
SELECT EXISTS(SELECT FROM agent_grants WHERE revoked_at IS NULL),
 EXISTS(SELECT FROM execution_devices WHERE revoked_at IS NULL),
 EXISTS(SELECT FROM owner_sessions WHERE revoked_at IS NULL);
"""


def drill(args, report):
    env = os.environ.copy()
    require(os.name == "nt" and not env.get("DOCKER_HOST"))
    env.pop("DOCKER_DEFAULT_PLATFORM", None)
    env.pop("WITCHUP_INSTALL_PORT", None)
    start = time.monotonic()

    def stage(name):
        report["stage"] = name
        report["seconds"][name] = round(time.monotonic()-start, 2)

    def call(*cmd, data=b"", reject=None):
        result = subprocess.run(cmd, input=data, capture_output=True, timeout=330, env=env)
        if reject:
            require(result.returncode != 0 and reject in result.stderr)
        elif result.returncode:
            if report["stage"] == "fixture":
                # Only expose schema identifiers in a failing test, no data values.
                report["fixture_schema"] = re.findall(r'"([a-z_]{1,63})"', result.stderr.decode(errors="ignore").splitlines()[0])
                report["fixture_sql"] = re.findall(r"line (\d+)", result.stderr.decode(errors="ignore"))
                report["fixture_reason"] = [s for s in ("ambiguous", "invalid", "duplicate", "violates", "does not exist", "syntax") if s.encode() in result.stderr]
            # Only emit diagnostic categories. No subprocess output or arguments.
            for code in ("Memory", "database role", "cannot restore", "cannot isolate", "migration failed",
                         "archive", "wrong workspace", "storage check", "PostgreSQL image",
                         "restore requires", "local dump", "cannot publish", "owner or workspace"):
                if code.encode() in result.stderr:
                    report["failure"] = code
                    break
            raise RuntimeError()
        return result.stdout.decode().strip()

    def docker(*cmd, **kw):
        return call("docker", *cmd, **kw)

    require(docker("context", "inspect", "--format", "{{.Endpoints.docker.Host}}").startswith(("npipe://", "unix://")))
    require(docker("version", "--format", "{{.Server.Os}}/{{.Server.Arch}}") == "linux/amd64")
    before = set(docker("volume", "ls", "-q").splitlines())
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = str(sock.getsockname()[1])
    env["WUMODE_INSTALL_PORT"] = port
    env.pop("WUMODE_SERVER_IP", None)
    if args.private_ip:
        env["WUMODE_SERVER_IP"] = args.private_ip
    report["private_clone"] = bool(args.private_ip)
    password = secrets.token_urlsafe(36).encode()
    with tempfile.TemporaryDirectory(prefix="local-recovery-") as tmp:
        root = Path(tmp)
        instances = []

        def kit(name, arch, path, digest):
            stage("verify_" + name)
            with path.open("rb") as f:
                require(hashlib.file_digest(f, "sha256").hexdigest() == digest)
            folder = root / name
            with zipfile.ZipFile(path) as archive:
                require(all(Path(n).name == n for n in archive.namelist()))
                archive.extractall(folder)
            manifest = json.loads((folder / "manifest.json").read_bytes())
            require(manifest["Arch"] == arch)
            report[name] = dict(revision=manifest["Revision"], sha256=digest, arch=arch)
            exe = folder / "wumode-setup.exe"
            call(exe, "--verify")
            return exe

        source = kit("source", "amd64", args.source, args.source_hash)
        x64 = kit("target", "amd64", args.target, args.target_hash)
        arm = kit("emulated", "arm64", args.arm, args.arm_hash)
        old = kit("pre103", "amd64", Path(args.upgrade_from[0]), args.upgrade_from[1]) if args.upgrade_from else None
        require(report["target"]["revision"] == report["emulated"]["revision"])
        stage("key")
        keyfile = root / "drill.key"
        call(x64, "--new-backup-key", keyfile)
        key = keyfile.read_bytes()
        require(len(key) == 32)

        def select(exe):
            if exe == arm:
                env["DOCKER_DEFAULT_PLATFORM"] = "linux/arm64"
            else:
                env.pop("DOCKER_DEFAULT_PLATFORM", None)

        def allocate(name, exe):
            select(exe)
            home = root / name
            home.mkdir()
            instances.append((exe, home))
            return home

        def identity(home):
            record = json.loads((home / "instance.json").read_bytes())
            return str(UUID(record.get("Storage", record["Workspace"])))

        sessions = set()

        def visit(name, exe, home, active):
            select(exe)
            stage(name+"_up")
            call(exe, "--up", home)
            require(json.loads(call(exe, "--check-local", home))["ready"])
            if args.memory_history:
                host = args.private_ip if exe == arm and args.private_ip else "127.0.0.1"
                digest, session = verify_library("https://" + host + ":" + port, home/"local-cert.pem",
                                                  password, name == "fresh", lambda step: stage(name+"_"+step))
                require(report.setdefault("history_digest", digest) == digest and session not in sessions)
                sessions.add(session)
                report["checked_sessions"] = len(sessions)
                stage(name+"_down")
                call(exe, "--down", home)
                return
            project = "wumode-" + identity(home) + "-local"
            db = docker("ps", "-q", "--filter", "label=com.docker.compose.project="+project,
                        "--filter", "label=com.docker.compose.service=db")
            require(db and len(db.splitlines()) == 1)
            sql = ("exec", "-i", "--user", "nobody", db, "psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-d", "wumode")

            host = args.private_ip if exe == arm and args.private_ip else "127.0.0.1"
            origin = "https://" + host + ":" + port

            def browser(phase):
                stage(name+"_browser")
                result = json.loads(call("node", HERE/"smoke.browser.mjs", origin, home/"local-cert.pem", phase, data=password))
                require(report.setdefault("lesson", result["commit"]) == result["commit"])

            if name == "fresh":
                browser("fresh")
                stage("fixture")
                docker(*sql, data=(HERE/"recovery_fixture.sql").read_bytes())
            stage(name+"_data_and_grants")
            require(docker(*sql, data=VERIFY.encode()).splitlines() == ["t", "t|t|t" if active else "f|f|f"])
            if name != "fresh":
                browser("restart")
            stage(name+"_down")
            call(exe, "--down", home)

        def backup(exe, home, name):
            select(exe)
            stage(name+"_backup")
            archive = root / (name+".wmb")
            call(exe, "--backup", home, archive, data=key)
            status = json.loads(call(exe, "--backup-status", home, archive, data=key))
            require(status["authenticated"] and not status["older_than_24h"] and status["schedule"] == "not_managed")
            call(exe, "--backup", home, archive, data=key, reject=b"new backup path")
            return archive

        def schema_step(exe, home, query):
            select(exe)
            call(exe, "--up", home)
            project = "wumode-" + identity(home) + "-local"
            db = docker("ps", "-q", "--filter", "label=com.docker.compose.project="+project,
                        "--filter", "label=com.docker.compose.service=db")
            require(db and len(db.splitlines()) == 1)
            result = docker("exec", "-i", "--user", "nobody", db, "psql", "-XqAt", "-v",
                            "ON_ERROR_STOP=1", "-d", "wumode", data=query.encode())
            call(exe, "--down", home)
            return result

        try:
            if old:
                # Create a clean pre-103 database and a separate, deliberately conflicting fixture.
                for collision in (False, True):
                    name = "collision" if collision else "upgrade"
                    stage(name + "_install")
                    prior = allocate(name + "_old", old)
                    call(old, "--offline", prior, data=password)
                    version = "SELECT max(version_id) FROM goose_db_version WHERE is_applied;"
                    require(schema_step(old, prior, version + (
                        "CREATE TABLE workspace_preferences (conflict boolean);" if collision else "")) == "102")
                    snapshot = backup(x64, prior, name)
                    restored = allocate(name + "_new", x64)
                    stage(name + "_restore")
                    if collision:
                        call(x64, "--restore", restored, snapshot, data=key, reject=b"migration failed")
                        require((restored/"restoring.json").is_file() and not (restored/"instance.json").exists())
                        call(x64, "--up", restored, reject=b"matching instance")
                    else:
                        call(x64, "--restore", restored, snapshot, data=key)
                        require(int(schema_step(x64, restored, version)) >= 103)
                    stage(name + "_source_unchanged")
                    require(schema_step(old, prior, version) == "102")
            original = allocate("original", source)
            stage("install")
            call(source, "--offline", original, data=password)
            visit("fresh", source, original, True)
            archive = backup(x64, original, "outbound")
            stage("negative")
            bad = root / "broken.wmb"
            damaged = bytearray(archive.read_bytes())
            damaged[-1] ^= 1
            bad.write_bytes(damaged)
            target = allocate("clone", arm)
            if args.memory_history:
                call(arm, "--restore", target, root/"missing.wmb", data=key, reject=b"archive")
            call(arm, "--restore", target, archive, data=secrets.token_bytes(32), reject=b"authentication")
            call(arm, "--restore", target, bad, data=key, reject=b"authentication")
            call(arm, "--restore", original, archive, data=key, reject=b"empty directory")
            require(not list(target.iterdir()))
            stage("restore_arm")
            call(arm, "--restore-private" if args.private_ip else "--restore", target, archive, data=key)
            require(identity(target) != identity(original))
            require((target/"local-cert.pem").read_bytes() != (original/"local-cert.pem").read_bytes())
            visit("arm", arm, target, False)
            back = backup(arm, target, "return")
            dest = allocate("return", x64)
            stage("restore_amd")
            call(x64, "--restore", dest, back, data=key)
            require(len({identity(h) for h in (original, target, dest)}) == 3)
            visit("amd", x64, dest, False)
            visit("rollback", source, original, True)
        finally:
            failed_at = report["stage"]
            stage("cleanup")
            for exe, home in reversed(instances):
                select(exe)
                record = next((home/n for n in ("instance.json", "restoring.json", "initializing.json") if (home/n).exists()), None)
                if not record:
                    continue
                meta = json.loads(record.read_bytes())
                ws = str(UUID(meta["Workspace"]))
                storage = str(UUID(meta.get("Storage", ws)))
                names = {"wumode-"+storage+"-"+part for part in ("db", "keys", "socket", "tls", "memory", "files")}
                require(before.isdisjoint(names))
                if record.name == "instance.json":
                    call(exe, "--down", home)
                owned = set(docker("volume", "ls", "-q", "--filter", "label=wumode.install="+ws).splitlines())
                for name in sorted(owned & names):
                    require(not docker("ps", "-aq", "--filter", "volume="+name))
                    docker("volume", "rm", name)
                require(not names.intersection(docker("volume", "ls", "-q").splitlines()))
            report["cleanup"] = "ok"
            report["stage"] = failed_at
    stage("complete")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--memory-history", action="store_true", help="use two versioned projects instead of the SQL fixture (current kits only)")
    parser.add_argument("--private-ip", help="explicit assigned private test interface for the emulated server only")
    parser.add_argument("--upgrade-from", nargs=2, metavar=("PRE103_ZIP", "SHA256"))
    for item in ("source", "target", "arm"):
        parser.add_argument(item, type=Path)
        parser.add_argument(item + "_hash")
    report = {"result": "failed", "seconds": {}, "stage": "preflight",
              "unverified": ["hardware", "pairing", "external files", "scheduler"]}
    try:
        drill(parser.parse_args(), report)
        report["result"] = "passed"
    except Exception as exc:
        report["error"] = type(exc).__name__
    print(json.dumps(report))
    sys.exit(int(report["result"] != "passed"))
