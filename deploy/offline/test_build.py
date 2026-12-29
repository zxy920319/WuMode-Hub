import hashlib
import io
import json
import os
from pathlib import Path
import stat
import tarfile
import tempfile
import unittest

import build


class ImageIndex(unittest.TestCase):
    def fixture(self, path, count, tag=False, corrupt=False):
        configs, manifests, entries = [], [], []
        with tarfile.open(path, "w") as archive:
            def put(name, data):
                item = tarfile.TarInfo(name)
                item.size = len(data)
                archive.addfile(item, io.BytesIO(data))

            def blob(data):
                raw = json.dumps(data).encode()
                digest = hashlib.sha256(raw).hexdigest()
                put("blobs/sha256/" + digest, raw)
                return {"digest": "sha256:" + digest, "size": len(raw)}

            layer = blob({"shared": True})
            for i in range(count):
                config = blob(dict(os="linux", architecture="amd64", image=i))
                configs.append(config["digest"])
                if corrupt:
                    config["size"] += 1
                manifest = blob(dict(schemaVersion=2, mediaType="application/vnd.oci.image.manifest.v1+json",
                                     config=config, layers=[layer]))
                manifests.append(manifest["digest"])
                entries.append(dict(Config="blobs/" + config["digest"].replace(":", "/"),
                                    Layers=["blobs/" + layer["digest"].replace(":", "/")],
                                    RepoTags=["existing:latest"] if tag else None))
            put("manifest.json", json.dumps(entries).encode())
            put("index.json", json.dumps({"manifests": [{"digest": manifests[0]}]}).encode())
        return configs, manifests

    def test_complete_untagged_index(self):
        with tempfile.TemporaryDirectory() as work:
            path = Path(work) / "images.tar"
            for count in (2, 4):
                configs, manifests = self.fixture(path, count)
                for pins in (configs, manifests):
                    ids, mapping = build.normalize_images(path, pins[::-1], "amd64")
                    self.assertEqual(ids, dict(zip(pins, configs)))
                    self.assertEqual(mapping, dict(zip(configs, manifests)))
                    with tarfile.open(path) as archive:
                        roots = json.load(archive.extractfile("index.json"))["manifests"]
                        self.assertEqual([r["digest"] for r in roots], manifests)
                        self.assertFalse(any("annotations" in r for r in roots))
                        self.assertEqual(len(json.load(archive.extractfile("manifest.json"))), count)

    def test_reject_foreign_tagged_or_damaged_images(self):
        with tempfile.TemporaryDirectory() as work:
            path = Path(work) / "images.tar"
            configs, _ = self.fixture(path, 2)
            for pins, arch in ((configs, "arm64"), (configs[:1] + ["unknown"], "amd64")):
                with self.assertRaises(ValueError):
                    build.normalize_images(path, pins, arch)
            for option in ("tag", "corrupt"):
                self.fixture(path, 2, **{option: True})
                with self.assertRaises(ValueError):
                    build.normalize_images(path, configs, "amd64")


@unittest.skipUnless(os.name == "posix", "requires POSIX file modes")
class PublicAssets(unittest.TestCase):
    def test_strict_builder_permissions(self):
        with tempfile.TemporaryDirectory() as work:
            context = Path(work)
            web = context / "calendar-dist"
            assets = web / "assets"
            public = [web / "index.html", assets / "app.js", context / "ca-certificates.crt"]
            private = context / "unrelated"
            previous = os.umask(0o077)
            try:
                assets.mkdir(parents=True)
                for path in [*public, private]:
                    path.write_bytes(b"fixture")
                build.set_public_modes(context)
                self.assertEqual(os.umask(0o077), 0o077)
            finally:
                os.umask(previous)

            for path in public:
                self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o644)
                self.assertEqual(path.read_bytes(), b"fixture")
            for path in (web, assets):
                self.assertEqual(stat.S_IMODE(path.stat().st_mode), 0o755)
            self.assertEqual(stat.S_IMODE(private.stat().st_mode), 0o600)
            self.assertEqual(stat.S_IMODE(context.stat().st_mode), 0o700)
