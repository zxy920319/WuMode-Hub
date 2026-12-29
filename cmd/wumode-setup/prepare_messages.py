"""Run inside the pinned, network-disabled Messenger image. Never log secrets."""
import datetime as dt
import ipaddress
import json
import os
from pathlib import Path
import secrets
import sys
from cryptography import x509
from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec

workspace, mode = sys.argv[1:]
os.umask(0o077)
hub, config, broker, data = map(Path, ("/hub", "/config", "/broker", "/data"))
mounts = {hub: 65534, config: 10001, broker: 1883, data: 10001}
for directory, uid in mounts.items():
    marker = directory / "instance"
    if not marker.exists():
        if mode != "new" or list(directory.iterdir()):
            sys.exit(1)
        directory.chmod(0o700)
        os.chown(directory, uid, uid)
        marker.write_text(workspace)
    if marker.is_symlink() or marker.read_text() != workspace or directory.stat().st_uid != uid:
        sys.exit(1)


def put(path, content):
    if path.is_symlink():
        sys.exit(1)
    if path.exists():
        if path.read_bytes() != content:
            sys.exit(1)
        return
    if mode != "new":
        sys.exit(1)
    with path.open("xb") as file:
        file.write(content)
        os.fchown(file.fileno(), mounts[path.parent], mounts[path.parent])
        os.fchmod(file.fileno(), 0o400)


service = config / "service.json"
if service.is_symlink() or (broker / "key.pem").is_symlink() or (broker / "cert.pem").is_symlink():
    sys.exit(1)
if not service.exists():
    if mode != "new" or any(p.name != "instance" for d in mounts for p in d.iterdir()):
        sys.exit(1)
    cfg = {
        "gateway": True, "routes": {}, "users": {"owner": ["private", "household"]},
        "credentials": {
            secrets.token_hex(32): {"role": "producer", "id": "witchup-hub",
                                    "audiences": ["private", "household"], "board_user": "owner"},
            secrets.token_hex(32): {"role": "user", "id": "owner"},
        },
        "mqtt": {"host": "127.0.0.1", "port": 8883, "user": "messenger",
                 "password": secrets.token_hex(32), "ca": "/run/private/ca.pem"},
    }
    put(service, json.dumps(cfg).encode())
cfg = json.loads(service.read_bytes())
dbfile = data / "notices.sqlite"
if dbfile.is_symlink() or (mode != "new" and not dbfile.is_file()):
    sys.exit(1)
if not dbfile.exists():
    # Create the empty store as the service user before finalizing installation.
    # A missing database on a later run must never silently become an empty inbox.
    from messenger.store import Store
    pid = os.fork()
    if pid == 0:
        os.setgroups([])
        os.setgid(10001)
        os.setuid(10001)
        Store(str(dbfile), cfg).db.close()
        os._exit(0)
    if os.waitpid(pid, 0)[1] != 0:
        sys.exit(1)
for token, identity in cfg["credentials"].items():
    put(hub / {"user": "owner", "producer": "producer"}[identity["role"]], token.encode())

keyfile = broker / "key.pem"
if not keyfile.exists():
    if (broker / "cert.pem").exists() or (config / "ca.pem").exists():
        sys.exit(1)
    key = ec.generate_private_key(ec.SECP256R1())
    put(keyfile, key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8,
                                   serialization.NoEncryption()))
key = serialization.load_pem_private_key(keyfile.read_bytes(), password=None)
certfile = broker / "cert.pem"
if not certfile.exists():
    if (config / "ca.pem").exists():
        sys.exit(1)
    now = dt.datetime.now(dt.UTC)
    name = x509.Name([x509.NameAttribute(x509.NameOID.COMMON_NAME, "WuMode local MQTT")])
    cert = (x509.CertificateBuilder().subject_name(name).issuer_name(name).public_key(key.public_key())
            .serial_number(x509.random_serial_number()).not_valid_before(now - dt.timedelta(minutes=1))
            .not_valid_after(now + dt.timedelta(days=365))
            .add_extension(x509.SubjectAlternativeName([x509.IPAddress(ipaddress.ip_address("127.0.0.1"))]), False)
            .sign(key, hashes.SHA256()))
    put(certfile, cert.public_bytes(serialization.Encoding.PEM))
put(config / "ca.pem", certfile.read_bytes())
put(broker / "acl", b"""user messenger
topic write witchup/v1/services/messenger/status
topic readwrite witchup/v1/users/owner/notices
topic readwrite witchup/v1/users/owner/board
""")
put(broker / "broker.conf", b"""listener 8883 127.0.0.1
allow_anonymous false
password_file /run/private/passwords
acl_file /run/private/acl
certfile /run/private/cert.pem
keyfile /run/private/key.pem
tls_version tlsv1.2
persistence false
""")
if not (broker / "passwords").exists():
    if mode != "new":
        sys.exit(1)
    # Bootstrap only. Converted in place by the broker image before compose starts.
    put(broker / "initial", ("messenger:" + cfg["mqtt"]["password"] + "\n").encode())
