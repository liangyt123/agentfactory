import sqlite3
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch

from model_review import HostDisconnected
from portrait_learning import FIELDS
from portrait_trial import produce, review_session
from portrait_recut import template


class Learning(TestCase):
    def setUp(self):
        folder=TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root=Path(folder.name)
        ref=self.root/"reference"
        ref.write_bytes(b"test only")
        self.cfg=dict(private=str(self.root),reference=str(ref),learn_only=True)
        self.calls=[]
        def events(cfg):
            with sqlite3.connect(cfg["portrait_db"]) as db:
                db.execute("create table av_events(pin,kind,ms,delta_ms)")
            return {}
        for name,fn in [("portrait_learning.detect",lambda ref:dict(scores=[[0,0]]*390,cuts=list(range(30,390,30)))),("portrait_av.learn",events)]:
            stub=patch(name,side_effect=fn)
            stub.start()
            self.addCleanup(stub.stop)

    def host(self,req):
        k=req["purpose"]
        self.calls.append(k)
        t=req["task"]
        if k=="template_boundary_review":
            data=dict(ok=True,observed="fixture inspection",checked=t["cuts"])
        elif k=="template_transition_review":
            data=dict(observed="fixture transitions",tracks={k:[] for k in t["tracks"]},
                      boundaries=[dict(kind="hard",frame=f,start=f,end=f+1,observed="fixture cut") for f in t["cuts"]])
        elif k=="template_coverage_review":
            data=dict(ok=True,digest=t["digest"],reviewed=t["windows"],revisit=[],observed="fixture coverage")
        elif k in FIELDS:
            data=[dict(ordinal=s["ordinal"],ms=s["start_ms"],**{
                f:("host" if f=="layout" else "fixture "+f) for f in FIELDS[k]}) for s in t["segments"]]
        elif k=="template_layer_synthesis":
            self.assertEqual(set(t["criteria"]),set(t["stats"])|set(t["pairs"])|{"narrative"})
            data=dict(digest=t["digest"],narrative="test structure",relations={},
                      layers={name:dict(state="observed" if v["duration_frames"]["count"] else "absent",
                                        rule="test layer "+name) for name,v in t["stats"].items()})
        elif k=="template_rule_synthesis":
            data=dict(host=dict(rule="fixture rule",examples=[0]))
        else:
            data=dict(ok=True,observed="fixture only",evidence_sha256=t["evidence_sha256"])
        return dict(nonce=req["nonce"],reference_sha256=req["reference_sha256"],result=data)

    def test_resume_verify_and_consume(self):
        self.assertEqual(produce(self.cfg)["status"],"waiting_for_template_host")
        def interrupted(req):
            if len(self.calls)==2:
                raise HostDisconnected("stopped")
            return self.host(req)
        self.assertEqual(produce(self.cfg,screen_host=interrupted)["status"],"waiting_for_template_host")
        self.assertFalse(list(self.root.rglob("portrait.json")))
        with review_session(self.host):
            ready=produce(self.cfg)
        self.assertEqual(self.calls,["template_boundary_review","template_transition_review"]*2+["template_coverage_review"]+list(FIELDS)*2+["template_layer_synthesis","template_rule_synthesis","template_learning_verify"])
        self.assertEqual(ready,produce(self.cfg))
        profile,examples=template(ready)
        from portrait_dimensions import CHECKS
        self.assertEqual(set(profile["special_checks"]),set(CHECKS))
        self.assertTrue(set(CHECKS).issubset({k for fields in FIELDS.values() for k in fields}))
        self.assertEqual(profile["dimension_registry"],profile["layer_model"]["registry"])
        self.assertEqual(set(profile["layer_model"]["relation_states"].values()),{"no_match"})
        self.assertEqual(len(examples["host"]),13)
        self.assertEqual(profile["transitions"][0]["count"],12)
        cfg=dict(self.cfg,learn_only=False)
        with patch("portrait_trial.render",side_effect=RuntimeError("render reached")) as render:
            with self.assertRaisesRegex(RuntimeError,"render reached"):
                produce(cfg)
            self.assertEqual(render.call_args.args[0]["profile"],ready["profile"])

    def test_retry_and_reject(self):
        def reject(req):
            reply=self.host(req)
            if req["purpose"]=="template_visual_review" and self.calls.count(req["purpose"])==1:
                reply["result"][0]["ms"]=1000
            if req["purpose"]=="template_learning_verify":
                reply["result"]["ok"]=False
            return reply
        r=produce(self.cfg,screen_host=reject)
        self.assertEqual(r["status"],"template_needs_revision")
        self.assertEqual(self.calls.count("template_learning_verify"),2)
        self.assertEqual(self.calls[5:7],["template_visual_review"]*2)
        self.assertFalse(list(self.root.rglob("portrait.json")))

    def test_stale_reply_and_duplicate(self):
        def stale(req):
            self.assertEqual(produce(self.cfg)["status"],"template_learning_running")
            return dict(self.host(req),nonce="old")
        with self.assertRaisesRegex(ValueError,"stale"):
            produce(self.cfg,screen_host=stale)

    def test_missing_evidence(self):
        def incomplete(req):
            return dict(self.host(req),result=[])
        with self.assertRaisesRegex(ValueError,"need review observation"):
            produce(self.cfg,screen_host=incomplete)
        self.assertEqual(len(self.calls),2)
        self.assertFalse(list(self.root.rglob("portrait.json")))

    def test_profile_tampering(self):
        ready=produce(self.cfg,screen_host=self.host)
        with sqlite3.connect(ready["portrait_db"]) as db:
            db.execute("update segments set layout='split' where ordinal=0")
        with self.assertRaisesRegex(ValueError,"stale learned"):
            produce(self.cfg)

    def test_tampered_tracks(self):
        ready=produce(self.cfg,screen_host=self.host)
        with sqlite3.connect(ready["portrait_db"]) as db:
            db.execute("delete from timeline_events")
        with self.assertRaisesRegex(ValueError,"stale template tracks"):
            template(ready)
