import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import numpy as np
import narrative as n

policy = json.loads(Path(__file__).with_name("narrative.yaml").read_text())


def words(s):
    return [dict(text=c, start=i / 5, end=(i + 1) / 5) for i, c in enumerate(s)]


class TestNarrative(unittest.TestCase):
    def test_conclusion(self):
        self.assertEqual(n.closing_thesis("设备设备设备"), "")
        with patch.dict(n.os.environ, AF_TRIM_FRAGMENT="0"):
            self.assertEqual(n.closing_thesis("这种分步验证的办法"), "分步验证")
        with patch.dict(n.os.environ, AF_TRIM_FRAGMENT="1"):
            self.assertEqual(n.closing_thesis("这种分步验证的办法"), "")

    def test_conflict(self):
        with self.assertRaisesRegex(ValueError, "conflicting"):
            n.restore_clock(
                words("增长8%"),
                dict(speech="增长8%", differences=[dict(asr="8", script="9")]),
                "增长8%",
            )

    def test_clock(self):
        src = "这批货物重达12吨今天送到仓苦"
        fixed, audit = n.restore_clock(words(src), dict(speech=src), src[:-1] + "库。")
        self.assertEqual(fixed[-1]["start"], words(src)[-1]["start"])
        self.assertTrue(audit)
        for t in (
            src.replace("吨", "克"),
            src.replace("12", "13"),
            src + "这是凭空添加的内容",
        ):
            with self.assertRaises(ValueError):
                n.restore_clock(words(src), dict(speech=src), t)

    @patch.object(n.subprocess, "check_output", return_value=bytes(16000 * 4 * 12))
    def test_repeat(self, probe):
        phrase = "这批货已经发出"
        s = "现在" + phrase * 2 + "了"
        self.assertFalse(n.retakes(words(s), s, policy, "file"))
        self.assertFalse(n.retakes(words(s), "", policy, "file"))
        self.assertEqual(
            n.retakes(words(s), "现在" + phrase + "了", policy, "file"), [[54, 96]]
        )
        s = "现在这批货全部发出这批货已经发出了"
        self.assertEqual(
            n.retakes(words(s), "现在" + phrase + "了", policy, "file"), [[12, 54]]
        )

    def test_seconds(self):
        x = np.random.default_rng(42).normal(0, 0.1, 36000).astype("<f4")
        with tempfile.TemporaryDirectory() as d, patch.object(
            n, "sha", str, create=True
        ):
            for correct in (True, False):
                y = np.r_[x[:12000], x[24000:]]
                if not correct:
                    y[12000:] = 0
                with patch.object(
                    n.subprocess, "check_output", side_effect=[x.tobytes(), y.tobytes()]
                ):

                    def check():
                        return n.verify_seconds(
                            "input", Path(d) / "out.mp4", {"cuts": [[30, 60]]}
                        )

                    if correct:
                        self.assertEqual(check()["speech"], 2)
                    else:
                        self.assertRaisesRegex(ValueError, "speech mismatch", check)


class TestBrand(unittest.TestCase):
    def test_scope_and_topic(self):
        import sqlite3
        from auto import program_header

        with tempfile.TemporaryDirectory() as folder:
            p = Path(folder) / "prefs.sqlite"
            caps = [[0, 1, "机器人"]] * 6
            with sqlite3.connect(p) as db:
                db.execute(
                    "CREATE TABLE video_brand(user_id TEXT PRIMARY KEY,channel TEXT NOT NULL)"
                )
                db.execute("INSERT INTO video_brand VALUES('u','观察')")
            self.assertEqual(program_header(p, "u", caps), "观察   /   机器人")
            self.assertEqual(program_header(p, "v", caps), "")
            self.assertEqual(program_header(p, "u", caps[:1]), "观察")
