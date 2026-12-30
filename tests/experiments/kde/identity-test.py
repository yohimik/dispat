import json
from pathlib import Path
import subprocess
import tempfile
import unittest

from identity import verify_phase, verify_tree


def git(root, *args):
    return subprocess.check_output(["git", "-C", str(root), *args]).decode().strip()


def seal(root, name):
    git(root, "init", "-q")
    git(root, "add", ".")
    git(root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
        "commit", "-qm", "fixture")
    return dict(id=name, revision=git(root, "rev-parse", "HEAD"), tree=git(root, "rev-parse", "HEAD^{tree}"))


class PreflightTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.inputs = self.root / "inputs"
        self.inputs.mkdir()

    def source(self, path, name):
        path.mkdir(parents=True)
        (path / ".gitignore").write_text("ignored\n")
        (path / "file").write_bytes(b"pinned\n")
        (path / "link").symlink_to("file")
        return seal(path, name)

    def test_live_bytes_detect_hidden_edit(self):
        src = self.root / "repo"
        pin = self.source(src, "fixture")
        verify_tree(src, pin)
        git(src, "update-index", "--assume-unchanged", "file")
        (src / "file").write_bytes(b"edited\n")
        with self.assertRaisesRegex(ValueError, "tracked bytes differ"):
            verify_tree(src, pin)

    def test_ignored_file_and_changed_link_rejected(self):
        src = self.root / "repo"
        pin = self.source(src, "fixture")
        (src / "ignored").touch()
        with self.assertRaisesRegex(ValueError, "unexpected source file"):
            verify_tree(src, pin)
        (src / "ignored").unlink()
        (src / "link").unlink()
        (src / "link").symlink_to(".gitignore")
        with self.assertRaisesRegex(ValueError, "tracked bytes differ"):
            verify_tree(src, pin)

    def test_replays_public_bytes_and_refuses_stale_private_lock(self):
        sources = [
            self.source(self.inputs / "sources" / name, name)
            for name in ("libkdegames", "kmines", "kfourinline", "ktexteditor", "kate", "kdevelop")
        ]
        util = self.inputs / "ci-utilities"
        utilities = self.source(util, "ci-utilities")
        metadata = self.source(util / "repo-metadata", "repo-metadata")
        checkout = self.root / "harness"
        script = checkout / "tests/experiments/kde/input/public-lock.py"
        script.parent.mkdir(parents=True)
        script.write_text("from pathlib import Path\nimport sys\n"
                          "sys.stdout.buffer.write((Path(sys.argv[1]) / 'lock-small.json').read_bytes())\n")
        wrapper = seal(checkout, "harness")
        public = dict(sources=sources, harness=dict(commit=wrapper["revision"],
                      ciUtilities=utilities, repoMetadata=metadata), archiveResolutionSha256="test")
        exact = json.dumps(public).encode() + b"\n"
        public_path = self.root / "public.json"
        lock_path = self.inputs / "lock-small.json"
        public_path.write_bytes(exact)
        lock_path.write_bytes(exact)
        actual, _, head = verify_phase(self.root, checkout, public_path, "small", self.root / "dispat")
        self.assertEqual(actual, public)
        self.assertEqual(head, wrapper["revision"])
        lock_path.write_bytes(exact + b" ")
        with self.assertRaisesRegex(ValueError, "no longer produce the same exact bytes"):
            verify_phase(self.root, checkout, public_path, "small", self.root / "dispat")


if __name__ == "__main__":
    unittest.main()
