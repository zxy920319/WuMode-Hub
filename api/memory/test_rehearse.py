from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from rehearse import git, inventory, reference_status, rehearse


class Rehearsal(unittest.TestCase):
    def test_retry(self):
        with tempfile.TemporaryDirectory() as tmp:
            src, dst = Path(tmp)/"source.git", Path(tmp)/"copy.git"
            git(tmp, "init", "-b", "main")
            git(tmp, "-c", "user.name=test", "-c", "user.email=t@example.org",
                "commit", "--no-gpg-sign", "--allow-empty", "-m", "baseline")
            git(tmp, "tag", "v1")
            git(tmp, "branch", "topic")
            git(tmp, "clone", "--quiet", "--bare", ".", str(src))
            old = inventory(src)
            with self.assertRaisesRegex(ValueError, "index"):
                rehearse(src, dst, "wrong")
            with patch("rehearse.check_copy", side_effect=ValueError("injected")):
                with self.assertRaisesRegex(ValueError, "injected"):
                    rehearse(src, dst, old["main"])
            self.assertFalse(dst.exists())
            for _ in range(2):
                self.assertEqual(rehearse(src, dst, old["main"])["refs"], 3)
                self.assertEqual(inventory(dst), old)
            git(dst, "branch", "unexpected")
            with self.assertRaisesRegex(ValueError, "refs"):
                rehearse(src, dst, old["main"])
            self.assertEqual(inventory(src), old)

    def test_reference(self):
        link = dict(id="sample", version=1, attachment_refs=["a"])
        live = dict(link, authorized=True)
        for changes, expected in [({}, "current"), (dict(version=2), "changed"),
                                  (dict(attachment_refs=[]), "changed"),
                                  (dict(withdrawn=True), "withdrawn"),
                                  (dict(authorized=False), "unavailable")]:
            self.assertEqual(reference_status(link, dict(live, **changes)), expected)
        self.assertEqual(reference_status(link, None), "unavailable")
