#!/usr/bin/env python3
"""Schema and isolation regression tests; scored visual results are not fixtures."""
from contextlib import closing
import copy
from pathlib import Path
import sqlite3
import tempfile
import unittest

import replay_relation_contract as production
from template_emphasis_trial import (
    ADAPTED, MODE, OP, ORIGINAL, SCHEMA, TABLE, digest, encoded, export, read_director,
)

TEMPLATE, REVISION, TOPIC = "rabbit_debt_explainer", "r1", "us_debt_holder_structure"
SOURCE = "a" * 64


def fixture():
    return dict(
        schema=SCHEMA, status="trial_only", template_id=TEMPLATE, revision=REVISION, topic=TOPIC,
        allowance=dict(mode=MODE, source_observed_intent=ORIGINAL,
                       permitted_target_intents=[ORIGINAL, ADAPTED],
                       same_topic_only=True, promotion_allowed=False),
        action=dict(op=OP, keep_live_speaker=True, align_to_target_cues=True,
                    normal_caption_visibility="suppress_while_active", shared_backing=True, beat_count=2,
                    rails=[dict(box=[.01,.75,.52,.03], composite_rgb="#909090"),
                           dict(box=[.37,.70,.61,.06], composite_rgb="#234567")],
                    glyph_composite_rgb="#bf3632", anchor_y=.785,
                    cadence=dict(enter_seconds=.5, first_beat_seconds=1.6,
                                 exchange_seconds=.4, second_beat_seconds=.8),
                    fade_default_opacity=.6),
        evidence={**{k+"_sha256":SOURCE for k in ("source","explanation","holdout",
                   "holdout_freeze","census","positive_replay","negative_replay")},
                  "geometry_samples":7, "heldout_replicated":False, "causation_established":False,
                  "caveats":["fixture: verified only for this candidate contract"]},
    )


class TrialTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name)/"base.sqlite"
        self.path = Path(self.temp.name)/"out.trial.sqlite"
        with closing(sqlite3.connect(self.base)) as c, c:
            c.execute("CREATE TABLE learned_recipe(id TEXT PRIMARY KEY,payload TEXT NOT NULL,sha256 TEXT NOT NULL)")
            v = encoded(dict(schema="learn-replay/v1", status="candidate", evidence=dict(source_sha256=SOURCE)))
            c.execute("INSERT INTO learned_recipe VALUES(?,?,?)",("standard_candidate",v,digest(v)))
        self.base_hash = production.sha(self.base)
        self.row = fixture()
        self.deploy()

    def deploy(self):
        self.receipt = export(self.base,self.path,self.row)
        self.sha = self.receipt["database_sha256"]

    def read(self,**overrides):
        args = dict(path=self.path,expected_db_sha=self.sha,mode=MODE,template_id=TEMPLATE,
                    revision=REVISION,topic=TOPIC,intent=ADAPTED)
        args.update(overrides)
        return read_director(**args)

    def test_adaptation_and_original_share_typed_operation_without_media_context(self):
        for intent in (ORIGINAL,ADAPTED):
            x=self.read(intent=intent)
            self.assertEqual(x["authorized_target_intent"],intent)
            self.assertEqual(x["operation"],self.row["action"])
            self.assertFalse(x["promotion_allowed"])
            self.assertEqual(set(x),{"schema","mode","authorized_target_intent","operation","promotion_allowed"})
            self.assertNotIn(SOURCE,encoded(x))

    def test_refuses_automatic_production_other_topics_ids_unknown_and_default_revision(self):
        for k,v,error in (
            ("mode","production","ordinary production"),
            ("topic","semiconductor_market","scope mismatch"),
            ("template_id","unknown_template","unknown or ambiguous"),
            ("revision","r2","unknown or ambiguous"),
            ("revision","latest","explicit revision"),
            ("intent","unsupported","explicitly supply"),
            ("expected_db_sha","c"*64,"digest"),
            ("expected_db_sha","","independently pinned"),
        ):
            with self.subTest(k=k,v=v), self.assertRaisesRegex(ValueError,error):
                self.read(**{k:v})

    def test_explicit_authorization_needed_to_adapt(self):
        self.path.unlink()
        self.row["allowance"]["permitted_target_intents"]=[ORIGINAL]
        self.deploy()
        self.assertEqual(self.read(intent=ORIGINAL)["operation"]["op"],OP)
        with self.assertRaisesRegex(ValueError,"target intent not authorized"):
            self.read()

    def test_tampered_payload_is_rejected_even_with_current_db_digest(self):
        with closing(sqlite3.connect(self.path)) as c, c:
            c.execute(f"UPDATE {TABLE} SET payload=payload || ' '")
        with self.assertRaisesRegex(ValueError,"trial payload changed"):
            self.read(expected_db_sha=production.sha(self.path))

    def test_rehashed_promoted_payload_still_fails_closed(self):
        edited=copy.deepcopy(self.row)
        edited["allowance"]["promotion_allowed"]=True
        raw=encoded(edited)
        with closing(sqlite3.connect(self.path)) as c, c:
            c.execute(f"UPDATE {TABLE} SET payload=?,sha256=?",(raw,digest(raw)))
        with self.assertRaisesRegex(ValueError,"bad scoped authorization"):
            self.read(expected_db_sha=production.sha(self.path))

    def test_standard_rows_identical_and_formal_reader_cannot_see_trial(self):
        with closing(sqlite3.connect(self.base)) as old, closing(sqlite3.connect(self.path)) as new:
            self.assertEqual(old.execute("SELECT * FROM learned_recipe").fetchall(),
                             new.execute("SELECT * FROM learned_recipe").fetchall())
        self.assertEqual(production.sha(self.base),self.base_hash)
        with self.assertRaisesRegex(ValueError,"missing or ambiguous recipe"):
            production.read_candidate(self.path,OP,lambda x: None)
        with self.assertRaisesRegex(ValueError,"NEW"):
            self.deploy()
        self.assertEqual(production.sha(self.path),self.sha)

    def test_wrong_source_does_not_leave_partial_export(self):
        self.row["evidence"]["source_sha256"]="b"*64
        uncreated=self.path.with_name("wrong.trial.sqlite")
        with self.assertRaisesRegex(ValueError,"source differs"):
            export(self.base,uncreated,self.row)
        self.assertFalse(uncreated.exists())

    def test_read_rejects_nonimmutable_snapshot(self):
        Path(str(self.path)+"-wal").touch()
        with self.assertRaisesRegex(ValueError,"snapshot invalid"):
            self.read()


if __name__ == "__main__":
    unittest.main()
