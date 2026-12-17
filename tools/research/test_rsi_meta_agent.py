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


def write_json(path, value):
    with path.open("x", encoding="utf-8") as handle:
        json.dump(value, handle, indent=2, sort_keys=True)
        handle.write("\n")


def generation_record(root, generation):
    report_path = root / f"source-report-{generation:03d}.json"
    report_raw = report_path.read_bytes()
    report = json.loads(report_raw)
    return dict(
        generation=generation,
        method=report["method"],
        hypothesis=report["hypothesis"],
        request_sha256=report["request_sha256"],
        proposal_sha256=report["proposal_sha256"],
        history_sha256=report["history_sha256"],
        source_report_sha256=hashlib.sha256(report_raw).hexdigest(),
        provider_identity="test:deterministic",
        reviewer="unit-test",
        decision_scope="test harness only",
        source_delta=report["paired"]["mean"],
        source_ci95=report["paired"]["ci95"],
        source_positive=report["paired"]["positive"],
        source_negative=report["paired"]["negative"],
        source_ties=report["paired"]["ties"],
        source_per_seed=report["paired"]["per_seed"],
    )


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

    def test_two_recursive_generations_use_only_source_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "run"
            root.mkdir(mode=0o700)
            history1 = root / "history-001.json"
            write_json(history1, [])
            with contextlib.redirect_stdout(io.StringIO()):
                agent.prepare_generation(root, 1, history1)
            request1_raw = (root / "request-001.json").read_bytes()
            request1 = json.loads(request1_raw)
            rendered1 = request1_raw.decode()
            self.assertEqual(request1["schema"], "agentfactory.rsi-meta-agent-request/v2")
            self.assertEqual(request1["generation"], 1)
            self.assertNotIn("independent", rendered1)
            self.assertNotIn("final_seeds", rendered1)
            self.assertNotIn("final_transfer_family", rendered1)
            self.assertEqual(len(request1["source_evidence"]), len(agent.CALIBRATION_SEEDS) * len(agent.PROFILES))

            proposal1 = dict(
                schema="agentfactory.rsi-meta-agent-proposal/v1",
                request_sha256=hashlib.sha256(request1_raw).hexdigest(),
                method=dict(agent.BASE_METHOD),
                hypothesis="Retain the baseline because the calibration evidence does not justify a change.",
            )
            write_json(root / "proposal-001.json", proposal1)
            with contextlib.redirect_stdout(io.StringIO()):
                agent.evaluate_source_generation(root, 1, history1)
            record1 = generation_record(root, 1)
            self.assertEqual(record1["source_positive"] + record1["source_negative"] + record1["source_ties"], 8)
            self.assertEqual(len(record1["source_per_seed"]), 8)

            history2 = root / "history-002.json"
            write_json(history2, [record1])
            with contextlib.redirect_stdout(io.StringIO()):
                agent.prepare_generation(root, 2, history2)
            request2_raw = (root / "request-002.json").read_bytes()
            request2 = json.loads(request2_raw)
            self.assertEqual(request2["generation"], 2)
            self.assertEqual(request2["prior_source_reports"][0]["source_report_sha256"], record1["source_report_sha256"])
            self.assertEqual(request2["history_sha256"], hashlib.sha256(history2.read_bytes()).hexdigest())
            self.assertNotIn("independent", request2_raw.decode())
            self.assertNotIn("final_seeds", request2_raw.decode())

            proposal2 = dict(
                schema="agentfactory.rsi-meta-agent-proposal/v1",
                request_sha256=hashlib.sha256(request2_raw).hexdigest(),
                method=dict(agent.BASE_METHOD),
                hypothesis="Keep the incumbent method when the prior source-only evidence shows no reliable gain.",
            )
            write_json(root / "proposal-002.json", proposal2)
            with contextlib.redirect_stdout(io.StringIO()):
                agent.evaluate_source_generation(root, 2, history2)
            record2 = generation_record(root, 2)

            history_final = root / "history-final.json"
            write_json(history_final, [record1, record2])
            with mock.patch.object(agent, "FINAL_SEEDS", (700, 701)), contextlib.redirect_stdout(io.StringIO()):
                agent.evaluate_generations_final(root, history_final)
            result = json.loads((root / "evaluation.json").read_text())
            self.assertEqual(result["schema"], "agentfactory.rsi-meta-multi-generation-evaluation/v1")
            self.assertEqual(result["generation_count"], 2)
            self.assertFalse(result["promotion_allowed"])
            self.assertFalse(result["final_transfer_visible_to_model"])
            self.assertEqual(len(result["rows"]), 6)
            self.assertEqual(set(result["paired"]), {"generation_01", "generation_02"})
            self.assertEqual(result["paired"]["generation_01"]["ties"], 2)
            self.assertEqual(result["paired"]["generation_02"]["ties"], 2)

    def test_final_evaluation_rejects_changed_source_report(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp) / "run"
            root.mkdir(mode=0o700)
            history = root / "history-001.json"
            write_json(history, [])
            with contextlib.redirect_stdout(io.StringIO()):
                agent.prepare_generation(root, 1, history)
            request_raw = (root / "request-001.json").read_bytes()
            write_json(root / "proposal-001.json", dict(
                schema="agentfactory.rsi-meta-agent-proposal/v1",
                request_sha256=hashlib.sha256(request_raw).hexdigest(),
                method=dict(agent.BASE_METHOD),
                hypothesis="No-op is the honest result.",
            ))
            with contextlib.redirect_stdout(io.StringIO()):
                agent.evaluate_source_generation(root, 1, history)
            record = generation_record(root, 1)
            with (root / "source-report-001.json").open("a", encoding="utf-8") as handle:
                handle.write(" ")
            history_final = root / "history-final.json"
            write_json(history_final, [record])
            with self.assertRaises(RuntimeError):
                agent.evaluate_generations_final(root, history_final)


if __name__ == "__main__":
    unittest.main()
