import contextlib
import hashlib
import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import rsi_meta_agent as agent
import rsi_meta_experiment as core


class MetaAgentProtocolTests(unittest.TestCase):
    def test_method_validation_and_noop(self):
        self.assertEqual(agent.validate_method(dict(agent.BASE_METHOD)), agent.BASE_METHOD)
        invalid = [
            dict(agent.BASE_METHOD, operators=["shell"]),
            dict(agent.BASE_METHOD, operators=["local_mutation", "local_mutation"]),
            dict(agent.BASE_METHOD, radius=True),
            dict(agent.BASE_METHOD, beam_width=5),
            dict(agent.BASE_METHOD, failure_weight=51),
            dict(agent.BASE_METHOD, selection="oracle"),
            dict(agent.BASE_METHOD, selection="greedy", beam_width=2),
        ]
        for candidate in invalid:
            with self.subTest(candidate=candidate), self.assertRaises(ValueError):
                agent.validate_method(candidate)

    def test_actual_search_uses_equal_probe_budget(self):
        bench = core.Bench("knapsack", 42, "meta-agent-test")
        child, trace = agent.evolve(agent.PROFILES["frontier"], core.BASE, bench, 42)
        self.assertEqual(len(trace), agent.PROPOSALS + 1)
        self.assertEqual(bench.probes, 15)
        self.assertEqual(bench.solves, 15 * core.CASES)
        self.assertEqual(len(child), 3)
        self.assertEqual(len(set(child)), 3)

    def test_all_registered_search_compositions_respect_budget(self):
        for name, method in agent.PROFILES.items():
            with self.subTest(method=name):
                bench = core.Bench("cover", 43, "meta-agent-budget-" + name)
                child, trace = agent.evolve(method, core.BASE, bench, 43)
                self.assertEqual(bench.probes, 15)
                self.assertEqual(bench.solves, 15 * core.CASES)
                self.assertEqual(len(child), 3)
                self.assertEqual(len(set(child)), 3)
                self.assertGreaterEqual(len(trace), agent.PROPOSALS + 1)

    def test_request_contains_only_calibration_source_evidence(self):
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(agent, "CALIBRATION_SEEDS", (401,)):
            out = Path(tmp) / "run"
            with contextlib.redirect_stdout(io.StringIO()):
                agent.prepare(out)
            packet = json.loads((out / "request.json").read_text())
            rendered = json.dumps(packet)
            self.assertEqual(packet["schema"], "agentfactory.rsi-meta-agent-request/v1")
            self.assertEqual(len(packet["source_evidence"]), len(agent.PROFILES))
            self.assertNotIn("independent", rendered)
            self.assertNotIn("final_seeds", rendered)
            self.assertNotIn("final_transfer_family", packet["protocol"])
            self.assertNotIn("final_seeds", packet["protocol"])
            self.assertTrue(all(x["source_solves"] == 15 * core.CASES for x in packet["source_evidence"]))

    def test_noop_proposal_is_executed_and_never_promoted(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "run"
            with mock.patch.object(agent, "CALIBRATION_SEEDS", (402,)), \
                 mock.patch.object(agent, "FINAL_SEEDS", (501, 502)):
                with contextlib.redirect_stdout(io.StringIO()):
                    agent.prepare(out)
                request_raw = (out / "request.json").read_bytes()
                proposal = dict(schema="agentfactory.rsi-meta-agent-proposal/v1",
                                request_sha256=hashlib.sha256(request_raw).hexdigest(),
                                method=dict(agent.BASE_METHOD), hypothesis="Retain the baseline when no source evidence supports a change.")
                with (out / "proposal.json").open("x", encoding="utf-8") as f:
                    json.dump(proposal, f, indent=2)
                    f.write("\n")
                with contextlib.redirect_stdout(io.StringIO()):
                    agent.evaluate(out)
                result = json.loads((out / "evaluation.json").read_text())
                self.assertFalse(result["method_changed"])
                self.assertFalse(result["promotion_allowed"])
                self.assertEqual(len(result["rows"]), 4)
                self.assertEqual(result["paired"]["ties"], 2)


if __name__ == "__main__":
    unittest.main()
