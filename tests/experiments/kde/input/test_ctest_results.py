from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from ctest_results import counts


def suite(total=0, failures=0, skipped=0, disabled=0, cases=""):
    return (f'<testsuite tests="{total}" failures="{failures}" skipped="{skipped}" disabled="{disabled}">'
            + cases + "</testsuite>")


def case(name, status, child=""):
    return f'<testcase name="{name}" classname="{name}" status="{status}">{child}</testcase>'


class CTestResults(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.source = Path(directory.name)
        self.report = self.source / "JUnitTestResults.xml"

    def test_summary_only_and_wrong_case_outcome_are_refused(self):
        self.report.write_text(suite(total=1, failures=1))
        with self.assertRaisesRegex(ValueError, "total differs"):
            counts(self.source, "kate")
        self.report.write_text(suite(total=1, failures=1, cases=case("x", "run", "<failure/>")))
        with self.assertRaisesRegex(ValueError, "status does not match"):
            counts(self.source, "kate")

    def test_declared_failure_and_skipped_totals_must_match(self):
        self.report.write_text(suite(total=1, cases=case("fail", "fail", "<failure/>")))
        with self.assertRaisesRegex(ValueError, "declared failures"):
            counts(self.source, "kdevelop")
        self.report.write_text(suite(total=1, cases=case("notrun", "notrun", "<skipped/>")))
        with self.assertRaisesRegex(ValueError, "declared skipped"):
            counts(self.source, "kdevelop")

    def test_disabled_and_skipped_are_not_passed(self):
        self.report.write_text(suite(total=3, skipped=1, disabled=1,
            cases=case("run", "run") + case("skip", "notrun", "<skipped/>") + case("disabled", "disabled")))
        self.assertEqual(counts(self.source, "kate"), (dict(passed=1, failed=0, skipped=2), "passed"))

    def test_kdevelop_allowed_failure_and_kate_required_failure(self):
        self.report.write_text(suite(total=1, failures=1, cases=case("test", "fail", "<failure/>")))
        self.assertEqual(counts(self.source, "kdevelop"), (dict(passed=0, failed=1, skipped=0), "allowed-failure"))
        with self.assertRaisesRegex(ValueError, "required CTest"):
            counts(self.source, "kate")

    def test_empty_or_missing_junit_requires_zero_discovery(self):
        for report_exists in (False, True):
            with self.subTest(report_exists=report_exists):
                if report_exists:
                    self.report.write_text(suite())
                with patch("ctest_results.subprocess.check_output", return_value="Total Tests: 1\n"):
                    with self.assertRaisesRegex(ValueError, "discovery does not corroborate"):
                        counts(self.source, "kate")
                with patch("ctest_results.subprocess.check_output", return_value="Total Tests: 0\n") as ctest:
                    self.assertEqual(counts(self.source, "kate"), (dict(passed=0, failed=0, skipped=0), "passed"))
                    ctest.assert_called_once_with(["ctest", "-N"], cwd=self.source / "_build", text=True)
