"""Validate both offline build outputs and write one release checksum list."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import zipfile


def digest(stream):
    return hashlib.file_digest(stream, "sha256").hexdigest()


def inspect_kit(path, revision, arch, messages):
    files = {"compose.yaml", "LICENSE", "memory.yaml", "README.md", "images.tar",
             "THIRD_PARTY_NOTICES.md", "wumode-setup", "wumode-setup.exe"}
    if messages:
        files.add("messages.yaml")
    with zipfile.ZipFile(path) as archive:
        if sorted(archive.namelist()) != sorted(files | {"manifest.json"}):
            raise ValueError(f"{path.name}: unexpected or duplicate archive entries")
        m = json.loads(archive.read("manifest.json"))
        if (m["Schema"] != 1 or m["Revision"] != revision or m["Arch"] != arch
                or m["Messaging"] is not messages or m["WindowsLauncher"] != "amd64"
                or set(m["Files"]) != files):
            raise ValueError(f"{path.name}: manifest does not match release")
        roles = ["Postgres", "Core"] + (["Messenger", "Broker"] if messages else [])
        ids = {m[key] for key in roles}
        if len(ids) != len(roles) or ids != set(m["ImageManifests"]):
            raise ValueError(f"{path.name}: wrong image set")
        for name in files:
            with archive.open(name) as stream:
                if digest(stream) != m["Files"][name]:
                    raise ValueError(f"{path.name}: invalid digest for {name}")
        return m


def checksums(revision, base, messaging):
    if not re.fullmatch("[0-9a-f]{40}", revision):
        raise ValueError("specify the full Hub commit")
    lines = []
    cores = {}
    launcher = None
    for folder, messages in [(base, False), (messaging, True)]:
        expected = []
        suffix = "-messages" if messages else ""
        for arch in ("amd64", "arm64"):
            name = f"wumode-{revision[:12]}-linux-{arch}{suffix}.zip"
            path = folder / name
            expected.append(name)
            with path.open("rb") as stream:
                checksum = digest(stream)
            m = inspect_kit(path, revision, arch, messages)
            common = (m["Core"], m["Postgres"], m["Files"]["wumode-setup"])
            if cores.setdefault(arch, common) != common:
                raise ValueError(f"{arch}: inconsistent Hub, PostgreSQL or installer")
            if launcher is None:
                launcher = m["Files"]["wumode-setup.exe"]
            if launcher != m["Files"]["wumode-setup.exe"]:
                raise ValueError("inconsistent Windows launcher")
            lines.append(f"{checksum}  {name}")
        if sorted(p.name for p in folder.glob("*.zip")) != sorted(expected):
            raise ValueError("unexpected ZIP in build directory")
        if sorted((folder / "SHA256SUMS").read_text("ascii").splitlines()) != sorted(lines[-2:]):
            raise ValueError("files differ from original build checksums")
    return "\n".join(sorted(lines, key=lambda line: line[66:])) + "\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("revision")
    parser.add_argument("base", type=Path)
    parser.add_argument("messaging", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    result = checksums(args.revision, args.base, args.messaging)
    with args.output.open("x", encoding="ascii", newline="\n") as out:
        out.write(result)
