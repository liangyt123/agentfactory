import tempfile
from pathlib import Path
from unittest import TestCase

from portrait_feedback import remember,examples,disable

from test_portrait_runtime import ready

class Feedback(TestCase):
    def test_recall_is_scoped_verified_idempotent_and_revocable(self):
        with tempfile.TemporaryDirectory() as tmp:
            cfg=dict(private=tmp,owner="A",reference_sha256="pin",
                     feedback_db=str(Path(tmp)/"cases.sqlite"))
            shot=dict(layout="host",start=0,end=2000,render_style=dict(caption_top=74),
                      repairs=[dict(ms=800,axis="typography",observed="overlap",fix="lower"),
                               dict(ms=900,axis="sound",observed="noise",fix="inspect")])
            plan=dict(pin="pin",revision=1,shots=[shot])
            result=dict(sha256="video",scope_sha256="scope",evidence="sampled_av",
                        findings=[dict(ms=900)],rechecks=[dict(ms=800,ok=True,observed="clear"),
                                                      dict(ms=900,ok=False,observed="not fixed")])
            remember(cfg,plan,result)
            remember(cfg,plan,result)
            records=examples(dict(cfg,private="new-job"),["host"])["host"]
            self.assertEqual(len(records),1)
            self.assertEqual(records[0]["axis"],"typography")
            self.assertFalse(examples(dict(cfg,owner="B"),["host"]))
            self.assertFalse(examples(dict(cfg,reference_sha256="other"),["host"]))
            self.assertFalse(examples(cfg,["split"]))
            self.assertFalse(examples(dict(cfg,feedback_limit=0),["host"]))
            self.assertEqual(examples(dict(cfg,feedback_limit=1),["host"])["host"],records)
            with self.assertRaisesRegex(ValueError,"feedback_limit"):
                examples(dict(cfg,feedback_limit=4),["host"])
            self.assertEqual(disable(cfg,records[0]["id"]),1)
            remember(cfg,plan,result)
            self.assertFalse(examples(cfg,["host"]))

    @ready
    def test_production_host_and_precheck_receive_case(self):
        from unittest.mock import patch
        from test_portrait import Portrait
        from portrait_trial import produce
        from precheck import Precheck
        import json
        fixture=Portrait()
        fixture.setUp()
        self.addCleanup(fixture.doCleanups)
        cfg=fixture.cfg
        layout=fixture.plan["shots"][0]["layout"]
        shot=dict(layout=layout,start=0,end=2000,repairs=[
            dict(ms=500,axis="typography",observed="overlap",fix="move")])
        remember(cfg,dict(revision=1,pin=cfg["reference_sha256"],shots=[shot]),
                 dict(sha256="old",scope_sha256="scope",evidence="sampled_av",findings=[],
                      rechecks=[dict(ms=500,ok=True,observed="clear")]))
        task=Precheck(fixture.screen.root,cfg).call("video_precheck_next",{})
        case=task["regression_examples"][layout][0]
        cfg=dict(cfg,narration=str(fixture.movie))
        def host(req):
            if req["purpose"]=="narration_transcribe":
                return dict(nonce=req["nonce"],result=[[0,300,"voice",1,0]])
            if req["purpose"]=="narration_align":
                return dict(nonce=req["nonce"],result=dict(cuts=[[0,60]],captions=cfg["captions"]))
            self.assertEqual(req["task"]["repair_examples_by_layout"][layout],[case])
            return dict(nonce=req["nonce"],blocked="end of test")
        info=json.dumps(dict(streams=[dict(codec_type="video",duration="2"),dict(codec_type="audio")]))
        with patch("portrait_input.sp.check_output",return_value=info),patch("portrait_input.cut_audio",
                side_effect=lambda src,cuts,out:out.write_bytes(b"fixture")):
            stopped=produce(cfg,screen_host=host)
        self.assertIn("portrait_direct",stopped["reason"])
