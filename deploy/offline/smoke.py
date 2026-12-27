"""Exercise one trusted offline ZIP on a local Docker Engine. No Hub profile."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import socket
import ssl
import subprocess
import sys
import tempfile
import time
from urllib.request import build_opener, ProxyHandler, HTTPSHandler
from uuid import UUID
import zipfile


def require(condition):
    if not condition:
        raise ValueError("unexpected result")


def exercise(args, report):
    start = time.monotonic()
    env = os.environ.copy()
    env.pop("DOCKER_DEFAULT_PLATFORM", None)
    env.pop("WITCHUP_INSTALL_PORT", None)

    def stage(name):
        report["stage"] = name
        report["timeline_seconds"][name] = round(time.monotonic() - start, 2)

    def run(*cmd, data=b""):
        return subprocess.run(cmd, check=True, input=data, capture_output=True,
                              env=env, timeout=330).stdout.decode().strip()

    def diagnose(phase):
        stage("diagnose_" + phase)
        p = subprocess.run([exe, "--diagnose", home], input=b"", capture_output=True, env=env, timeout=60)
        item = json.loads(p.stdout)
        expected = {"arch": arch, "build": manifest["Revision"][:12],
                    "stage": "services_or_ports" if phase == "stopped" else "ready"}
        if phase != "stopped":
            require(p.returncode == 0 and isinstance(item["system_trust"], bool))
            expected.update(system_trust=item["system_trust"], renew_within_14_days=False)
        else:
            require(p.returncode != 0)
        require(item == expected)
        report.setdefault("diagnosis", {})[phase] = item

    def docker(*cmd):
        return run("docker", *cmd)

    stage("archive")
    with args.zip.open("rb") as f:
        digest = hashlib.file_digest(f, "sha256").hexdigest()
    require(secrets.compare_digest(digest, args.sha256.lower()))
    report.update(sha256=digest, python=sys.version.split()[0], node=run("node", "--version"))
    stage("local_engine")
    require(not env.get("DOCKER_HOST"))
    require(docker("context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
            .startswith(("unix://", "npipe://")))
    server = docker("version", "--format", "{{.Server.Os}}/{{.Server.Arch}}")
    report.update(engine=docker("version", "--format", "{{.Server.Version}}"),
                  platform=server, compose=docker("compose", "version", "--short"))
    before = set(docker("volume", "ls", "-q").splitlines())
    with tempfile.TemporaryDirectory(prefix="wumode smoke ") as tmp:
        root = Path(tmp)
        stage("extract")
        expected = {"README.md", "LICENSE", "THIRD_PARTY_NOTICES.md", "compose.yaml",
                    "manifest.json", "images.tar", "wumode-setup", "wumode-setup.exe"}
        with zipfile.ZipFile(args.zip) as archive:
            require(set(archive.namelist()) == expected and len(archive.namelist()) == len(expected))
            archive.extractall(root)
        manifest = json.loads((root / "manifest.json").read_bytes())
        arch = manifest["Arch"]
        report.update(revision=manifest["Revision"], arch=arch, core=manifest["Core"],
                      postgres=manifest["Postgres"], migration=max(manifest["Migrations"]),
                      emulated=args.simulate_arm64)
        if args.simulate_arm64:
            require(server == "linux/amd64" and arch == "arm64" and os.name == "nt")
            env["DOCKER_DEFAULT_PLATFORM"] = "linux/arm64"
        else:
            require(server == "linux/" + arch)
        exe = root / ("wumode-setup.exe" if os.name == "nt" else "wumode-setup")
        if os.name != "nt":
            exe.chmod(0o700)
        stage("verify")
        run(exe, "--verify")
        home = root / "instance"
        home.mkdir()
        password = secrets.token_urlsafe(36).encode()
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
            env["WUMODE_INSTALL_PORT"] = str(port)
            stage("occupied_port")
            sock.listen()
            try:
                run(exe, "--offline", home, data=password)
            except subprocess.CalledProcessError as e:
                require(b"loopback port unavailable" in e.stderr and not list(home.iterdir()))
            else:
                raise ValueError("occupied port accepted")
        report.update(port=port, network="127.0.0.1", optional_integrations=False)
        origin = "https://127.0.0.1:" + str(port)
        browser = Path(__file__).with_name("smoke.browser.mjs")
        cert = home / "local-cert.pem"

        def verify_windows(phase):
            stage("local_check_" + phase)
            info = json.loads(run(exe, "--check-local", home))
            require(info["origin"] == origin and info["revision"] == manifest["Revision"])
            require(info["ready"] and info["docker_loopback_only"] and info["database_network"] == "none")
            require(info["anonymous_owner_denied"] and info["anonymous_agent_denied"])
            require(info["agent_pairing"] == "not_checked")
            require(info["certificate_sha256"] == hashlib.sha256(
                ssl.PEM_cert_to_DER_cert(cert.read_text())).hexdigest())
            report["system_trust_observed"] = info["system_trust"]
            stage("windows_listener_" + phase)
            listeners = run("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
                            "[Net.NetworkInformation.IPGlobalProperties]::GetIPGlobalProperties()"
                            ".GetActiveTcpListeners() | Where-Object Port -eq " + str(port)
                            + " | ForEach-Object { $_.Address.ToString() }")
            require(set(listeners.splitlines()) == {"127.0.0.1"})
            report["windows_listener"] = "127.0.0.1"

        def visit(phase):
            stage("start_" + phase)
            run(exe, "--up", home)
            if args.diagnose:
                diagnose(phase)
            stage("binding_" + phase)
            ids = docker("ps", "-q", "--filter", "label=com.docker.compose.project=" + project).splitlines()
            require(len(ids) == 2)
            containers = {item["Image"]: item for item in json.loads(docker("inspect", *ids))}
            db = containers[manifest["Postgres"]]
            core = containers[manifest["Core"]]
            require(db["HostConfig"]["NetworkMode"] == "none" and not db["HostConfig"]["PortBindings"])
            require(core["NetworkSettings"]["Ports"] == {
                "9443/tcp": [{"HostIp": "127.0.0.1", "HostPort": str(port)}]})
            stage("tls_" + phase)
            context = ssl.create_default_context(cafile=str(cert))
            client = build_opener(ProxyHandler({}), HTTPSHandler(context=context))
            with client.open(origin + "/api/v1/health/ready", timeout=10) as res:
                require(res.status == 200 and res.url == origin + "/api/v1/health/ready")
            if args.windows_local:
                verify_windows(phase)
            stage("browser_" + phase)
            try:
                result = run("node", browser, origin, cert, phase, data=password)
            except subprocess.CalledProcessError as e:
                # The browser only emits a fixed step name on failure.
                step = e.stderr.decode(errors="ignore").strip()
                if step in {"launch", "login", "project", "task", "readback", "calendar"}:
                    stage(phase + "_" + step)
                raise
            report["browser"] = json.loads(result)["browser"]
            stage("stop_" + phase)
            if args.windows_local and phase == "fresh":
                stage("uninstall_keep_data")
                run(exe, "--uninstall-keep-data", home)
            else:
                run(exe, "--down", home)
            require(not docker("ps", "-aq", "--filter", "label=com.docker.compose.project=" + project))

        try:
            stage("offline")
            run(exe, "--offline", home, data=password)
            record = json.loads((home / "instance.json").read_bytes())
            require(record["Port"] == port and record["Core"] == manifest["Core"] and
                    record["Postgres"] == manifest["Postgres"])
            project = "wumode-" + str(UUID(record["Workspace"])) + "-local"
            original_cert = cert.read_bytes()
            visit("fresh")
            if args.diagnose:
                diagnose("stopped")
            if args.windows_local:
                stage("reinstall")
                run(exe, "--offline", home)
                require(cert.read_bytes() == original_cert and
                        json.loads((home / "instance.json").read_bytes()) == record)
                report["reinstall_preserved_identity"] = True
            visit("restart")
        finally:
            failed_at = report["stage"]
            stage("cleanup")
            record = next((p for p in (home / "instance.json", home / "initializing.json") if p.exists()), None)
            if record:
                ws = str(UUID(json.loads(record.read_bytes())["Workspace"]))
                names = ["wumode-" + ws + "-" + part for part in ("db", "keys", "socket", "tls")]
                require(before.isdisjoint(names))
                owned = set(docker("volume", "ls", "-q", "--filter", "label=wumode.install=" + ws).splitlines())
                require(owned.issubset(names))
                if record.name == "instance.json":
                    run(exe, "--down", home)
                for name in sorted(owned):
                    require(not docker("ps", "-aq", "--filter", "volume=" + name))
                    docker("volume", "rm", name)
                require(not docker("volume", "ls", "-q", "--filter", "label=wumode.install=" + ws))
            report["cleanup"] = "ok"
            report["stage"] = failed_at
    stage("complete")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("zip", type=Path)
    parser.add_argument("sha256", help="expected SHA-256 from the trusted distributor")
    parser.add_argument("--simulate-arm64", action="store_true")
    parser.add_argument("--diagnose", action="store_true", help="check the shareable JSON allowlist on new kits")
    parser.add_argument("--windows-local", action="store_true",
                        help="also check host listeners and a keep-data uninstall with the Windows kit")
    args = parser.parse_args()
    report = {"result": "failed", "timeline_seconds": {}, "manual": ["trusted archive hash"],
              "unverified": ["system trust", "wumode agent CLI", "AI", "LAN", "Tailscale", "device reboot"]}
    try:
        require(not args.windows_local or os.name == "nt")
        exercise(args, report)
        report["result"] = "passed"
    except Exception as error:
        report["error"] = type(error).__name__
    print(json.dumps(report, ensure_ascii=True))
    return int(report["result"] != "passed")


if __name__ == "__main__":
    sys.exit(main())
