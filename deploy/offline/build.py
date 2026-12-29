"""Build local candidate ZIPs from one clean commit. Never push or deploy."""
import hashlib
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[2]
GIT = {
    "amd64": "alpine/git@sha256:371569fd240529c7c94ab1be9f61900536a674b1645b463c7789db60c567cb3f",
    "arm64": "alpine/git@sha256:194670ebd0c081081874ea687be078294c4f80fe0bc685e6cabdf0395755db37",
}
PG = {
    "amd64": "postgres@sha256:a14efa697bb582f59212a4f2005ba9429e8d5d1211c0473420c5355b81413006",
    "arm64": "postgres@sha256:9124959a4a853dcfc415b43f7f57ba1b40cb44358498014d61bcc5dfc44e0767",
}


def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)


def output(*args):
    return run(*args, stdout=subprocess.PIPE).stdout.decode().strip()


def checksum(file):
    with file.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def compile_go(dest, package, system, arch, revision=None):
    env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED="0")
    flags = ["-ldflags", "-X main.kitRevision=" + revision] if revision else []
    run("go", "build", "-tags", "timetzdata", "-trimpath", *flags, "-o", dest,
        "./cmd/" + package, env=env)


def image_id(ref, platform):
    identity, actual = output("docker", "image", "inspect", "--format",
                              "{{.Id}} {{.Os}}/{{.Architecture}}", ref).split()
    if actual != platform:
        raise ValueError(f"{ref} does not match {platform}")
    return identity


def set_public_modes(context):
    # Docker preserves POSIX modes. The scratch image serves these files as UID 65534.
    if os.name != "posix":
        return
    web = context / "calendar-dist"
    web.chmod(0o755)
    for path in web.rglob("*"):
        path.chmod(0o755 if path.is_dir() else 0o644)
    (context / "ca-certificates.crt").chmod(0o644)


def normalize_images(path, identities, arch):
    """Keep docker-save metadata for classic stores and index every untagged OCI image."""
    def blob(descriptor):
        return "blobs/" + descriptor["digest"].replace(":", "/")

    dest = path.with_suffix(".tmp")
    manifests = {}
    configs = {}
    with tarfile.open(path) as source:
        entries = json.load(source.extractfile("manifest.json"))
        if len(entries) != len(identities) or any(e.get("RepoTags") for e in entries):
            raise ValueError("expected only untagged images")
        # A classic docker save of multiple IDs can list just the first in index.json.
        # Match the actual OCI manifests by configuration AND ordered layer paths.
        sizes = {}
        candidates = []
        for item in source:
            if not item.isfile() or not item.name.startswith("blobs/sha256/"):
                continue
            with source.extractfile(item) as data:
                digest = "sha256:" + hashlib.file_digest(data, "sha256").hexdigest()
            if item.name != "blobs/" + digest.replace(":", "/") or digest in sizes:
                raise ValueError("unexpected image blob")
            sizes[digest] = item.size
            if item.size <= 1024 * 1024:
                try:
                    doc = json.load(source.extractfile(item))
                except (ValueError, UnicodeError):
                    continue
                if isinstance(doc, dict) and doc.get("schemaVersion") == 2 and "layers" in doc and "config" in doc:
                    candidates.append((digest, doc))
        roots = []
        for entry in entries:
            matches = [(digest, doc) for digest, doc in candidates
                       if blob(doc["config"]) == entry["Config"] and
                       [blob(layer) for layer in doc["layers"]] == entry["Layers"]]
            if len(matches) != 1:
                raise ValueError("missing or ambiguous image manifest")
            digest, doc = matches[0]
            config = doc["config"]["digest"]
            if any(sizes.get(d["digest"]) != d["size"] for d in [doc["config"], *doc["layers"]]):
                raise ValueError("missing or truncated image blob")
            metadata = json.load(source.extractfile(entry["Config"]))
            if metadata.get("os") != "linux" or metadata.get("architecture") != arch:
                raise ValueError("image platform mismatch")
            # The build daemon may itself identify this image by either digest.
            identity, = set(identities).intersection((config, digest))
            configs[identity] = config
            manifests[config] = digest
            roots.append(dict(mediaType=doc["mediaType"], digest=digest, size=sizes[digest],
                              platform=dict(os="linux", architecture=arch)))
        if len(configs) != len(identities) or len(manifests) != len(identities):
            raise ValueError("archive does not match pinned images")
        with tarfile.open(dest, "w") as target:
            for item in source.getmembers():
                if item.name != "index.json":
                    target.addfile(item, source.extractfile(item) if item.isfile() else None)
            index = json.dumps(dict(schemaVersion=2, mediaType="application/vnd.oci.image.index.v1+json",
                                    manifests=roots)).encode()
            info = tarfile.TarInfo("index.json")
            info.size = len(index)
            target.addfile(info, io.BytesIO(index))
    dest.replace(path)
    return configs, manifests


