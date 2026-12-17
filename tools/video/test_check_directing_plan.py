import copy
import json
import sqlite3
import tempfile
import unittest
from pathlib import Path
from subprocess import run
from sys import executable

from check_directing_plan import RULES, check_plan, hash_text, load_rulebook, strict_json

SOURCE = "1" * 64


class DirectingPlanTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.db = Path(self.tmp.name) / "test rule 日本.sqlite"
        self.conn = sqlite3.connect(self.db)
        self.addCleanup(self.conn.close)
        self.conn.executescript("""
          create table research_policy(name, version, source_sha256, payload, payload_sha256, status);
          create table observation(source_sha256, evidence_sha256, payload);
        """)
        self.ref = hash_text("{}")
        self.conn.execute("insert into observation values(?,?,?)", (SOURCE, self.ref, "{}"))
        for key, (decision, actions) in RULES.items():
            payload = json.dumps(dict(schema="agentfactory.directing-decision/v6",
                source_sha256=SOURCE, id=key, decision=decision, production_eligible=False,
                evidence_refs=[self.ref], actions={action: action for action in actions}))
            self.conn.execute("insert into research_policy values(?,?,?,?,?,?)",
                (key, "v6", SOURCE, payload, hash_text(payload), "research_only"))
        self.conn.commit()
        self.digests = load_rulebook(self.conn, SOURCE)
        self.plan = dict(schema="agentfactory.directing-plan/v1", template_sha256=SOURCE,
            input_sha256="2"*64, rule_digests=self.digests, duration_frames=90,
            cues=[dict(id=f"c{i}", start=i*30, end=(i+1)*30) for i in range(3)],
            assets=[dict(id=k, kind="illustration", sha256=str(i)*64)
                    for i,k in enumerate(["note", "holder1", "holder2"], 3)],
            shots=[
                dict(start=0,end=30,cue="c0",mode="keep_host",purpose="",explains="",object="",keep=[],update={},asset_id=""),
                dict(start=30,end=60,cue="c1",mode="show",purpose="explain_process",
                     explains="The same note changes hands.",object="debt",keep=[],
                     update={"identity":"note","holder":"holder1"},asset_id="note"),
                dict(start=60,end=90,cue="c2",mode="show",purpose="explain_process",
                     explains="Only the holder changes.",object="debt",keep=["identity"],
                     update={"holder":"holder2"},asset_id="holder2")])

    def test_valid_uses_cli_and_does_not_edit_db(self):
        before = self.db.read_bytes()
        path = Path(self.tmp.name) / "plan.json"
        path.write_text(json.dumps(self.plan))
        ret = run([executable, str(Path(__file__).with_name("check_directing_plan.py")),
                   "--db", str(self.db), "--plan", str(path)], capture_output=True, text=True)
        self.assertEqual(ret.returncode, 0, ret.stderr)
        self.assertEqual(strict_json(ret.stdout)["status"], "plan_valid")
        self.assertEqual(self.db.read_bytes(), before)

    def rewrite_rule(self, fn):
        row = self.conn.execute("select name,payload from research_policy order by name").fetchone()
        obj = strict_json(row[1])
        fn(obj)
        raw = json.dumps(obj)
        self.conn.execute("update research_policy set payload=?,payload_sha256=? where name=?",
                          (raw, hash_text(raw), row[0]))

    def test_reject_new_hash_without_evidence_or_unknown_actions(self):
        self.rewrite_rule(lambda obj: obj.update(evidence_refs=["9"*64]))
        with self.assertRaisesRegex(ValueError, "evidence"):
            load_rulebook(self.conn, SOURCE)
        self.conn.rollback()
        self.rewrite_rule(lambda obj: obj["actions"].update(override="unknown"))
        with self.assertRaisesRegex(ValueError, "actions"):
            load_rulebook(self.conn, SOURCE)

    def test_reject_changed_evidence_and_pinned_rule(self):
        with self.assertRaisesRegex(ValueError, "pinned"):
            check_plan(self.plan, {})
        self.conn.execute("update observation set payload=?", ('{"tampered":1}',))
        with self.assertRaisesRegex(ValueError, "evidence"):
            load_rulebook(self.conn, SOURCE)

    def test_cannot_repaint_same_identity(self):
        self.plan["shots"][2]["keep"] = []
        self.plan["shots"][2]["update"]["identity"] = "holder2"
        with self.assertRaisesRegex(ValueError, "same object"):
            check_plan(self.plan, self.digests)

    def test_source_cannot_be_an_illustration(self):
        self.plan["shots"][1]["purpose"] = "show_source"
        with self.assertRaisesRegex(ValueError, "cited source"):
            check_plan(self.plan, self.digests)

    def test_missing_asset_is_a_block_not_host_fallback(self):
        self.plan["shots"][2].update(mode="source_missing", keep=[], update={}, asset_id="")
        result = check_plan(self.plan, self.digests)
        self.assertEqual(result["status"], "blocked_missing_asset")
        self.assertEqual(result["blocked"][0]["cue"], "c2")

    def test_bad_timing_and_unknown_fields(self):
        cases = [
            (dict(cue="c0"), "source cue"), (dict(start=61), "without gaps"),
            (dict(mode="unknown"), "unknown shot"), (dict(extra=True), "wrong fields"),
            (dict(keep=["identity", "not_a_layer"]), "same object"),
            (dict(update={"holder":"not_an_asset"}), "undeclared asset"),
        ]
        for patch, error in cases:
            proposal = copy.deepcopy(self.plan)
            proposal["shots"][2].update(patch)
            with self.subTest(patch=patch), self.assertRaisesRegex(ValueError, error):
                check_plan(proposal, self.digests)

    def test_matched_review_cases_can_express_keep_host_and_show_source(self):
        # The blind decision was supplied by the reviewer, not inferred by
        # this contract test. The 467.33s risk stays with the host; the
        # 693.13s attribution card requires evidence, not a generic image.
        self.plan["assets"].append(dict(id="expert_card",kind="source_evidence",sha256="6"*64))
        self.plan["shots"][1].update(purpose="show_source",explains="Attribute the assessment.",
            object="assessment",update={"identity":"expert_card"},asset_id="expert_card")
        self.plan["shots"][2].update(mode="keep_host",purpose="",explains="",object="",
            keep=[],update={},asset_id="")
        self.assertEqual(check_plan(self.plan, self.digests)["status"], "plan_valid")

    def test_duplicate_json_never_last_wins(self):
        with self.assertRaisesRegex(ValueError, "duplicate"):
            strict_json('{"mode":"show","mode":"keep_host"}')


if __name__ == "__main__":
    unittest.main()
