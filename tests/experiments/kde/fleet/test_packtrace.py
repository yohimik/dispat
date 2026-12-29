"""Real file:// fetch fixtures for receive-side Git pack accounting."""

import os
from pathlib import Path
import random
import subprocess
import tempfile
import unittest

from packtrace import TRACE_DIR, measure_transfer, measurement_environment


class PackTraceTest(unittest.TestCase):
    def git(self, directory, *args, env=None):
        result = subprocess.run(
            ["git", "-C", str(directory), *args], env=env, text=True,
            check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        )
        return result.stdout.strip()

    def commit(self, repo, contents):
        for name, data in contents.items():
            path = repo / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data)
        self.git(repo, "add", "--all")
        self.git(repo, "-c", "user.name=KDE fixture", "-c", "user.email=kde@example.invalid",
                 "commit", "--quiet", "-m", "fixture")
        return self.git(repo, "rev-parse", "HEAD")

    def fixture(self, root):
        root = root.resolve()
        provider = root / "provider"
        provider.mkdir()
        self.git(provider, "init", "--quiet")
        self.commit(provider, {"control": b"negotiation control data\n"})
        self.git(provider, "branch", "controls")
        job = root / "worker"
        job.mkdir()
        checkout = job / "checkout"
        checkout.mkdir()
        self.git(checkout, "init", "--quiet")
        marker = "outputs/kde-supply/kde-provider.json"
        manifest = job / "manifest.json"
        manifest.write_bytes(b'{"fixture":"current provider"}\n')
        env = measurement_environment(job, provider.as_uri(), os.environ)
        return provider, job, checkout, marker, manifest, env

    def fetch(self, checkout, provider, env, *refs):
        self.git(checkout, "fetch", "--no-tags", "--", provider.as_uri(), *refs, env=env)

    def test_real_provider_wire_pack_excludes_preceding_control_fetch(self):
        with tempfile.TemporaryDirectory(prefix="kde-pack-") as directory:
            provider, job, checkout, marker, manifest, env = self.fixture(Path(directory))
            self.fetch(checkout, provider, env, "refs/heads/controls:refs/heads/controls")
            carrier = self.commit(provider, {
                marker: manifest.read_bytes(),
                "outputs/kde-supply/kde-install/libfixture.so": random.Random(12).randbytes(120_000),
            })
            self.git(provider, "branch", "carrier")
            self.fetch(checkout, provider, env, "refs/heads/carrier:refs/heads/carrier")
            report = measure_transfer(job, manifest, marker, container_job=job)
            self.assertEqual(report["carrierOids"], [carrier])
            self.assertEqual(report["manifestOid"], self.git(provider, "rev-parse", carrier + ":" + marker))
            self.assertLess(report["startedNs"], report["endedNs"])
            self.assertLess(report["verificationStartedNs"], report["verificationEndedNs"])
            packs = list((job / TRACE_DIR).glob("fetch-*/received.pack"))
            self.assertEqual(len(packs), 2)
            self.assertEqual(report["wireBytes"], (job / report["packPath"]).stat().st_size)
            self.assertLess(report["wireBytes"], sum(pack.stat().st_size for pack in packs))
            self.assertEqual((job / report["packPath"]).read_bytes()[:4], b"PACK")

    def test_accounts_for_bundled_control_without_attributing_it_to_artifact(self):
        with tempfile.TemporaryDirectory(prefix="kde-pack-") as directory:
            provider, job, checkout, marker, manifest, env = self.fixture(Path(directory))
            self.fetch(checkout, provider, env, "refs/heads/controls:refs/heads/controls")
            self.commit(provider, {marker: manifest.read_bytes(),
                                   "outputs/kde-supply/kde-install/libfixture.so": b"fixture"})
            self.git(provider, "branch", "carrier")
            self.git(provider, "checkout", "--quiet", "-b", "other", "controls")
            self.commit(provider, {"additional-control": b"unrelated traffic"})
            self.fetch(checkout, provider, env, "refs/heads/carrier:refs/heads/carrier",
                       "refs/heads/other:refs/heads/other")
            report = measure_transfer(job, manifest, marker, container_job=job)
            self.assertGreater(report["artifactObjectCount"], 1)
            self.assertGreater(report["otherObjectCount"], 1)
            self.assertEqual(report["wireBytes"], (job / report["packPath"]).stat().st_size)

    def test_wrong_current_manifest_never_claims_a_transfer(self):
        with tempfile.TemporaryDirectory(prefix="kde-pack-") as directory:
            provider, job, checkout, marker, manifest, env = self.fixture(Path(directory))
            self.fetch(checkout, provider, env, "refs/heads/controls:refs/heads/controls")
            self.commit(provider, {marker: b'{"fixture":"stale provider"}\n'})
            self.git(provider, "branch", "carrier")
            self.fetch(checkout, provider, env, "refs/heads/carrier:refs/heads/carrier")
            with self.assertRaisesRegex(RuntimeError, "found 0"):
                measure_transfer(job, manifest, marker, container_job=job)


if __name__ == "__main__":
    unittest.main()
