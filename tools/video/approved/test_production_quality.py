import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
import cv2 as cv
import numpy as np
from aesthetic import audit_evidence, sha
from narrative import screen_assets, semantic_cues, audit_plan
from auto import draw_mechanism

policy = json.loads(Path(__file__).with_name("narrative.yaml").read_text())


class Quality(unittest.TestCase):
    def test_alignment(self):
        caps = [[0, 31, "过去凭经验"], [31, 110, "改成看数据"]]
        claim = dict(
            quote="凭经验改成看数据", kind="contrast", left="凭经验", right="看数据"
        )
        fact = semantic_cues(caps, [claim])[0]
        self.assertEqual((fact["first"], fact["last"]), (0, 1))
        for bad in (
            dict(claim, frame=10),
            dict(claim, right="看业绩"),
            dict(claim, kind="old_project"),
        ):
            with self.assertRaises(ValueError):
                semantic_cues(caps, [bad])
        with self.assertRaises(ValueError):
            semantic_cues(caps + caps, [claim])

    def test_push_cannot_substitute(self):
        with self.assertRaises(ValueError):
            audit_plan([dict(role="push")], [], policy, 4800)
        with self.assertRaises(ValueError):
            audit_plan(
                [dict(role="chapter")], [dict(kind="flow", quote="顺序")], policy, 4800
            )

    def test_motion(self):
        for kind in ("balance", "flow", "feedback", "amplify"):
            scene = dict(role="sequence", intent=kind, start=0, end=90)
            d = dict(
                scenes=[scene],
                semantic=dict(
                    decisions=dict(
                        quality=dict(facts=[dict(kind=kind)], counts={}, push_share=0)
                    )
                ),
            )
            frames = []
            for n in range(90):
                ops = []
                draw_mechanism(lambda k, *a: ops.append((k, a, {})), 2, kind, n / 90)
                frames.append((ops, 2))
            self.assertEqual(
                audit_evidence(None, d, dict(frames=frames), policy)["motion"], [kind]
            )
            with self.assertRaisesRegex(ValueError, "static"):
                audit_evidence(None, d, dict(frames=[frames[0]] * 90), policy)

    def test_repeated_image_different_name(self):
        with tempfile.TemporaryDirectory() as tmp, patch.dict(
            "os.environ", {"AF_VIDEO_CATALOG": tmp + "/catalog.sqlite"}
        ):
            im = np.random.default_rng(42).integers(0, 255, (400, 400), dtype=np.uint8)
            assets = []
            for i, image in enumerate((im, im.copy(), im[:120], im)):
                path = Path(tmp) / f"{i}.png"
                cv.imwrite(str(path), image)
                assets.append(
                    (path.name, sha(path), "工序", "credit" if i != 3 else "")
                )
            good, bad = screen_assets(assets, policy)
            self.assertEqual(len(good), 1)
            self.assertEqual(len(bad), 3)
            (Path(tmp) / "0.png").write_bytes(b"changed")
            with self.assertRaises(ValueError):
                screen_assets(assets, policy)
