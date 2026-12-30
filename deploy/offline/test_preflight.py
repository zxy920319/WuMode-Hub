import hashlib
import json
from pathlib import Path
import tempfile
import unittest
import zipfile

from preflight import checksums


class ReleaseSet(unittest.TestCase):
    revision = "a" * 40

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base = Path(temp.name) / "base"
        self.messages = Path(temp.name) / "messages"
        for folder in (self.base, self.messages):
            folder.mkdir()
        self.make()

    def make(self, patch=None, extra=False):
        for folder in (self.base, self.messages):
            messages = folder == self.messages
            lines = []
            for arch in ("amd64", "arm64"):
                suffix = "-messages" if messages else ""
                name = f"wumode-{self.revision[:12]}-linux-{arch}{suffix}.zip"
                path = folder / name
                files = {"compose.yaml", "LICENSE", "memory.yaml", "README.md", "images.tar",
                         "THIRD_PARTY_NOTICES.md", "wumode-setup", "wumode-setup.exe"}
                if messages:
                    files.add("messages.yaml")
                data = {n: n.encode() for n in files}
                m = dict(Schema=1, Revision=self.revision, Arch=arch, Messaging=messages,
                         WindowsLauncher="amd64", Core="hub", Postgres="pg")
                if messages:
                    m.update(Messenger="messenger", Broker="broker")
                if messages and arch == "arm64" and patch:
                    patch(m, data)
                roles = ["Postgres", "Core"] + (["Messenger", "Broker"] if messages else [])
                m["ImageManifests"] = {m[key]: key for key in roles}
                m["Files"] = {key: hashlib.sha256(value).hexdigest() for key, value in data.items()}
                with zipfile.ZipFile(path, "w") as archive:
                    archive.writestr("manifest.json", json.dumps(m))
                    for key, value in data.items():
                        archive.writestr(key, value)
                    if extra:
                        archive.writestr("private.txt", "unexpected")
                lines.append(hashlib.sha256(path.read_bytes()).hexdigest() + "  " + name)
            (folder / "SHA256SUMS").write_text("\n".join(lines) + "\n", encoding="ascii")

    def verify(self):
        return checksums(self.revision, self.base, self.messages)

    def test_exact_matrix(self):
        lines = self.verify().splitlines()
        self.assertEqual(len(lines), 4)
        self.assertEqual(len(set(line[66:] for line in lines)), 4)
        for line in lines:
            self.assertRegex(line, r"^[0-9a-f]{64}  wumode-")

    def test_same_prefix_different_commit(self):
        self.make(lambda m, _: m.update(Revision="a" * 39 + "b"))
        with self.assertRaisesRegex(ValueError, "manifest"):
            self.verify()

    def test_mixed_core_or_launcher(self):
        self.make(lambda m, _: m.update(Core="other"))
        with self.assertRaisesRegex(ValueError, "inconsistent Hub"):
            self.verify()
        self.make(lambda _, d: d.update({"wumode-setup.exe": b"other"}))
        with self.assertRaisesRegex(ValueError, "Windows launcher"):
            self.verify()

    def test_no_extra_files(self):
        self.make(extra=True)
        with self.assertRaisesRegex(ValueError, "entries"):
            self.verify()

    def test_changed_original_checksums(self):
        (self.base / "SHA256SUMS").write_text("other")
        with self.assertRaisesRegex(ValueError, "original"):
            self.verify()

    def test_build_matrix_rejects_an_extra_zip(self):
        (self.messages / "extra.zip").write_bytes(b"fixture")
        with self.assertRaisesRegex(ValueError, "unexpected ZIP"):
            self.verify()