def package(arch, revision, dest, tmp, messenger):
    platform = "linux/" + arch
    print("Packaging", platform, revision, flush=True)
    pg = image_id(PG[arch], platform)
    git = image_id(GIT[arch], platform)
    context = tmp / ("context-" + arch)
    context.mkdir()
    shutil.copy("deploy/offline/Dockerfile", context)
    shutil.copytree("apps/web/calendar-dist", context / "calendar-dist")
    compile_go(context / "core", "core", "linux", arch, revision)
    # Only Git's built-ins and their runtime libraries. No shell, SSH or transport helpers.
    machine = {"amd64": "x86_64", "arm64": "aarch64"}[arch]
    for path in ("usr/bin/git", f"lib/ld-musl-{machine}.so.1", "usr/lib/libpcre2-8.so.0",
                 "usr/lib/libz.so.1"):
        destfile = context / "runtime" / path
        destfile.parent.mkdir(exist_ok=True, parents=True)
        with destfile.open("wb") as file:
            run("docker", "run", "--rm", "--network=none", "--pull=never",
                "--platform", platform, "--entrypoint", "cat", git, "/" + path, stdout=file)
    with (context / "ca-certificates.crt").open("wb") as file:
        run("docker", "run", "--rm", "--network=none", "--pull=never",
            "--platform", platform, "--entrypoint", "cat", pg,
            "/etc/ssl/certs/ca-certificates.crt", stdout=file)
    set_public_modes(context)
    iid = tmp / ("id-" + arch)
    run("docker", "build", "--network=none", "--pull=false", "--provenance=false",
        "--platform", platform, "--label", "org.opencontainers.image.revision=" + revision,
        "--iidfile", iid, context)
    core = image_id(iid.read_text().strip(), platform)
    kit = tmp / arch
    kit.mkdir()
    for name in ("LICENSE", "THIRD_PARTY_NOTICES.md", "deploy/local/compose.yaml",
                 "deploy/offline/README.md", "deploy/offline/memory.yaml"):
        shutil.copy(name, kit)
    compile_go(kit / "wumode-setup", "wumode-setup", "linux", arch)
    # Leave the legacy compose recipe loopback-only. Only kit launchers
    # validate and set the persisted private address.
    compose = kit / "compose.yaml"
    text = compose.read_text()
    if text.count("127.0.0.1") != 3:
        raise ValueError("review local compose bindings")
    text = text.replace("host_ip: 127.0.0.1", 'host_ip: "${WUMODE_LOCAL_IP:?missing bind address}"')
    text = text.replace("https://127.0.0.1:", "https://${WUMODE_LOCAL_IP}:")
    text = text.replace('WUMODE_DOCKER_LOCAL: "1"', 'WUMODE_DOCKER_LOCAL: "1"\n      WUMODE_DOCKER_PRIVATE: "${WUMODE_LOCAL_PRIVATE:-}"')
    compose.write_text(text, newline="\n")
    shutil.copy(tmp / "wumode-setup.exe", kit)
    images = kit / "images.tar"
    services = {}
    configs = [core, pg]
    if messenger:
        from messaging import build_services
        services = build_services(messenger, arch, tmp, image_id)
        shutil.copy("deploy/offline/messages.yaml", kit)
        configs.extend([services["Messenger"], services["Broker"]])
    run("docker", "image", "save", "--output", images, *configs)
    ids, manifests = normalize_images(images, configs, arch)
    if services:
        for name in ("Messenger", "Broker"):
            services[name] = ids[services[name]]
    manifest = dict(Schema=1, Revision=revision, Arch=arch, Core=ids[core], Postgres=ids[pg],
                    ImageManifests=manifests,
                    PostgresSource=PG[arch], PostgresVersion="17.12-alpine", GitSource=GIT[arch],
                    WebRoot="/web/calendar/", WindowsLauncher="amd64", Messaging=bool(services), **services,
                    Migrations=sorted(p.name for p in Path("migrations").glob("*.sql")),
                    Files={p.name: checksum(p) for p in kit.iterdir()})
    (kit / "manifest.json").write_text(json.dumps(manifest, indent=2, sort_keys=True) + "\n")
    suffix = "-messages" if services else ""
    path = dest / f"wumode-{revision[:12]}-linux-{arch}{suffix}.zip"
    with zipfile.ZipFile(path, "x", zipfile.ZIP_DEFLATED, compresslevel=3) as archive:
        for file in sorted(kit.iterdir()):
            info = zipfile.ZipInfo.from_file(file, file.name)
            info.create_system = 3
            info.external_attr = (0o100755 if file.name == "wumode-setup" else 0o100644) << 16
            info.compress_type = zipfile.ZIP_DEFLATED
            with archive.open(info, "w") as out, file.open("rb") as src:
                shutil.copyfileobj(src, out)
    return checksum(path) + "  " + path.name + "\n"


def main(dest, messenger=None):
    os.chdir(ROOT)
    if os.getenv("DOCKER_HOST") or not output("docker", "context", "inspect", "--format",
            "{{.Endpoints.docker.Host}}").startswith(("npipe://", "unix://")):
        raise ValueError("use a local Docker Engine")
    revision = output("git", "rev-parse", "HEAD")

    def verify_source():
        if output("git", "status", "--porcelain") or revision != output("git", "rev-parse", "HEAD"):
            raise ValueError("use a clean checkout at a fixed commit")

    verify_source()
    dest.mkdir(parents=True, exist_ok=False)
    npm = shutil.which("npm.cmd" if os.name == "nt" else "npm")
    run(npm, "ci", "--prefer-offline", "--no-audit", "--no-fund")
    run(npm, "run", "build", "-w", "@wumode/web")
    with tempfile.TemporaryDirectory() as work:
        tmp = Path(work)
        compile_go(tmp / "wumode-setup.exe", "wumode-setup", "windows", "amd64")
        sums = "".join(package(a, revision, dest, tmp, messenger) for a in PG)
    verify_source()
    (dest / "SHA256SUMS").write_text(sums, encoding="ascii", newline="\n")
    print(sums)


if __name__ == "__main__":
    import argparse
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("dest", type=Path)
    parser.add_argument("--messenger", type=Path)
    args = parser.parse_args()
    sys.dont_write_bytecode = True
    main(args.dest.resolve(), args.messenger.resolve() if args.messenger else None)
