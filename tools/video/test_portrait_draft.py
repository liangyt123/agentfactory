from contextlib import closing
import json
import sqlite3
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from portrait_learning import learning_root
from portrait_trial import produce
from release_verified import checksum,copy_verified,verify_frozen

from test_portrait_runtime import ready

class Draft(unittest.TestCase):
    def setUp(self):
        tmp=tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root=root=Path(tmp.name)
        ref=root/"reference"
        ref.write_bytes(b"reference")
        self.pin=pin=checksum(ref)
        self.folder=learning_root(root,pin)
        profile=root/"profile.json"
        profile.write_text(json.dumps(dict(pin=pin,canvas=[720,1280],fps=30,
            layouts=dict(host=dict(pct=100,median_ms=5000)))))
        with closing(sqlite3.connect(profile.with_suffix(".sqlite"))) as db,db:
            db.execute("create table segments(pin,start_ms,end_ms,layout)")
            db.execute("insert into segments values(?,0,5000,'host')",(pin,))
        self.cfg=dict(private=str(root),profile=str(profile),reference=str(ref),
                      host=str(ref),audio=str(ref),cuts=[[0,150]],captions=[[0,5000,"芯片"]],
                      allow_draft_preview=True,diagnostic_only=True)
        scan=patch("portrait_learning.detect",return_value=dict(scores=[[0,0]]*150,cuts=[]))
        self.detect=scan.start()
        self.addCleanup(scan.stop)

    @ready
    def test_budget_failure_requests_one_host_replan(self):
        from portrait_pipeline import Production
        from portrait_recut import AssetGap
        gap=AssetGap([dict(action="replan",issues=["missing_circle"])])
        cfg=dict(self.cfg)
        job=Production(cfg,None,lambda q:None,None)
        job.draft_id="draft"
        job.cfg["_director_task"]={"captions":cfg["captions"]}
        job.stopped=dict(status="waiting_for_template_host",release=False)
        with patch("portrait_trial.render",side_effect=[gap,gap]) as render,patch(
                "portrait_input.replan") as replan:
            job.assets()
        self.assertEqual(render.call_count,2)
        replan.assert_called_once_with(job.cfg,gap.requests)
        self.assertEqual(job.result["requests"],gap.requests)
        self.assertFalse(job.result["release"])

    @ready
    def test_local_storyboard_rejects_production(self):
        from portrait_storyboard import compose
        with self.assertRaisesRegex(ValueError,"private draft"):
            compose({},dict(release=False),(720,1280),"",0,1,None,None)

    @ready
    def test_offline_and_gap_and_export(self):
        def compose(root,cfg,direction,size,selector,seek,count,audio,output,**kwargs):
            output.write_bytes(b"fixture")
            return {}
        with patch("portrait_trial.compose_project",side_effect=compose), \
                patch("portrait_trial.media",return_value=dict(ms=5000,sha="fixture")), \
                patch("portrait_director.director_report",return_value={}):
            result=produce(self.cfg)
            self.assertEqual(result["status"],"diagnostic_preview")
            self.assertIsNone(result["voice"])
            self.assertFalse(result["release"])
            restored=dict(self.cfg)
            restored.pop("profile")
            self.assertEqual(produce(restored)["template_id"],result["template_id"])
            gap=produce(dict(self.cfg,topics={"chip":["芯片"]}))
            self.assertEqual(gap["status"],"diagnostic_preview")
            self.assertEqual(gap["requests"][0]["action"],"source_motion")
            self.detect.assert_called_once()
            for row in (result,gap):
                movie=Path(row["candidate"])
                with self.assertRaisesRegex(ValueError,"draft portrait"):
                    copy_verified(movie,dict(status="pending_human_review",release=True,
                                  frozen=True),self.root/"out.mp4")
            with self.assertRaises(ValueError):
                verify_frozen(self.folder,self.pin,result["template_id"])
            with closing(sqlite3.connect(self.folder/"portrait.sqlite")) as db,db:
                db.execute("insert into rejections values('{}','[]')")
            self.assertIn("rejected",produce(self.cfg)["draft_blocker"])

    @ready
    def test_raw_voice_and_director_before_candidate_render(self):
        cfg=dict(self.cfg,diagnostic_only=False,narration=str(self.root/"original"))
        Path(cfg["narration"]).write_bytes(b"source")
        calls=[]
        def host(q):
            calls.append(q["purpose"])
            if q["purpose"]=="narration_transcribe":
                return dict(nonce=q["nonce"],result=[[0,300,"voice",1,0]])
            if q["purpose"]=="narration_align":
                result=dict(cuts=[[0,150]],captions=[[0,5000,"corrected"]])
            elif q["purpose"]=="portrait_direct":
                self.assertEqual(q["task"]["captions"][0][2],"corrected")
                result=dict(style=dict(caption_pct=5),cues={"0":dict(layout="host")})
            else:
                from model_review import HostDisconnected
                raise HostDisconnected("template_window_review")
            return dict(nonce=q["nonce"],result=result)
        info=json.dumps(dict(streams=[dict(codec_type="video",duration="5"),dict(codec_type="audio")]))
        def compose(root,cfg,direction,size,selector,seek,count,audio,output,**kwargs):
            self.assertEqual(cfg["captions"],[[0,5000,"corrected"]])
            self.assertEqual(direction["voice_checkpoint"],cfg["_voice"]["id"])
            output.write_bytes(b"fixture")
            return {}
        with patch("portrait_input.sp.check_output",return_value=info),patch("portrait_input.cut_audio",
                side_effect=lambda src,cuts,out:out.write_bytes(b"voice")),patch(
                "portrait_trial.compose_project",side_effect=compose),patch("portrait_trial.media",
                return_value=dict(ms=5000,sha="fixture")),patch("portrait_director.director_report",return_value={}):
            result=produce(cfg,screen_host=host)
        self.assertEqual(calls[:2],["narration_transcribe","narration_align"])
        self.assertEqual(calls[-1],"portrait_direct")
        self.assertEqual(result["status"],"candidate_preview")
        self.assertFalse(result["release"])

    @ready
    def test_missing_and_non_waiting(self):
        cfg=dict(self.cfg,profile=str(self.root/"missing.json"))
        self.assertIn("missing",produce(cfg)["draft_blocker"])
        with patch("portrait_trial.prepare_template",return_value=dict(status="template_needs_revision")), \
                patch("portrait_trial.render") as render:
            self.assertEqual(produce(self.cfg)["status"],"template_needs_revision")
            render.assert_not_called()

    @ready
    def test_measured_clock_must_match_original(self):
        with closing(sqlite3.connect(self.root/"profile.sqlite")) as db,db:
            db.execute("update segments set end_ms=4999")
        with patch("portrait_trial.render") as render:
            self.assertIn("incomplete candidate clock",produce(self.cfg)["draft_blocker"])
            render.assert_not_called()

    @ready
    def test_draft_opt_in_is_strict(self):
        cfg=dict(self.cfg,allow_draft_preview="true",diagnostic_only=False,host=None)
        cfg.pop("profile")
        with patch("portrait_trial.preview") as preview:
            self.assertEqual(produce(cfg)["status"],"needs_narration")
            preview.assert_not_called()
