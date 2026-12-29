"""Package a pinned Messenger checkout, never the developer's private directory."""
from pathlib import Path
import subprocess
import tarfile

REVISION = "0ac9d14f9654268764b57e8de41f835219c1a42b"
BROKER = {
    "amd64": "eclipse-mosquitto@sha256:22075095e8790eec5592ff3c213b1974cd51aa458275af2f8b0595af4c385df2",
    "arm64": "eclipse-mosquitto@sha256:44ecf60b9f613d1a6c9f92cdb7e897e52d9a1db1eb10b5398704affcc9d79a02",
}
BASE = {
    "amd64": "python@sha256:493c6c74ffc9a9c235ac232846b1fef2820e08dcdf3ac3218b31a9ca074ff66d",
    "arm64": "python@sha256:fef1bf0551bb3484ded65b80d46c43ac63aad610c92c162baccf0350554ece72",
}


def build_services(repo, arch, tmp, image_id):
    platform = "linux/" + arch
    broker = image_id(BROKER[arch], platform)
    image_id(BASE[arch], platform)
    src = tmp / ("messenger-" + arch)
    src.mkdir()
    archive = src.with_suffix(".tar")
    subprocess.run(["git", "-C", repo, "archive", "-o", archive, REVISION, "Dockerfile",
                    "requirements.txt", "messenger"], check=True)
    with tarfile.open(archive) as data:
        data.extractall(src, filter="data")
    recipe = src / "Dockerfile"
    first, rest = recipe.read_text().split("\n", 1)
    if first != "FROM python:3.13-slim":
        raise ValueError("unexpected Messenger base")
    recipe.write_text("FROM " + BASE[arch] + "\n" + rest, newline="\n")
    iid = tmp / ("messenger-id-" + arch)
    subprocess.run(["docker", "build", "--platform", platform, "--pull=false", "--provenance=false",
                    "--label", "org.opencontainers.image.revision=" + REVISION, "--iidfile", iid, src], check=True)
    return dict(Messenger=image_id(iid.read_text().strip(), platform), Broker=broker,
                MessengerRevision=REVISION, BrokerSource=BROKER[arch], MessengerBase=BASE[arch])
