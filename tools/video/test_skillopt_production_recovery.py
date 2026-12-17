from contextlib import redirect_stdout
import io
import json
import sys
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import skillopt_editorial as editor
from skillopt_host_decision import encode
import test_skillopt_editorial_regression as regression


class ProductionSkillRecovery(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        self.skill = self.put("skill.md", b"Baseline planning skill.")
        self.rule = self.put("rule.json", {"template_rule": {
            "name": "public-demo", "version": "1", "sha256": "b"*64, "template_sha256": "e"*64}})
        self.record = {"schema": editor.PRODUCTION_FAILURE_SCHEMA, "source_sha256": "a"*64,
                       "resolved_template_rule": {"media_type": "application/json", "size": self.rule.stat().st_size,
                                                  "sha256": editor.file_sha(self.rule)},
                       "baseline_skill_sha256": editor.file_sha(self.skill), "stage": "template_scene_planning",
                       "cases": [self.quality("paragraph-visual-plan", "decision_rejected")]}
        self.edited = "Only subject-specific supporting visuals qualify."
        self.args = SimpleNamespace(required=self.root/"skillopt-required.json", required_sha256=None,
                                    skill=self.skill, private_output=self.root/"recovery", provider=None,
                                    agentfactory=None, rule_record=None, media_holdout=None,
                                    media_holdout_sha256=None, regression_holdout=None, regression_holdout_sha256=None)
        self.pin()

    def put(self, name, val):
        path = self.root / name
        path.write_bytes(val if isinstance(val, bytes) else encode(val))
        return path

    def quality(self, phase, observation, sha="1"):
        return dict(phase=phase, observation=observation, evidence_sha256=sha*64, input_sha256="2"*64)

    def pin(self):
        self.put(self.args.required.name, self.record)
        self.args.required_sha256 = editor.file_sha(self.args.required)

    def fake_module(self):
        module = SimpleNamespace(chat_optimizer=None)

        def run(_skill, _items, _root, **kw):
            data, _ = module.chat_optimizer(system=kw["system_prompt"], user="scoped fixture")
            return json.loads(data)
        module.run_error_analyst_minibatch = run
        return module

    def sign_response(self, pending):
        req = Path(pending["request"])
        req.with_name("response.json").write_bytes(encode({
            "schema": "agentfactory.external-decision-response/v1", "request_sha256": pending["request_sha256"],
            "reviewer": "authorized-fixture", "result": {"patch": {"reasoning": "fixture",
              "edits": [{"op": "append", "content": self.edited}]}}}))

    def test_missing_provider_and_immutable_hash(self):
        result = editor.recover_production(self.args)
        self.assertEqual("awaiting_provider", result["status"])
        self.assertFalse(self.args.private_output.exists())
        self.record["source_sha256"] = "f"*64
        self.put(self.args.required.name, self.record)
        with self.assertRaisesRegex(ValueError, "pinned digest"):
            editor.recover_production(self.args)

    def test_private_reflection_waits_and_creates_one_never_promoted_candidate(self):
        self.args.provider = "external"
        pending = editor.recover_production(self.args, reflect_factory=self.fake_module)
        self.assertEqual("waiting_for_host", pending["status"])
        self.assertNotIn(self.record["source_sha256"], Path(pending["request"]).read_text())
        self.assertNotIn(self.record["cases"][0]["evidence_sha256"], Path(pending["request"]).read_text())
        self.sign_response(pending)
        finished = editor.recover_production(self.args, reflect_factory=self.fake_module)
        self.assertEqual("awaiting_independent_media", finished["status"])
        self.assertFalse(finished["promotion_allowed"])
        self.assertEqual(finished, editor.recover_production(self.args, reflect_factory=self.fake_module))
        candidate = self.args.private_output/self.args.required_sha256/"candidate.md"
        self.assertIn(self.edited, candidate.read_text())
        self.assertEqual(editor.file_sha(candidate), finished["candidate_sha256"])

    def test_other_quality_stages_are_explicit_never_blind_planning_tuning(self):
        self.record["stage"] = "template_finecut_cycle"
        self.record["cases"] = [self.quality("rendered-quality", obs, str(i+1)) for i, obs in enumerate(
            ["rhythm_gate_rejected", "visual_gate_rejected", "rhythm_and_visual_gates_rejected"])]
        self.pin()
        out = editor.recover_production(self.args)
        self.assertEqual("blocked_needs_responsible_stage_evidence", out["status"])
        self.assertEqual(3, len(out["obligations"]))
        self.record["stage"] = "template_scene_planning"
        self.record["cases"] = [self.quality("editorial-diagram-author", "spoken_anchor_rejected"),
                                self.quality("scene-planning", "decision_rejected", "3")]
        self.pin()
        out = editor.recover_production(self.args)
        self.assertEqual(["asset_authoring_skill", "storyboard_skill"], [x["target"] for x in out["obligations"]])

    def test_improvement_and_rechecked_fresh_media_required(self):
        self.args.provider = "external"
        pending = editor.recover_production(self.args, reflect_factory=self.fake_module)
        request = Path(pending["request"])
        request_bytes = request.read_bytes()
        self.sign_response(pending)
        first = editor.recover_production(self.args, reflect_factory=self.fake_module)
        self.assertEqual("awaiting_independent_media", first["status"])
        identity = self.args.private_output/self.args.required_sha256
        inputs = (identity/"recovery-input.json").read_bytes()
        self.assertNotIn(b"holdout", inputs)
        self.assertFalse((identity/"media-input.json").exists())
        media = self.put("fresh.json", {"schema": "agentfactory.skillopt-media-holdout/v1", "tools": {},
                        "holdout": [{"id": "fresh", "source": "fixture", "source_sha256": "f"*64,
                                     "rule": "public-demo@1", "rule_sha256": "b"*64,
                                     "rules_db": "fixture", "cas": "fixture", "language": "zh"}]})
        self.args.media_holdout = media
        self.args.media_holdout_sha256 = editor.file_sha(media)
        self.args.rule_record = self.rule
        self.args.agentfactory = "fixture"
        # This existing test helper writes inspectable independent replay inputs.
        path = regression.SkillOptBridge().replay(self.root)
        replay = editor.read(path)
        baseline = self.skill.read_text()
        candidate = baseline + "\n\n" + self.edited + "\n"
        replay["candidate_skill_sha256"] = editor.sha(candidate.encode())
        for case in replay["cases"]:
            for arm in ("baseline", "candidate"):
                file = case[arm]["paragraph"]
                recipe = editor.read(self.root/file)
                recipe["resolved_rule_sha256"] = "b"*64
                self.put(file, recipe)
        self.args.regression_holdout = self.put(path.name, replay)
        self.args.regression_holdout_sha256 = editor.file_sha(self.args.regression_holdout)
        def fake_verify(exe, md, manifest, pin, render):
            output = render/"fresh"
            output.mkdir(parents=True)
            movie = output/"final.mp4"
            movie.write_bytes(b"fake fixture movie")
            (render/"acceptance.json").write_bytes(encode({"schema": "agentfactory.skillopt-media-acceptance/v1",
                "holdout_sha256": pin, "skill_sha256": editor.file_sha(md), "accepted": True,
                "automatically_published_to_production": False,
                "cases": [{"id": "fresh", "status": "accepted", "video_sha256": editor.file_sha(movie)}]}))
        def gate():
            return lambda new, b, old, a, *args, **kw: SimpleNamespace(action="accept_new_best" if b > a else "reject")
        for accepts in (False, True):
            output = editor.recover_production(self.args, reflect_factory=self.fake_module, gate_factory=gate,
                                               verifier=fake_verify, recheck_movie=lambda *args: accepts)
            self.assertEqual("awaiting_failed_case_recheck" if accepts else "candidate_media_rejected", output["status"])
            self.assertFalse(output["promotion_allowed"])
        self.assertIn("media_receipt_sha256", output)
        self.assertTrue(output["independent_checks_passed"])
        self.assertFalse(output["original_failure_rechecked"])
        self.assertFalse((identity/"candidate-acceptance.json").exists())
        self.assertTrue((identity/"independent-evaluation.json").exists())
        self.assertEqual(first["candidate_sha256"], output["candidate_sha256"])
        self.assertEqual(request_bytes, request.read_bytes())
        self.assertNotIn(self.args.media_holdout_sha256.encode(), request_bytes)
        self.assertNotIn(b"fresh.json", request_bytes)
        self.assertEqual(inputs, (identity/"recovery-input.json").read_bytes())
        self.assertEqual(self.args.media_holdout_sha256, editor.read(identity/"media-input.json")["holdout_sha256"])
        self.assertEqual(self.args.regression_holdout_sha256, editor.read(identity/"regression-input.json")["manifest_sha256"])

        prior_media = self.args.media_holdout_sha256
        original_media = media.read_bytes()
        media.write_bytes(original_media + b" ")
        self.args.media_holdout_sha256 = editor.file_sha(media)
        with self.assertRaisesRegex(ValueError, "already binds different"):
            editor.recover_production(self.args, reflect_factory=self.fake_module)
        media.write_bytes(original_media)
        self.args.media_holdout_sha256 = prior_media
        self.args.regression_holdout.write_bytes(self.args.regression_holdout.read_bytes()+b" ")
        self.args.regression_holdout_sha256 = editor.file_sha(self.args.regression_holdout)
        with self.assertRaisesRegex(ValueError, "already binds different"):
            editor.recover_production(self.args, reflect_factory=self.fake_module, gate_factory=gate)

    def test_worker_status_codes_do_not_claim_recovery(self):
        argv = ["skillopt_editorial", "recover-production", "--required", str(self.args.required),
                "--required-sha256", self.args.required_sha256, "--skill", str(self.skill),
                "--private-output", str(self.args.private_output), "--provider", "external"]
        for status, code in [("awaiting_provider", 75), ("waiting_for_host", 75),
                             ("awaiting_independent_media", 75), ("blocked_needs_responsible_stage_evidence", 1),
                             ("candidate_media_rejected", 1), ("awaiting_failed_case_recheck", 75)]:
            with self.subTest(status=status), patch.object(sys, "argv", argv), redirect_stdout(io.StringIO()) as out:
                verdict = dict(status=status, promotion_allowed=False, automatically_published_to_production=False)
                with patch.object(editor, "recover_production", return_value=verdict) as worker:
                    self.assertEqual(code, editor.main())
                self.assertEqual("external", worker.call_args.args[0].provider)
                self.assertEqual(verdict, json.loads(out.getvalue()))

    def test_failed_source_cannot_be_a_fresh_holdout(self):
        manifest = self.put("fresh.json", {"schema": "agentfactory.skillopt-media-holdout/v1", "tools": {},
            "holdout": [{"id": "old", "source": "fixture", "source_sha256": "a"*64, "rule": "public-demo@1",
                         "rule_sha256": "b"*64, "rules_db": "fixture", "cas": "fixture", "language": "zh"}]})
        with self.assertRaisesRegex(ValueError, "independent source"):
            editor.recovery_scope(self.record, self.rule, manifest, editor.file_sha(manifest))


if __name__ == "__main__":
    unittest.main()
