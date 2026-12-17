"""Run with python -B -m unittest learn_replay_test from tools/video."""
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest

import numpy as np

from learn_replay import HEIGHT, WIDTH, RATE, canonical, folds, observe, save, sha, study
from learn_replay_signal import mentions, census


def example():
    frames = np.full((96 * RATE, HEIGHT, WIDTH, 3), 112, dtype=np.uint8)
    cues = []
    for start in (8, 43, 84):
        i = start * RATE
        frames[i:i+2] = 1
        frames[i+2:i+5] = 247
        frames[i+5:i+23] = 0
        frames[i+5:i+23, 12:170, 9:99] = 247
        frames[i+5:i+23, 28:165, 16:92] = [8, 27, 35]
        frames[i+5:i+23, 36:43, 22:62] = 228
        frames[i+5:i+23, 77:104, 60:72] = [35, 198, 221]
        frames[i+23:i+42] = [8, 27, 35]
        cues.append(dict(start=start+1, end=start+5, text="样例 7纳米和5纳米"))
        cues.append(dict(start=start-6, end=start-5, text="日历 2025年12月"))
    return frames, cues


class LearnedRecipeTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.frames, cls.cues = example()

    def test_both_trials_produce_explicit_parameters_without_speech_in_sqlite(self):
        for baseline in (True, False):
            payload, report = study(self.frames, self.cues, "a"*64, "b"*64, baseline)
            self.assertFalse(report["accepted"])
            self.assertEqual(payload["status"], "candidate")
            self.assertEqual(payload["action"]["accent"], "#23c6dd")
            self.assertEqual(payload["action"]["duration_sec"], 7)
            self.assertEqual((len(report["train"]), len(report["validation"])), (2, 1))
            self.assertEqual("preference" in payload["evidence"], not baseline)
            with tempfile.TemporaryDirectory() as tmp:
                path = Path(tmp)/"trial.sqlite"
                save(path, payload)
                with sqlite3.connect(path) as con:
                    row = con.execute("SELECT id,payload,sha256 FROM learned_recipe").fetchone()
                self.assertEqual(row, ("compare_full", canonical(payload), report["recipe_sha256"]))
                self.assertEqual(sha(row[1].encode()), row[2])
                self.assertNotIn("样例", json.dumps([report, payload], ensure_ascii=False))
                with self.assertRaises(FileExistsError):
                    save(path, payload)

    def test_held_out_visual_or_speech_does_not_select_training_action(self):
        original, _ = study(self.frames, self.cues, "a"*64, "b"*64)
        altered = self.frames.copy()
        altered[folds(len(altered)) == 1] = 121
        changed, report = study(altered, [c for c in self.cues if c["start"] < 70], "c"*64, "d"*64)
        self.assertEqual(report["validation"], [])
        for field in ("action", "condition"):
            self.assertEqual(original[field], changed[field])
        self.assertEqual(original["evidence"]["preference"], changed["evidence"]["preference"])

    def test_white_flash_without_panel_is_not_a_mechanism(self):
        frames = np.full((48, HEIGHT, WIDTH, 3), 110, dtype=np.uint8)
        frames[9:11] = 1
        frames[11:13] = 241
        events, rejections = observe(frames, folds(len(frames)), [], 0)
        self.assertFalse(events)
        self.assertEqual(rejections[0]["reason"], "no_mounted_panel")

    def test_single_training_block_or_missing_corroboration_abstains(self):
        with self.assertRaisesRegex(ValueError, "replicated scenes"):
            study(self.frames[:30*RATE], self.cues[:2], "a"*64, "b"*64)
        unmatched = [dict(c, text="2014年12月") for c in self.cues]
        with self.assertRaisesRegex(ValueError, "comparable-quantity"):
            study(self.frames, unmatched, "a"*64, "b"*64)

    def test_date_control_mixed_numbers_and_units(self):
        self.assertEqual(mentions("2020年12月17号"), ["calendar"]*3)
        self.assertEqual(mentions("2万3400亿美元"), ["美元"])
        self.assertEqual(mentions("40多亿美元"), ["美元"])
        self.assertEqual(mentions("11,171美元"), ["美元"])
        self.assertEqual(mentions("三十二点四万亿，七点七万亿"), ["unspecified_scale"]*2)
        self.assertEqual(mentions("1nm变2纳米"), ["纳米"]*2)
        self.assertEqual(mentions("涨5%，差三个百分点"), ["%", "个百分点"])
        self.assertEqual(mentions("第17名"), ["ordinal"])

    def test_calendar_outside_group_and_no_unrelated_unit_merge(self):
        cues = [dict(start=1, end=2, text="2020年10月"),
                dict(start=2, end=3, text="11美元"),
                dict(start=3, end=4, text="8欧元"),
                dict(start=69, end=71, text="10个对比11个")]
        rows = census(cues, folds(80*RATE), np.zeros(80*RATE), 40, 10)
        self.assertEqual([(r["mentions"], r["same_unit"]) for r in rows], [(2, 0), (2, 1)])


if __name__ == "__main__":
    unittest.main()
