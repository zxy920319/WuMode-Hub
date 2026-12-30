"""Fetch immutable versions after pg_dump, including soft-deleted files."""
import hashlib
import http.client
import json
import ssl
import sys
import uuid
from base64 import b64encode
from pathlib import Path
from urllib.parse import urlsplit


def fetch(config, root):
    cfg = json.loads(Path(config).read_text())
    url = urlsplit(cfg["URL"])
    if url.scheme != "https" or not url.path.endswith("/") or url.username:
        raise ValueError("invalid WebDAV endpoint")
    context = ssl.create_default_context(cadata=cfg["CA"])
    auth = b64encode((cfg["User"] + ":" + cfg["Password"]).encode()).decode()

    def get(name):
        conn = http.client.HTTPSConnection(url.hostname, url.port, context=context, timeout=30)
        try:
            conn.request("GET", url.path + name, headers={"Authorization": "Basic " + auth})
            response = conn.getresponse()
            data = response.read(8388609)
            if response.status != 200 or len(data) > 8388608:
                raise RuntimeError("WebDAV backup read failed")
            return data
        finally:
            conn.close()

    marker_name = ".wumode-volume"
    marker = get(marker_name)
    if not cfg["Volume"] or marker.decode().strip() != cfg["Volume"]:
        raise RuntimeError("wrong WebDAV volume")
    root.mkdir(mode=0o700)
    (root / marker_name).write_bytes(marker)
    for line in sys.stdin:
        project, file_id, version, digest = line.strip().split("|")
        ids = [str(uuid.UUID(x)) for x in (project, file_id, version)]
        name = "/".join(["projects", *ids, "content"])
        data = get(name)
        if hashlib.sha256(data).hexdigest() != digest:
            raise RuntimeError("WebDAV backup digest mismatch")
        dest = root / name
        dest.parent.mkdir(parents=True, mode=0o700)
        with dest.open("xb") as output:
            output.write(data)


if __name__ == "__main__":
    fetch(sys.argv[1], Path("filestore"))
