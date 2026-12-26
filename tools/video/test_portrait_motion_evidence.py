"""Structured observations across portrait MCP, SQLite replay and director audit."""
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

from motion_source import MotionLibrary, motion_choice
from portrait_director import assess_asset, audit
from portrait_mcp import PortraitHost, read, save
from portrait_recut import plan
from release_verified import checksum


class VisualEvidence(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        clip = self.root / "clip.mp4"
        clip.write_bytes(b"fixture")
        self.row = dict(id="one", source="stock", title="Pexels #123", duration_ms=2000,
                        path=str(clip), sha256=checksum(clip))
        self.report = dict(candidates=[self.row, dict(self.row, id="two")], log=[])
        self.notes = {"one": "The needle moves through fabric.", "two": "No action visible."}
        self.evidence = dict(candidate="one", sha256=self.row["sha256"], at_ms=450, actions=["sewing"])
        self.answer = dict(ticket="ticket", selected="one", observations=self.notes,
                           visual_evidence=self.evidence)
        self.request = dict(self.report, ticket="ticket")
        self.actions = ["sewing", "transport"]

    def test_selection_is_bound(self):
        for edits in (dict(candidate="two"), dict(sha256="changed"), dict(at_ms=True),
                      dict(at_ms=-1), dict(at_ms=2000), dict(actions=["sewing", "sewing"]),
                      dict(actions="sewing"), dict(actions=["invented"]), dict(path="/override")):
            with self.subTest(edits=edits), self.assertRaises(ValueError):
                motion_choice(self.request, dict(self.answer, visual_evidence=dict(self.evidence, **edits)),
                              2000, self.actions)
        for edits in (dict(ticket="old"), dict(observations={"one":"incomplete"}), dict(selected=None),
                      dict(selected="two"), dict(result=self.answer)):
            with self.assertRaises(ValueError):
                motion_choice(self.request, dict(self.answer, **edits), 2000, self.actions)
        rejected = dict(self.answer, selected=None)
        del rejected["visual_evidence"]
        self.assertIsNone(motion_choice(self.request, rejected, 2000, self.actions)["selected"])

    def test_mailbox_preserves_ticket_after_invalid_reply(self):
        host = PortraitHost(dict(root=str(self.root)))
        folder = host.root / ("a"*32)
        folder.mkdir()
        task = dict(purpose="motion_next", request=self.request, action_vocabulary=self.actions,
                    window=[5000,7000])
        save(folder/"state.json", dict(job_id=folder.name, request_id="current", task=task,
                                      status="awaiting_decision"))
        args = dict(job_id=folder.name, request_id="current")
        import portrait_mcp
        original = portrait_mcp.exclusive

        def worker_busy(lock, **kwargs):
            if Path(lock.name).name == "worker.lock":
                raise BlockingIOError
            return original(lock, **kwargs)

        with patch("portrait_mcp.exclusive", worker_busy):
            with self.assertRaises(ValueError):
                host.call("video_submit", dict(args, answer={"result":dict(self.answer,ticket="old")}))
            self.assertEqual(read(folder/"state.json")["status"], "awaiting_decision")
            result = host.call("video_submit", dict(args, answer={"result":self.answer}))
            self.assertEqual(result["status"], "submitted")
            self.assertEqual(read(folder/"state.json")["answer"]["result"], self.answer)

    def test_replay_checks_bytes_and_ticket(self):
        db = sqlite3.connect(":memory:")
        self.addCleanup(db.close)
        lib = MotionLibrary(db, "owner", dict(cache=str(self.root), action_vocabulary=self.actions,
                                              queries={"tag":{"query":"needle"}}))
        with patch("motion_source.discover",return_value=self.report):
            request = lib.next("tag", 2000)
            args = dict(self.answer, tag="tag", duration_ms=2000, ticket=request["ticket"])
            decision = lib.call("motion_submit", args)
            with self.assertRaises(ValueError):
                lib.call("motion_submit", args)
            db.execute("UPDATE motion_search SET decision=?",(json.dumps(dict(decision,evidence_ticket="old")),))
            with self.assertRaisesRegex(ValueError, "stale"):
                lib.resolve("tag", 2000)
            db.execute("UPDATE motion_search SET decision=?",(json.dumps(decision),))
            Path(self.row["path"]).write_bytes(b"replacement")
            with self.assertRaisesRegex(ValueError, "changed footage"):
                lib.resolve("tag", 2000)

    @patch("portrait_director.fingerprints", return_value=[5])
    def test_negative_and_operator_evidence(self, _):
        item = dict(self.row, title="sewing machine", visual_evidence=dict(
            self.evidence, observed=self.notes["one"], ticket="ticket", actions=[]))
        self.assertIn("action_mismatch", assess_asset(item, ["sewing"], [], {})["reasons"])
        item["visual_evidence"]["actions"] = ["sewing"]
        cfg = dict(visual_evidence={item["sha256"]:dict(observed="Forklift", actions=["transport"])})
        self.assertIn("action_mismatch", assess_asset(item, ["sewing"], [], cfg)["reasons"])
        with self.assertRaises(ValueError):
            assess_asset(dict(item, id="two"), ["sewing"], [], {})

    @patch("portrait_director.fingerprints", return_value=[5])
    @patch("portrait_motion.check_footage", return_value={"frames":60})
    def test_plan_replay_and_audit(self, probe, fingerprints):
        from test_portrait import Portrait
        fx = Portrait()
        fx.setUp()
        self.addCleanup(fx.doCleanups)
        def callback(task):
            self.assertIn("sewing", task["action_vocabulary"])
            self.assertEqual(task["needs"], ["sewing"])
            return {"result":dict(self.answer, ticket=task["request"]["ticket"])}
        cfg = dict(fx.cfg, captions=[[0,2000,"缝纫机"]], topics={"tag":["缝纫机"]},
                   motion={"cache":str(self.root),"queries":{"tag":{"query":"sewing machine"}}}, owner="owner",
                   search_db=str(self.root/"search.db"), _portrait_host=callback)
        self.assertIn("action_mismatch", assess_asset(self.row, ["sewing"], [], cfg)["reasons"])
        with patch("motion_source.discover",return_value=self.report) as discover:
            first = plan(cfg, 2000)
            again = plan(dict(cfg, _portrait_host=None), 2000)
            discover.assert_called_once()
        self.assertEqual(first["shots"], again["shots"])
        shots = json.loads(json.dumps(first["shots"]))
        self.assertEqual(shots[0]["asset"]["visual_evidence"]["observed"], self.notes["one"])
        self.assertEqual(audit(shots, cfg)[0]["reasons"], [])
        self.assertNotIn("visual_evidence", cfg)
        self.assertEqual(probe.call_count, 2)
        shots[0]["cues"] = [[0,2000,"AGV"]]
        self.assertIn("action_mismatch", audit(shots, cfg)[0]["reasons"])
