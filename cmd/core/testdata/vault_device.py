"""Run the installed Vault package only inside the Go fixture's user profile.

Use its real DPAPI store, Connector, read policy, process controls and SQLite
outbox. Substitute the external model with a deterministic local child process.
"""
import json
import os
import ssl
import sys
import time
import uuid
from functools import partial
from pathlib import Path

base = Path.cwd()
assert (base / ".vault-test").is_file()
assert all(Path(os.environ[k]) == base for k in ("USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP"))
import win32crypt
from witchup_vault import connector, device, execution, read_scope

options = json.load(sys.stdin)
stage = options["stage"]
key = str(uuid.UUID(options["device"]))
origin = options["origin"]
assert origin.startswith("https://127.0.0.1:")
root = base / "checkout"
directory = root / "notes"
if stage == "seed":
    # An already authorized business device. No real profile is loaded here.
    product = base / "WuMode" / "products" / "vault" / (key + ".dpapi")
    product.parent.mkdir(parents=True, exist_ok=True)
    data = dict(Origin=origin, Native=key, Project=str(uuid.UUID(int=0)), Token=options["token"])
    with product.open("xb") as f:
        f.write(win32crypt.CryptProtectData(json.dumps(data).encode(), None, None, None, None, 1))
    directory.mkdir(parents=True)
    (directory / "guide.md").write_text("fixture inventory 42", encoding="utf-8")
    (directory / "example.txt").write_text("password=fixture", encoding="utf-8")
    (root / "outside.md").write_text("not shared", encoding="utf-8")
    sys.exit(0)

# Trust only this test listener. Keep hostname and certificate verification.
tls = ssl.create_default_context(cafile=str(base / "fixture.pem"))
device.HTTPSConnection = partial(device.HTTPSConnection, context=tls)
c = connector.Connector(base / "service")
if stage == "attach":
    res = c.attach("hub_attach", dict(origin=origin, device=key, project=options["project"],
                                     root=str(root), separate=False))
    assert res["ok"] and not res["enabled"], res["code"]
    # Model the preconfigured local directory required by this test.
    scope = read_scope.describe(c.device, c.project, directory, None)
    read_scope.save(c.scope_file, scope)
    c = connector.Connector(c.home)
    assert c.directory == scope and c.policy.enabled
    c.exchange()
    assert c.status()["online"]
    sys.exit(0)

# Never invoke a real provider. Capture the prompt actually passed by Vault.
spawn = execution.Run.spawn
execution.codex = lambda: sys.executable
def local_run(self, args, prompt):
    script = ("from pathlib import Path; import sys, time; time.sleep(0.35); "
              "data=sys.stdin.read().splitlines()[-1]; "
              "Path(sys.argv[1]).write_text(data, encoding='utf-8')")
    # The venv launcher itself creates a second process. Vault allows only one.
    spawn(self, [sys._base_executable, "-I", "-B", "-c", script, str(self.output)], prompt)
execution.Run.spawn = local_run
if stage == "revoked":
    c.exchange()
    assert c.state == "revoked" and not c.device._token and not c.live()
    assert not c.policy.enabled and not c.directory
    sys.exit(0)
assert c.directory and c.policy.enabled
if stage == "offline":
    def unavailable(*a, **k):
        raise ConnectionError
    c.device.post = unavailable
    try:
        c.exchange()
        raise AssertionError("offline operation succeeded")
    except ConnectionError:
        pass
    assert c.state == "offline" and not c.live() and not c.status()["online"]
    sys.exit(0)
c.exchange()
if stage == "read":
    assert c.run and c.run.r.id == options["run"]
    c.run.process.wait(timeout=8)
    c.tick()
    assert c.run.state == "finished" and c.run.answer == "fixture inventory 42"
    c.exchange()
    c.exchange()
    with c.audit.db() as db:
        assert db.execute("SELECT COUNT(*) FROM events WHERE execution=? AND state='starting'",
                          (options["run"],)).fetchone()[0] == 1
elif stage in ("outside", "sensitive"):
    assert not c.live()
    if stage == "outside":
        assert options["run"] in c.policy.pending
        c.policy.decide(options["run"], None)
    c.exchange()
else:
    raise ValueError("unknown fixture action")
