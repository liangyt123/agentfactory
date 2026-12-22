from pathlib import Path
import unittest, tempfile
from aesthetic import main, sha, write, change, edit_scene


class Review(unittest.TestCase):
    def test_bounded_edits(self):
        commands = [
            ["strip", [], {}],
            ["circle", [], {"box": [20, 160, 400]}],
            ["caption", [0, "字幕"], {}],
            ["slide", [5, -1], {}],
        ]
        change(commands, "contrast")
        self.assertTrue(commands[0][2]["contrast"])
        change(commands, "raise_face")
        self.assertEqual(commands[1][2]["box"], [20, 178, 400])
        self.assertEqual(commands[2][1], [0, "字幕"])
        change(commands, "faster_entry")
        self.assertEqual(commands[3][1][1], -1)

    def test_numeric_reveal_preserves_onset(self):
        values = [{"op": v, "scale": 0.7 + v * 0.3} for v in (0, 0, 0.25, 0.5, 0.75, 1)]
        frames = [
            ([["slide", [6, i / 30, "label"], {}], ["text", [6, "20%", 587], v]], 6)
            for i, v in enumerate(values)
        ]
        edit_scene(frames, "faster_entry")
        self.assertEqual([v["op"] for v in values], [0, 0, 0.5, 0.75, 1, 1])
        self.assertAlmostEqual(values[2]["scale"], 0.85)
        self.assertEqual(frames[-1][0][1][1][1], "20%")

    def test_stale_and_missing_receipt(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            for name in ("pending-review.mp4", "rule.json", "project.json"):
                write(root / name, {})
            pin = sha(root / "project.json")
            write(root / "director.yaml", {"project_sha": pin})
            write(root / "decoded.json", {"failures": []})
            write(
                root / "result.json",
                {
                    "sha": pin,
                    "director": sha(root / "director.yaml"),
                    "verification": {"project": pin},
                },
            )
            write(
                root / "visual.json",
                {"identity": {p.name: sha(p) for p in root.iterdir()}},
            )
            write(
                root / "verdict.json",
                {"manifest": sha(root / "visual.json"), "result": {"status": "accept"}},
            )
            with self.assertRaisesRegex(ValueError, "receipt"):
                main("deliver", root, pin)
            main("record", root, pin)
            write(root / "rule.json", {"new": True})
            with self.assertRaisesRegex(ValueError, "stale"):
                main("deliver", root, pin)
            write(root / "rule.json", {})
            (root / "pending-review.mp4").write_bytes(b"changed")
            with self.assertRaisesRegex(ValueError, "unbound"):
                main("deliver", root, pin)
            self.assertFalse((root / "review.mp4").exists())
