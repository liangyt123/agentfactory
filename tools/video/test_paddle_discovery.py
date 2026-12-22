import sqlite3, tempfile, unittest
from pathlib import Path
import numpy as np
from discover_template_patterns import events_from, bind_ocr


class PaddleDiscovery(unittest.TestCase):
    def test_caption_excluded_and_inset_kept(self):
        frames = np.zeros((30, 192, 108, 3), np.uint8)
        frames[10:, 145:155] = 255
        self.assertTrue(events_from(frames, [])[0])
        self.assertFalse(events_from(frames, [], 133)[0])
        frames[20:, 110:130] = 220
        self.assertEqual([x["sample"] for x in events_from(frames, [], 133)[0]], [20])

    def test_ocr_source_and_gap(self):
        with tempfile.TemporaryDirectory() as root:
            path = Path(root) / "ocr.db"
            with sqlite3.connect(path) as c:
                c.executescript(
                    "create table metadata(source_sha256,step,engine); create table samples(frame,seconds,subtitle,confidence);insert into metadata values('a',8,'PaddlePaddle CPU / PP-OCRv4');"
                )
                c.executemany(
                    "insert into samples values(?,?,?,?)",
                    [
                        (i, i / 30, t, 0.9)
                        for i, t in [(0, "甲"), (8, "甲"), (16, "乙"), (24, "")]
                    ],
                )
            data = bind_ocr(
                path, "a", [dict(sample=i, seconds=i / 6) for i in [1, 2, 4]]
            )
            self.assertEqual(
                [r["relation"] for r in data["events"]],
                ["same", "different", "unknown"],
            )
            self.assertFalse(data["production_eligible"])
            with self.assertRaises(ValueError):
                bind_ocr(path, "b", [])
            with sqlite3.connect(path) as c:
                c.execute("delete from samples where frame=8")
            with self.assertRaises(ValueError):
                bind_ocr(path, "a", [])
