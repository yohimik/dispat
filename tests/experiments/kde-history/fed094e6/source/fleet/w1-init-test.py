from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import run


class ReapingContainerTest(unittest.TestCase):
    def test_requires_init_after_all_existing_checks(self):
        arguments = ("container", SimpleNamespace(name="worker"), Mock(), Mock())
        with patch.object(run, "verify_container", side_effect=[
            {"init": None}, {"init": False}, {"init": True}, RuntimeError("unsafe Docker isolation")
        ]) as existing:
            for _ in range(2):
                with self.assertRaisesRegex(RuntimeError, "missing PID 1 init"):
                    run.verify_reaping_container(*arguments)
            self.assertEqual(run.verify_reaping_container(*arguments), {"init": True})
            with self.assertRaisesRegex(RuntimeError, "unsafe Docker isolation"):
                run.verify_reaping_container(*arguments)
            self.assertEqual(existing.call_count, 4)
            existing.assert_called_with(*arguments)


if __name__ == "__main__":
    unittest.main()
