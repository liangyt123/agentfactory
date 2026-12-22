import unittest
from review import brief_returns, panel
import numpy as np


class Continuity(unittest.TestCase):
    def test_panels(self):
        self.assertTrue(panel(np.full((120, 68, 3), (30, 8, 119), np.uint8)))
        self.assertFalse(panel(np.full((120, 68, 3), (110, 110, 118), np.uint8)))

    def test_brief_return_between_panels(self):
        states = [False] * 100 + [True] * 30 + [False] * 21 + [True] * 30
        self.assertEqual(brief_returns(states), [(130, 151)])
        self.assertEqual(brief_returns([True] * 30 + [False] * 24 + [True] * 30), [])
        self.assertEqual(brief_returns([False] * 5 + [True] * 30 + [False] * 6), [])

    def test_hold_only_neighboring_number_panels(self):
        from auto import join_number_panels

        for role, gap, expected in [
            ("number", 21, 51),
            ("number", 24, 30),
            ("opening", 7, 30),
        ]:
            scenes = [
                dict(role="number", box=[1, 2, 3], start=0, end=30),
                dict(role=role, box=[1, 2, 3], start=30 + gap, end=90),
            ]
            join_number_panels(scenes)
            self.assertEqual(scenes[0]["end"], expected)
            self.assertEqual(scenes[1]["start"], 30 + gap)
