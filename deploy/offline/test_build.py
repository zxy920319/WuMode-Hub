import os
from pathlib import Path
import stat
import tempfile
import unittest

import build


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
