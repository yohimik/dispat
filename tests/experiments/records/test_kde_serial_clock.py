"""Check the adjusted serial clock against synthetic public evidence."""

from pathlib import Path
import runpy
import unittest

serial_clock = runpy.run_path(Path(__file__).with_name("adapt-kde.py"))["serial_comparison_wall_ms"]


class SerialClockTests(unittest.TestCase):
    def test_subtracts_only_the_gap_from_the_recorded_wall(self):
        first = {"buildEndedMs": 38}
        self.assertEqual(serial_clock(58, first, {"buildStartedMs": 41}), 55)
        self.assertEqual(serial_clock(58, first, {"buildStartedMs": 38}), 58)
        self.assertEqual(serial_clock(65, first, {"buildStartedMs": 48}), 55)

    def test_requires_ordered_public_offsets(self):
        first = {"buildEndedMs": 38}
        with self.assertRaises(KeyError):
            serial_clock(58, first, {})
        with self.assertRaisesRegex(ValueError, "out of order or overlap"):
            serial_clock(58, first, {"buildStartedMs": 37})
        with self.assertRaisesRegex(ValueError, "out of order or overlap"):
            serial_clock(58, first, {"buildStartedMs": 59})
