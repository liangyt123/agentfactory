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


class TestSteps(unittest.TestCase):
    def test_caption_does_not_remove_step(self):
        from auto import draw
        from review import scan

        scene = dict(
            start=0,
            end=90,
            lines=["流程", "入库 · 检查 · 出库"],
            role="sequence",
            text="流程",
            box=[0, 180, 450],
            delays=[0, 0.5],
            stages=["入库", "检查", "出库"],
        )
        frames = [draw(i, "检查", scene, "#fff") for i in [0, 45, 89]]
        self.assertEqual(scan(dict(frames=frames)), [])
        frames[1][0][:] = [
            (op, a, k)
            for op, a, k in frames[1][0]
            if not (op == "text" and "检查" in a[1])
        ]
        with self.assertRaisesRegex(ValueError, "unlabelled"):
            scan(dict(frames=frames))


class TestIncremental(unittest.TestCase):
    def test_only_changed_groups(self):
        from render import changed_gops

        old = list(range(20))
        updated = old.copy()
        updated[6] = 0
        updated[19] = 0
        self.assertEqual(
            changed_gops([0, 5, 10, 15], old, updated), [(5, 10), (15, 20)]
        )
        self.assertEqual(changed_gops([0, 5, 10, 15], old, old), [])
        for bad in [[], [4], [0, 20], [0, 2, 2], [0, 14, 2]]:
            with self.assertRaises(ValueError):
                changed_gops(bad, old, updated)


class TestAdjacentMetrics(unittest.TestCase):
    def test_change_at_caption_boundary(self):
        from auto import draw
        a = dict(start=10,end=100,role="metric",text="30%",label="收入增长")
        b = dict(start=43,end=100,role="metric",text="30%",label="销量增长")
        c = dict(start=79,end=120,role="metric",text="10%",label="利润增长")
        n.bind_metric_changes([a],[(11,a),(11,b),(11,c)])
        self.assertEqual(a["end"],79)
        for frame, expected in [(42,a["label"]),(43,b["label"])]:
            ops,_=draw(frame,expected+"30%",a,"#fff")
            self.assertEqual([x[2] for op,x,_ in ops if op=="slide"],[expected,"30%"])

    def test_phrase_must_be_spoken(self):
        fact = dict(left="需求",quote="需求同步")
        locks = dict(protected_phrases=["需求，同步"])
        self.assertEqual(n.protected_focus(fact,locks),"需求，同步")
        fact["quote"]="需求上涨"
        self.assertEqual(n.protected_focus(fact,locks),"需求")
