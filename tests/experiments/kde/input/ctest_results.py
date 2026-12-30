"""Check CTest's JUnit declarations against the emitted test cases."""
from collections import Counter
import re
import subprocess
from xml.etree import ElementTree

OUTCOMES = {"run": [], "fail": ["failure"], "notrun": ["skipped"], "disabled": []}
TOTALS = {"failures": "fail", "skipped": "notrun", "disabled": "disabled"}


def declared(suite, key):
    value = suite.attrib.get(key, "")
    if not re.fullmatch(r"[0-9]+", value):
        raise ValueError(f"invalid CTest JUnit {key} declaration")
    return int(value)


def junit_counts(report):
    suite = ElementTree.parse(report).getroot()
    if suite.tag != "testsuite":
        raise ValueError("expected a CTest JUnit testsuite")
    cases = suite.findall("testcase")
    if len(cases) != declared(suite, "tests") or len(cases) != sum(1 for _ in suite.iter("testcase")):
        raise ValueError("CTest JUnit declared test total differs from direct cases")
    observed = Counter()
    for case in cases:
        status = case.attrib.get("status")
        children = [entry.tag for entry in case if entry.tag in {"failure", "skipped", "error"}]
        if not case.attrib.get("name") or status not in OUTCOMES or children != OUTCOMES[status]:
            raise ValueError("CTest JUnit case status does not match its disposition")
        observed[status] += 1
    for key, status in TOTALS.items():
        if declared(suite, key) != observed[status]:
            raise ValueError(f"CTest JUnit declared {key} differs from cases")
    if "errors" in suite.attrib and declared(suite, "errors"):
        raise ValueError("CTest JUnit reports unexpected errors")
    return dict(passed=observed["run"], failed=observed["fail"],
                skipped=observed["notrun"] + observed["disabled"])


def counts(source, project):
    junit = source / "JUnitTestResults.xml"
    result = junit_counts(junit) if junit.exists() else dict(passed=0, failed=0, skipped=0)
    if not sum(result.values()):
        discovery = subprocess.check_output(["ctest", "-N"], cwd=source / "_build", text=True)
        if re.findall(r"^\s*Total Tests: ([0-9]+)[ \t]*$", discovery, re.MULTILINE) != ["0"]:
            raise ValueError("CTest discovery does not corroborate the zero-test JUnit result")
    if result["failed"] and project != "kdevelop":
        raise ValueError("required CTest tests failed")
    return result, "allowed-failure" if result["failed"] else "passed"
