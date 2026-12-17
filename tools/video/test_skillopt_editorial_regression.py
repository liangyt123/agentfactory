import copy
import json
import os
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest

from editorial_regression import clock
from skillopt_editorial import (HOLDOUT_SCHEMA, TRAIN_SCHEMA, local_reflector, native_gate,
                                propose, sha, verify)
from test_editorial_regression import inputs

BASE = "Baseline planning skill."
CANDIDATE = BASE + "\nOnly subject-specific supporting visuals qualify."


class SkillOptBridge(unittest.TestCase):
    def test_proposal_receives_only_bounded_train_summaries(self):
        manifest = dict(schema=TRAIN_SCHEMA, skill_sha256=sha(BASE.encode()),
                        cases=[dict(id="training-example", instruction="Example", answer="Answer",
                                    failure="Missing necessary visual", split="train")])

        def reflect(skill, items, folder, **kwargs):
            self.assertEqual(skill, BASE)
            self.assertEqual(kwargs["edit_budget"], 1)
            self.assertEqual(len(items), 1)
            p = Path(folder, items[0]["id"], "conversation.json")
            self.assertEqual(len(json.loads(p.read_text())), 2)
            return dict(patch=dict(edits=[dict(op="append", content="Require meaningful subject evidence.")]))
        self.assertIn("Require meaningful subject evidence.", propose(BASE, manifest, reflect))
        manifest["cases"][0]["split"] = "holdout"
        with self.assertRaisesRegex(ValueError, "training failures"):
            propose(BASE, manifest, reflect)

    def test_nonlocal_provider_refused_before_sdk_import(self):
        for endpoint in ["https://example.org/v1", "http://localhost:7000/v1",
                         "http://127.0.0.1:7000/v1?secret=x"]:
            with self.assertRaisesRegex(ValueError, "local-only"):
                local_reflector(endpoint, "model")

    def replay(self, root, regress=False):
        manifest = dict(schema=HOLDOUT_SCHEMA, split="holdout", baseline_skill_sha256=sha(BASE.encode()),
                        candidate_skill_sha256=sha(CANDIDATE.encode()), cases=[])
        for n in range(3):
            p, c = inputs()
            c["source_sha256"] = p["source_sha256"] = str(n+1)*64
            c["caption_clock_sha256"] = clock(p)
            c["paragraph_caption_sha256"] = "b"*64
            r = dict(schema="agentfactory.paragraph-visual-plan/v2", source_sha256=p["source_sha256"],
                     caption_clock_sha256="b"*64,
                     beats=[dict(first_cue=0, last_cue=0, visual="required_images",
                                 image_slots=[dict(cue=0, min_hold_frames=36)])])
            def save(name, obj):
                path = f"{n}-{name}.json"
                Path(root, path).write_text(json.dumps(obj))
                return path
            old = copy.deepcopy(p)
            if n < 2:
                old["scene_program"]["scenes"][0]["layers"] = []
            new = copy.deepcopy(p)
            if regress and n == 2:
                new["scene_program"]["scenes"][1].pop("presenter_continuity")
            manifest["cases"].append(dict(expectations=save("case", c),
                baseline=dict(paragraph=save("old-recipe", r), plan=save("old", old)),
                candidate=dict(paragraph=save("new-recipe", r), plan=save("new", new))))
        path = Path(root, "holdout.json")
        path.write_text(json.dumps(manifest))
        return path

    def assert_replay(self, gate):
        with tempfile.TemporaryDirectory() as d:
            accepted = verify(BASE, CANDIDATE, self.replay(d), gate)
            self.assertTrue(accepted["eligible_for_separate_render_review"])
            self.assertFalse(accepted["promotion_allowed"])
            # Net improvement must not mask a known good case becoming worse.
            degraded = verify(BASE, CANDIDATE, self.replay(d, regress=True), gate)
            self.assertGreater(degraded["candidate_score"], degraded["baseline_score"])
            self.assertFalse(degraded["eligible_for_separate_render_review"])
            self.assertEqual(degraded["regressions"][0]["check"], "entry")

    def test_replay_rejects_regression_even_when_average_improves(self):
        def fake_gate(candidate, b, baseline, a, *args, **kwargs):
            self.assertEqual(kwargs["metric"], "hard")
            return SimpleNamespace(action="accept_new_best" if b > a else "reject")
        self.assert_replay(fake_gate)

    @unittest.skipUnless(os.environ.get("AF_TEST_NATIVE_SKILLOPT_GATE") == "1",
                         "native gate smoke is opt-in with pinned upstream available")
    def test_native_pinned_skillopt_gate(self):
        self.assert_replay(native_gate())


if __name__ == "__main__":
    unittest.main()
