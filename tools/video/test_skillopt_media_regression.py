import json
import os
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch
import tempfile
import unittest

from skillopt_editorial import native_reflection, recover_media, report_media
from skillopt_host_decision import RESPONSE
from skillopt_media_acceptance import file_sha, verify_media


class MediaAcceptance(unittest.TestCase):
    def fixture(self, root):
        def put(name, data=b"fixture only"):
            path = root/name
            path.write_bytes(data)
            return str(path)
        model = root/"model"
        model.mkdir()
        cas = root/"cas"
        cas.mkdir()
        source = put("fresh.mp4")
        candidate = put("skill.md", b"Associate supporting visuals with independently reviewed narration.")
        manifest = dict(schema="agentfactory.skillopt-media-holdout/v1",
            tools=dict(model_dir=str(model), python=put("python"), hf_executable=put("node"),
                       hf_entry=put("hyperframes.mjs"), decision_mcp=put("decisions.json")),
            holdout=[dict(id="one", source=source, source_sha256=file_sha(Path(source)),
                          rule="explainer@1", rule_sha256="1"*64, rules_db=put("rule.db"), cas=str(cas), language="en")])
        return put("agentfactory"), candidate, put("manifest.json", json.dumps(manifest).encode())

    def test_candidate_launches_real_cli_contract_then_acceptance_only_on_verified_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            exe, candidate, manifest = self.fixture(root)
            calls = []
            def run(args, output, timeout):
                calls.append(args[1])
                arg = lambda flag: args[args.index(flag)+1]
                out = Path(arg("-output"))
                if args[1] == "video-produce":
                    self.assertEqual(arg("-candidate-paragraph-skill-sha256"), file_sha(Path(candidate)))
                    self.assertEqual(arg("-expected-template-rule-sha256"), "1"*64)
                    self.assertNotIn("-resume-from", args)
                    self.assertNotIn("-skip-caption-audio-review", args)
                    out.mkdir()
                    (out/"final.mp4").write_bytes(b"verifier fixture, not real video")
                else:
                    output.write_text(json.dumps(dict(status="fresh_candidate_video_accepted",
                        source_sha256=arg("-source-sha256"), skill_sha256=arg("-skill-sha256"),
                        rule_sha256="1"*64, video_sha256=file_sha(out/"final.mp4"))))
                return 0
            r = verify_media(exe, candidate, manifest, file_sha(Path(manifest)), root/"out", run)
            self.assertEqual(calls, ["video-produce", "video-skill-verify"])
            self.assertTrue(r["accepted"])
            self.assertEqual((root/"out"/"accepted-skill.md").read_bytes(), Path(candidate).read_bytes())
            self.assertFalse(r["automatically_published_to_production"])

    def test_render_failure_never_uses_verifier_or_retains_candidate(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            exe, candidate, manifest = self.fixture(root)
            called = []
            def fail(args, *_):
                called.append(args[1])
                return 1
            r = verify_media(exe, candidate, manifest, file_sha(Path(manifest)), root/"out", fail)
            self.assertEqual(called, ["video-produce"])
            self.assertEqual(r["cases"][0]["status"], "production_rejected")
            self.assertFalse((root/"out"/"accepted-skill.md").exists())
            with self.assertRaisesRegex(ValueError, "manifest changed"):
                verify_media(exe, candidate, manifest, "a"*64, root/"another", fail)

    def test_rejected_footage_triggers_once_without_leaking_or_reusing_heldout_media(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            exe, skill, first = self.fixture(root)
            document = json.loads(Path(first).read_text())
            job = document["holdout"][0]
            dest = root/"out"
            def reject(args, *_):
                out = Path(args[args.index("-output")+1])
                out.mkdir(parents=True)
                (out/"skillopt-evidence.json").write_text(json.dumps(dict(
                    schema="agentfactory.skillopt-evidence/v1", source_sha256=job["source_sha256"],
                    skill_sha256=file_sha(Path(skill)), caption_clock_sha256="2"*64, video_sha256="3"*64,
                    template_workflow=dict(template=job["rule"], rule_sha256=job["rule_sha256"],
                        routes=[dict(composition="full-graphic", if_required_visual_is_missing="block_selected_visual_and_source")]),
                    presenter_only_relevance_gaps=[dict(first_cue=3, last_cue=4, start_frame=50, end_frame=100,
                        reviewed_frame_samples=3, rendered_visual_relevance="repair",
                        approved_cue_excerpt=["Water enters the gravel trench."])],
                    private_debug="PRIVATE TRANSCRIPT")))
                return 1
            args = SimpleNamespace(agentfactory=exe, recovery_holdout=None, recovery_holdout_sha256=None)
            module = SimpleNamespace(chat_optimizer=None)
            def native(skill, items, traces, **kwargs):
                self.assertEqual([item["id"] for item in items], ["presenter-gap-0"])
                reply, _ = module.chat_optimizer(system=kwargs["system_prompt"], user=json.dumps(dict(items=items, transcript=json.loads(
                    (Path(traces)/items[0]["id"]/"conversation.json").read_text()))))
                return json.loads(reply)
            module.run_error_analyst_minibatch = native
            if os.environ.get("AF_TEST_NATIVE_SKILLOPT_GATE") == "1":
                module = native_reflection()
            def real_recovery(executable, candidate, manifest, out, new_path, new_sha):
                return recover_media(executable, candidate, manifest, out, new_path, new_sha,
                                     reflect_factory=lambda: module)
            with patch("skillopt_editorial.verify_media",
                       side_effect=lambda *a: verify_media(*a, run=reject)) as start, \
                    patch("skillopt_editorial.recover_media", side_effect=real_recovery), \
                    patch("builtins.print"):
                self.assertEqual(report_media(args, skill, first, file_sha(Path(first)), dest), 75)
                self.assertEqual(report_media(args, skill, first, file_sha(Path(first)), dest), 75)
                self.assertEqual(start.call_count, 1)
            decision = dest/"skillopt-feedback"/"request.json"
            packet = decision.read_text()
            for private in ("PRIVATE TRANSCRIPT", "private-digest", "fresh.mp4", "editorial_av"):
                self.assertNotIn(private, packet)
            self.assertIn("full-graphic", packet)
            self.assertIn("Water enters the gravel trench", packet)
            self.assertIn("visual relevance", packet)
            (decision.parent/"response.json").write_text(json.dumps(dict(schema=RESPONSE,
                request_sha256=file_sha(decision), reviewer="fixture",
                result=dict(patch=dict(reasoning="reviewed", edits=[dict(op="append", content=
                    "Plan a meaningful visual change during the opening when narration introduces the subject.")])))))
            with self.assertRaisesRegex(ValueError, "different source"):
                recover_media(exe, skill, first, dest, first, file_sha(Path(first)), reflect_factory=lambda: module)
            outcome = recover_media(exe, skill, first, dest, reflect_factory=lambda: module)
            self.assertEqual(outcome["status"], "awaiting_independent_media")
            self.assertNotIn(b"meaningful visual", Path(skill).read_bytes())
            new = root/"independent.mp4"
            new.write_bytes(b"new footage")
            document["holdout"][0].update(source=str(new), source_sha256=file_sha(new))
            second = root/"second.json"
            second.write_text(json.dumps(document))
            wrong = root/"wrong-template.json"
            wrong.write_text(json.dumps(dict(document, holdout=[dict(document["holdout"][0], rule_sha256="9"*64)])))
            with self.assertRaisesRegex(ValueError, "same registered template"):
                recover_media(exe, skill, first, dest, str(wrong), file_sha(wrong), reflect_factory=lambda: module)
            def verify_followup(_exe, candidate, manifest, _sha, out):
                self.assertIn(b"meaningful visual", Path(candidate).read_bytes())
                self.assertEqual(manifest, second)
                self.assertEqual(out, decision.parent/"fresh-media")
                return dict(accepted=False)
            outcome = recover_media(exe, skill, first, dest, str(second), file_sha(second),
                                    reflect_factory=lambda: module, verify_candidate=verify_followup)
            self.assertEqual(outcome["status"], "candidate_rejected")
            self.assertFalse(outcome["automatically_published_to_production"])
            self.assertFalse((dest/"accepted-skill.md").exists())

    def test_workflow_crash_does_not_turn_into_training(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            exe, skill, manifest = self.fixture(root)
            dst = root/"output"
            verify_media(exe, skill, manifest, file_sha(Path(manifest)), dst, run=lambda *_: 1)
            def not_allowed():
                self.fail("optimizer called without an editorial failure receipt")
            self.assertEqual(recover_media(exe, skill, manifest, dst, reflect_factory=not_allowed),
                             dict(status="no_grounded_planning_evidence"))
            out = dst/"one"
            out.mkdir()
            (out/"template-finecycle.json").write_text(json.dumps(dict(
                schema_version="agentfactory.production-cycle/v1",
                attempts=[dict(cases=[dict(id="rhythm_screen", passed=False)])])))
            self.assertEqual(recover_media(exe, skill, manifest, dst, reflect_factory=not_allowed),
                             dict(status="no_grounded_planning_evidence"))


if __name__ == "__main__":
    unittest.main()
