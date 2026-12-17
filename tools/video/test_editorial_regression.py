import copy
import unittest

from editorial_regression import SCHEMA, clock, evaluate, metrics


def inputs():
    p = dict(schema_version="agentfactory.editing-plan/v1", fps=30, frames=120,
             source_sha256="a"*64, captions=[dict(start_frame=0, end_frame=120, text="test")],
             scene_program={"scenes": [
                 dict(start_frame=0, end_frame=60, layers=[
                     dict(kind="text"), dict(kind="image", delay_frames=6, end_offset=44),
                     dict(kind="infographic", delay_frames=26, end_offset=44)]),
                 dict(start_frame=60, end_frame=120, layers=[], presenter_continuity={"frames": 6})
             ]})
    def case(id, kind, start, end, minimum):
        return dict(id=id, kind=kind, start_frame=start, end_frame=end, min_frames=minimum, reason="fixture")
    return p, dict(schema=SCHEMA, source_sha256=p["source_sha256"], caption_clock_sha256=clock(p),
                   expectations=[case("visual", "supporting_visual", 0, 60, 36),
                                 case("entry", "eased_presenter_handoff", 60, 90, 4),
                                 case("hold", "intentional_presenter_only", 90, 120, 0)])


class Regression(unittest.TestCase):
    def test_happy_and_overlap(self):
        p, c = inputs()
        r = evaluate(p, c)
        self.assertTrue(r["requirements_met"])
        self.assertEqual(r["supporting_visual_frames"], 38)
        self.assertEqual(r["longest_no_supporting_visual_frames"], 76)
        self.assertEqual(metrics([(3, 6), (6, 8), (11, 15)], 4, 13), (6, 3, 2))

    def test_text_and_cut_do_not_substitute_for_visual_or_motion(self):
        p, c = inputs()
        a, b = p["scene_program"]["scenes"]
        a["layers"] = [dict(kind="text")]
        del b["presenter_continuity"]
        b["flash_frames"] = 4
        self.assertEqual([row["met"] for row in evaluate(p, c)["expectations"]], [False, False, True])

    def test_holdout_identity_and_invalid_intervals(self):
        p, c = inputs()
        q = copy.deepcopy(p)
        q["captions"][0]["text"] = "changed"
        with self.assertRaisesRegex(ValueError, "caption clock"):
            evaluate(q, c)
        q = copy.deepcopy(p)
        q["scene_program"]["scenes"][1]["start_frame"] += 1
        with self.assertRaisesRegex(ValueError, "not continuous"):
            evaluate(q, c)


if __name__ == "__main__":
    unittest.main()
