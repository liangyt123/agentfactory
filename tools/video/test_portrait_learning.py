from contextlib import closing
import sqlite3
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch

from model_review import HostDisconnected
from portrait_learning import FIELDS
from portrait_trial import produce, review_session
from portrait_recut import template

from test_portrait_runtime import ready

class Learning(TestCase):
    def setUp(self):
        folder=TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root=Path(folder.name)
        ref=self.root/"reference"
        ref.write_bytes(b"test only")
        self.cfg=dict(template_batch=False,private=str(self.root),reference=str(ref),learn_only=True)
        self.calls=[]
        def events(cfg):
            with closing(sqlite3.connect(cfg["portrait_db"])) as db,db:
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

    @ready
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
        cfg=dict(self.cfg,learn_only=False,narration=str(self.root/"test.mp4"))
        from test_portrait import fixture_voice
        with fixture_voice(cfg),patch("portrait_input.direct"),patch("portrait_trial.render",side_effect=RuntimeError("render reached")) as render:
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
        with closing(sqlite3.connect(ready["portrait_db"])) as db,db:
            db.execute("update segments set layout='split' where ordinal=0")
        with self.assertRaisesRegex(ValueError,"stale learned"):
            produce(self.cfg)

    def test_frozen_requires_independent_decision_on_resume(self):
        ready=produce(self.cfg,screen_host=self.host)
        with closing(sqlite3.connect(ready["portrait_db"])) as db,db:
            db.execute("delete from decisions where purpose='template_learning_verify'")
        with self.assertRaisesRegex(ValueError,"independent template verification"):
            produce(dict(self.cfg,allow_draft_preview=True))

    def test_tampered_tracks(self):
        ready=produce(self.cfg,screen_host=self.host)
        with closing(sqlite3.connect(ready["portrait_db"])) as db,db:
            db.execute("delete from timeline_events")
        with self.assertRaisesRegex(ValueError,"stale template tracks"):
            template(ready)

    def bundled(self,req):
        def part(purpose):
            result=self.host(dict(req,purpose=purpose))["result"]
            self.calls.pop()
            return result
        k=req["purpose"]
        if k=="template_window_review":
            data=part("template_boundary_review")
            data["transition"]=part("template_transition_review")
        elif k=="template_segment_review":
            data={group:part(group) for group in FIELDS}
        else:
            return self.host(req)
        self.calls.append(k)
        return dict(nonce=req["nonce"],reference_sha256=req["reference_sha256"],result=data)

    def test_default_bundle_and_meter(self):
        from portrait_usage import report
        self.cfg.pop("template_batch")
        def host(req):
            return dict(self.bundled(req),usage=dict(input_tokens=40,output_tokens=12,
                        input_tokens_details=dict(cached_tokens=20)))
        ready=produce(self.cfg,screen_host=host)
        self.assertEqual(ready["status"],"template_ready")
        self.assertEqual(len(self.calls),8)
        self.assertEqual(self.calls.count("template_learning_verify"),1)
        rows=report(self.root)
        self.assertEqual(sum(r["input_tokens"] for r in rows),320)
        self.assertEqual(sum(r["cached_tokens"] for r in rows),160)
        self.assertEqual(produce(self.cfg,screen_host=host),ready)
        self.assertEqual(len(self.calls),8)

    def test_partial_group_and_track_fail_closed(self):
        from portrait_usage import report
        self.cfg.pop("template_batch")
        def host(req):
            reply=self.bundled(req)
            if req["purpose"]=="template_segment_review":
                del reply["result"]["template_av_review"]
            return reply
        def bad_track(req):
            reply=self.bundled(req)
            del reply["result"]["transition"]["tracks"]["sfx"]
            return reply
        with self.assertRaisesRegex(ValueError,"missing track"):
            produce(self.cfg,screen_host=bad_track)
        with self.assertRaisesRegex(ValueError,"incomplete segment groups"):
            produce(self.cfg,screen_host=host)
        self.assertFalse(list(self.root.rglob("portrait.json")))
        self.assertEqual(produce(self.cfg,screen_host=self.bundled)["status"],"template_ready")
        self.assertEqual(sum(r["local_hits"] for r in report(self.root)),3)
        self.assertTrue(all(r["input_tokens"] is None for r in report(self.root)))

    def test_prompt_reuse_and_miss(self):
        self.cfg.pop("template_batch")
        stored={}
        hits=[]
        def host(req):
            key=req.get("prompt_sha256")
            if not key:
                return self.bundled(req)
            if req.get("reuse_prompt"):
                self.assertNotIn("instruction",req["task"])
                hits.append(req["purpose"])
                if req["purpose"]=="template_segment_review":
                    return dict(nonce=req["nonce"],reference_sha256=req["reference_sha256"],prompt_miss=True)
                req["task"].update(stored[key])
            else:
                stored[key]={k:v for k,v in req["task"].items() if k in ("tracks","instruction","inspect_tracks","registry")}
            return dict(self.bundled(req),cached_prompt_sha256=key)
        self.assertEqual(produce(self.cfg,screen_host=host)["status"],"template_ready")
        self.assertEqual(hits,["template_window_review","template_segment_review"])

    def test_scoped_rejection_rechecks_coverage_and_synthesis(self):
        self.cfg.pop("template_batch")
        def host(req):
            reply=self.bundled(req)
            if req["purpose"]=="template_learning_verify" and self.calls.count(req["purpose"])==1:
                reply["result"].update(ok=False,revisit_segments=[12])
            return reply
        self.assertEqual(produce(self.cfg,screen_host=host)["status"],"template_ready")
        self.assertEqual(self.calls.count("template_window_review"),2)
        self.assertEqual(self.calls.count("template_segment_review"),3)
        for stage in ("template_coverage_review","template_layer_synthesis","template_rule_synthesis","template_learning_verify"):
            self.assertEqual(self.calls.count(stage),2)

    def test_wrong_prefix_rejected(self):
        self.cfg.pop("template_batch")
        def stale(req):
            if req.get("reuse_prompt"):
                return dict(nonce=req["nonce"],reference_sha256=req["reference_sha256"],cached_prompt_sha256="bad")
            return dict(self.bundled(req),cached_prompt_sha256=req.get("prompt_sha256"))
        with self.assertRaisesRegex(ValueError,"unbound cached prompt"):
            produce(self.cfg,screen_host=stale)

    def test_same_scale_transport_comparison(self):
        import json
        from portrait_usage import report
        profiles=[]
        totals=[]
        for mode in ("legacy","combined","cache"):
            stored={}
            def adapter(req):
                prefix=req.get("prompt_sha256")
                if req.get("reuse_prompt"):
                    req["task"].update(stored[prefix])
                if prefix:
                    stored[prefix]={k:v for k,v in req["task"].items() if k in
                                    ("tracks","instruction","inspect_tracks","registry","groups","layouts","special_checks")}
                reply=self.bundled(req)
                if mode=="cache" and prefix:
                    reply.update(cached_prompt_sha256=prefix)
                return reply
            cfg=dict(self.cfg,private=str(self.root/mode),template_batch=mode!="legacy")
            with patch("portrait_learning.detect",return_value=dict(
                    scores=[[0,0]]*14340,cuts=[i*14340//194 for i in range(1,194)])):
                ready=produce(cfg,screen_host=adapter)
            profiles.append(json.loads(Path(ready["profile"]).read_text()))
            rows=report(cfg["private"])
            totals.append((sum(r["calls"] for r in rows),sum(r["request_bytes"] for r in rows)))
        self.assertEqual(profiles[1:],[profiles[0]]*2)
        self.assertEqual([n for n,_ in totals],[152,61,61])
        self.assertLess(totals[1][1],totals[0][1])
        self.assertLess(totals[2][1],totals[1][1])
