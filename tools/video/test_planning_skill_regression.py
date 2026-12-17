import copy
import unittest

from editorial_regression import read
from planning_skill_regression import DEFAULT, run
from test_editorial_regression import inputs


class SkillHooks(unittest.TestCase):
    def setUp(self):
        self.config = read(DEFAULT)
        self.plan, self.case = inputs()
        self.case["paragraph_caption_sha256"] = "b" * 64
        self.recipe = dict(schema="agentfactory.paragraph-visual-plan/v2",
                           source_sha256=self.plan["source_sha256"], caption_clock_sha256="b" * 64,
                           beats=[dict(first_cue=0, last_cue=0, visual="presenter")])

    def test_presenter_cannot_pass_when_independent_case_requires_picture(self):
        out = run(self.config, self.recipe, self.plan, self.case)
        visual = out["result"]["expectations"][0]
        self.assertTrue(visual["met"])  # Downstream decorated it, but planning still failed.
        self.assertEqual(visual["failed_stage"], "planning_skill")
        self.assertFalse(out["requirements_met"])

    def test_slot_is_checked_separately_from_compilation(self):
        self.recipe["beats"][0].update(visual="required_images",
                                     image_slots=[dict(cue=0, min_hold_frames=36)])
        candidate = copy.deepcopy(self.plan)
        candidate["scene_program"]["scenes"][0]["layers"] = []
        candidate["scene_program"]["scenes"][1].pop("presenter_continuity")
        self.assertTrue(run(self.config, self.recipe, self.plan, self.case)["requirements_met"])
        out = run(self.config, self.recipe, candidate, self.case)
        self.assertEqual([x.get("failed_stage") for x in out["result"]["expectations"]],
                         ["storyboard_or_compilation", "storyboard_or_compilation", None])

    def test_mismatched_clock_and_disabled_hooks_fail_closed(self):
        with self.assertRaisesRegex(ValueError, "pipeline"):
            run(dict(self.config, hooks=[]), self.recipe, self.plan, self.case)
        self.recipe["caption_clock_sha256"] = "c" * 64
        with self.assertRaisesRegex(ValueError, "approved caption clock"):
            run(self.config, self.recipe, self.plan, self.case)


if __name__ == "__main__":
    unittest.main()
