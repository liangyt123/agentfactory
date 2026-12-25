import json
import unittest
from pathlib import Path
from unittest.mock import patch

from portrait_hf import compile_html
from portrait_input import alignment,controls,request,style,repair_controls
from portrait_recut import plan
from portrait_trial import produce
from model_review import HostDisconnected

from test_portrait_runtime import ready

class Input(unittest.TestCase):
    def setUp(self):
        from test_portrait import Portrait
        self.fx=Portrait()
        self.fx.setUp()
        self.addCleanup(self.fx.doCleanups)
        self.cfg=dict(self.fx.cfg,narration=str(self.fx.path/"raw.mp4"),manuscript="测试文字稿")
        Path(self.cfg["narration"]).write_bytes(b"fake source")

    def test_alignment_bounds_and_script(self):
        row=dict(cuts=[[0,5],[15,25]],captions=[[0,500,"发言"]])
        with self.assertRaisesRegex(ValueError,"comparison"):
            alignment(row,30,"发言")
        self.assertEqual(alignment(row,30,"")[0],row["cuts"])
        with self.assertRaises(ValueError):
            alignment(dict(row,cuts=[[0,8],[7,15]]),30,"")
        with self.assertRaises(ValueError):
            alignment(dict(row,captions=[[0,501,"越界"]]),30,"")

    def test_resume_cached_decision_and_stale(self):
        with self.assertRaises(HostDisconnected):
            request(self.cfg,"sample",{},str)
        def call(q):
            return dict(nonce=q["nonce"],result="ok")
        self.cfg["_portrait_host"]=call
        self.assertEqual(request(self.cfg,"sample",{},str),"ok")
        self.cfg["_portrait_host"]=lambda q:dict(nonce="old",result="ok")
        self.assertEqual(request(self.cfg,"sample",{},str),"ok")
        with self.assertRaisesRegex(ValueError,"stale"):
            request(self.cfg,"sample",dict(changed=True),str)

    def test_restricted_style_and_titles(self):
        for value in (dict(accent="url(x)"),dict(caption_top=110),dict(css="html")):
            with self.assertRaises(ValueError):
                style(value)
        captions=[[0,1000,"新工厂"]]
        profile=dict(layouts={"host":{}})
        reply=dict(style=dict(accent="#EECC55",caption_top=61),cues={"0":dict(
            layout="host",emphasis=["工厂",400],title=[100,"业务改变"])})
        result=controls(reply,captions,profile)
        shot=dict(start=0,end=1000,cues=captions,layout="host",render_style=result["render_style"],
                  word_anchors=result["word_anchors"])
        doc,_=compile_html(dict(shots=[shot]),(720,1280),30)
        self.assertIn("top:61%",doc)
        self.assertIn("#EECC55",doc)
        reply["cues"]["0"]["emphasis"]=["错误",500]
        with self.assertRaises(ValueError):
            controls(reply,captions,profile)

    @ready
    def test_raw_produce_to_renderer(self):
        calls=[]
        def host(q):
            calls.append(q["purpose"])
            if q["purpose"]=="narration_transcribe":
                return dict(nonce=q["nonce"],result=[[0,300,"voice",1,0]])
            if q["purpose"]=="narration_align":
                self.assertEqual(q["task"]["manuscript"],"测试文字稿")
                result=dict(cuts=[[0,30]],captions=[[0,1000,"测试"]],manuscript_check="核验")
            else:
                result=dict(style=dict(accent="#FFCC33"),cues={"0":dict(layout="host")})
            return dict(nonce=q["nonce"],result=result)
        info=json.dumps(dict(streams=[dict(codec_type="video",duration="1"),dict(codec_type="audio")]))
        with patch("portrait_input.sp.check_output",return_value=info),patch("portrait_input.cut_audio",
                side_effect=lambda src,cuts,out:out.write_bytes(b"test")),patch("portrait_trial.render",
                side_effect=RuntimeError("render reached")) as render:
            self.assertEqual(produce(self.cfg)["status"],"waiting_for_production_host")
            with self.assertRaisesRegex(RuntimeError,"render reached"):
                produce(self.cfg,screen_host=host)
            self.assertEqual(calls,["narration_transcribe","narration_align","portrait_direct"])
            self.assertEqual(render.call_args.args[0]["cuts"],[[0,30]])

    def test_repair_bound_to_affected_time(self):
        shot=dict(start=0,end=1000,layout="host",cues=[[0,1000,"发言"]])
        self.cfg["_portrait_host"]=lambda q:dict(nonce=q["nonce"],result={"0":dict(title=[1100,"标题"])})
        with self.assertRaisesRegex(ValueError,"outside shot"):
            repair_controls(self.cfg,dict(shots=[shot]),dict(findings=[dict(ms=20)]),Path(self.cfg["narration"]))

    def test_asset_selection_from_bound_host(self):
        cfg=dict(self.cfg,topics={"process":["增长"]},motion={"queries":{"process":{"query":"factory"}}},
                 owner="test",search_db=":memory:")
        def callback(req):
            self.assertEqual(req["purpose"],"motion_next")
            return dict(ticket="current",selected="moving",observations={"moving":"车间内机械臂在转动"})
        cfg["_portrait_host"]=callback
        from release_verified import checksum
        item=dict(sha256=checksum(self.fx.movie),path=str(self.fx.movie),source="local")
        with patch("motion_source.MotionLibrary") as library,patch("portrait_director.assess_asset",
                return_value=dict(source="one",reasons=[])),patch("portrait_motion.check_footage",return_value={"frames":60}):
            library.return_value.next.return_value=dict(candidates=[{"id":"moving"}],decision=None,ticket="current")
            library.return_value.resolve.return_value=item
            row=plan(cfg,2000)["shots"][0]
            self.assertEqual(row["asset"]["sha256"],item["sha256"])
            self.assertEqual(library.return_value.call.call_args.args[0],"motion_submit")

    def test_real_silent_edit_clock(self):
        import wave
        from portrait_input import cut_audio
        src=self.fx.path/"silent.wav"
        with wave.open(str(src),"wb") as f:
            f.setparams((1,2,48000,0,"NONE","NONE"))
            f.writeframes(bytes(96000))
        dst=self.fx.path/"voice.wav"
        cut_audio(src,[[0,6],[9,24]],dst)
        with wave.open(str(dst)) as f:
            self.assertEqual(f.getnframes(),21*1600)

    @ready
    def test_one_replan_still_blocks_missing_footage(self):
        from portrait_recut import AssetGap
        from portrait_trial import produce
        calls=[]
        def host(q):
            calls.append(q["purpose"])
            return dict(nonce=q["nonce"],result=dict(style=dict(caption_pct=5),cues={
                "0":dict(layout="host"),"1000":dict(layout="host")}))
        from test_portrait import fixture_voice
        with fixture_voice(self.cfg),patch("portrait_input.direct",side_effect=lambda cfg:cfg.update(
                _director_task=dict(instruction="test"))),patch("portrait_trial.render",
                side_effect=AssetGap([dict(action="source_motion")])) as render:
            result=produce(self.cfg,screen_host=host)
        self.assertTrue(result["requires_assets"])
        self.assertEqual(calls,["portrait_replan"])
        self.assertEqual(render.call_count,2)

    def test_music_required(self):
        from portrait_input import stems
        from portrait_recut import AssetGap
        with self.assertRaises(AssetGap):
            stems(dict(require_music=True))
