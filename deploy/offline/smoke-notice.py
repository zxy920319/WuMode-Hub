"""Run via stdin in the disposable smoke Messenger, never on a user instance."""
import datetime as dt
import json
from pathlib import Path
from urllib.request import build_opener, ProxyHandler, Request

cfg = json.loads(Path("/run/private/service.json").read_bytes())
if cfg["routes"] or set(cfg["users"]) != {"owner"}:
    raise RuntimeError("expected isolated fixture")
token = next(k for k, v in cfg["credentials"].items() if v["role"] == "producer")
expires = (dt.datetime.now(dt.UTC) + dt.timedelta(hours=1)).strftime("%Y-%m-%dT%H:%M:%SZ")
body = dict(version=1, key="smoke", source="witchup-hub", audience="private", revision=1,
            title="Offline delivery test", message="no external recipients", actions=[],
            priority="normal", type="reminder", expires_at=expires)
req = Request("http://127.0.0.1:8787/v1/notices", json.dumps(body).encode(),
              {"Content-Type": "application/json", "Authorization": "Bearer " + token})
with build_opener(ProxyHandler({})).open(req, timeout=5) as res:
    if res.status != 200:
        raise RuntimeError("notice rejected")
