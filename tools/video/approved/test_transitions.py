import unittest
import numpy as np
from auto import align_card_returns, bridge_plan, bridge_frames, draw
from aesthetic import collect
from unittest.mock import patch
from pathlib import Path
import tempfile, json


class TransitionTests(unittest.TestCase):
    def test_return_masks_only_one_nearby_cut(self):
        for jumps, cuts, next_start, expected in [
            ([52], [], 100, 52), ([56], [], 100, 40),
            ([40], [], 100, 40), ([47, 53], [], 100, 40),
            ([52], [[45, 59]], 100, 40), ([52], [], 60, 40),
            ([52, 65], [], 100, 40), ([], [], 100, 40),
        ]:
            card = dict(start=0, end=40, role="sequence")
            scenes = [card, dict(start=next_start, end=120, role="chapter")]
            caps = [[40, 100, "next"]]
            align_card_returns(scenes, caps, [[j, 13] for j in jumps], cuts)
            self.assertEqual(card["end"], expected)
            self.assertEqual(caps[0][0], 40)

    def setUp(self):
        self.caps = [[0, 41, "严重紧缺"], [58, 128, "那这些订单去哪里了呢?"]]
        self.scene = dict(start=58, end=128, role="question", text="订单去哪里")
        self.audio = np.zeros(128 * 1600)

    def plan(self, trims, words=()):
        return bridge_plan(
            [[50, 18]], self.caps, [self.scene], words, self.audio, trims
        )

    def test_trim_and_stable_return(self):
        trims = []
        bridges = self.plan(trims)
        self.assertEqual(trims, [[44, 54]])
        frames = [
            draw(i, "", self.scene if 58 <= i < 113 else None, "#fff")
            for i in range(128)
        ]
        bridge_frames(frames, bridges, trims, 2)
        for i in (43, 54, 58, 87):
            ops, dst = frames[i]
            self.assertNotIn("cover", [x[0] for x in ops])
            self.assertEqual(ops[-1][1][2], 1)
        self.assertEqual(frames[112][0][-1][1][2] < 0.04, True)

    def test_multiple_trims(self):
        trims = [[88, 95]]
        self.plan(trims)
        self.assertEqual(trims, [[44, 54], [88, 95]])

    def test_no_speech_loss(self):
        trims = []
        self.plan(trims, [dict(start=1.5, end=1.7)])
        self.assertEqual(trims, [])
        self.audio[47 * 1600] = 0.2
        self.plan(trims)
        self.assertEqual(trims, [])
        self.assertEqual(
            bridge_plan([], self.caps, [self.scene], [], self.audio, trims), []
        )

    @patch("aesthetic.cv.VideoCapture")
    def test_source_and_output_neighborhoods(self, cap):
        cap.return_value.retrieve.return_value = (True, np.zeros((90, 51, 3), np.uint8))
        cap.return_value.grab.side_effect = [True] * 118 + [False]
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "rule.json").write_text(
                json.dumps({"sustained_cadence": {"p25_frames": 50, "p90_frames": 200}})
            )
            (root / "narrative.yaml").write_bytes(
                Path(__file__).with_name("narrative.yaml").read_bytes()
            )
            collect(
                root,
                "master",
                dict(scenes=[], captions=[]),
                dict(
                    frames=[None] * 128,
                    source_jumps=[[50, 18], [90, 17]],
                    preferences={},
                ),
                {},
                [[44, 54]],
            )
            report = json.loads((root / "visual.json").read_text())
            self.assertEqual(cap.return_value.grab.call_count,119)
            self.assertEqual(cap.return_value.retrieve.call_count,len(report["sampled"]))
            self.assertEqual(report["joins"], [[43, 54], [89, 90]])
            self.assertTrue(
                set([*range(29, 44), *range(54, 70), *range(75, 106)])
                <= set(report["sampled"])
            )
