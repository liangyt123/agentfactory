from contextlib import closing, contextmanager
import json
import sqlite3
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import numpy as np
from portrait_recut import plan, check_motion, still_reported
from portrait_motion import check_footage
from precheck import Precheck
from release_verified import checksum
from trial_review import stage, review_trial
from template_direction import AXES


@contextmanager
def fixture_voice(cfg):
    """Renderer-only tests use synthetic media, no speech decisions or credentials."""
    from portrait_pipeline import Production
    def source(self):
        self.task={}
        return dict(frames=60,tokens=[dict(index=0,segment=0,text="test",start_ms=0,end_ms=300,probability=1)])
    def splice(self):
        self.cfg.update({k:cfg[k] for k in ("cuts","audio","captions") if k in cfg})
        return dict(frames=60,captions=[dict(start=0,end=30,text="test")])
    with patch.object(Production,"source",source),patch.object(Production,"splice",splice),patch.object(
            Production,"commit_voice"),patch("portrait_input.roughcut",return_value=([],[])):
        yield

from test_portrait_runtime import ready

class Portrait(unittest.TestCase):
    def setUp(self):
        tmp=tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path=p=Path(tmp.name)
        video=p/"reference.mp4"
        video.write_bytes(b"master")
        pin=checksum(video)
        layouts=["host","dark","paper","diagram_host","split","circle"]
        profile=dict(canvas=[720,1280],pin=pin,fps=30,layouts={
            k:dict(pct=0 if k in ("circle","split") else 25,median_ms=2500) for k in layouts})
        (p/"p.json").write_text(json.dumps(profile))
        db=sqlite3.connect(p/"p.sqlite")
        db.execute("create table segments(pin,start_ms,end_ms,layout)")
        for i,k in enumerate(layouts):
            db.execute("insert into segments values(?,?,?,?)",(pin,i*2000,(i+1)*2000,k))
        db.commit()
        db.close()
        self.cfg=dict(private=str(p/"jobs"),profile=str(p/"p.json"),reference_sha256=pin,
                      reference=video,captions=[[0,1000,"增长12%"],[1000,2000,"接下来呢"]])
        self.movie=p/"candidate.mp4"
        self.movie.write_bytes(b"sample")
        self.plan=plan(self.cfg,2000)
        self.scope=dict(sha256=checksum(self.movie),captions=self.cfg["captions"],
                        shots=[[0,2000]],portrait=self.plan)
        self.save()

    def save(self):
        self.movie.with_suffix(".scope.json").write_text(json.dumps(self.scope))
        self.screen=Precheck(stage(self.movie,self.cfg,self.cfg["private"]),self.cfg)

    def args(self):
        task=self.screen.call("video_precheck_next",{})
        shot=task["direction"]["shots"][0]
        return dict(nonce=task["request"]["nonce"],findings=[],
                    observations={k:"fixture" for k in ("template","transitions","audio",
                                                        "shots0","semantics0","semantics1")},
                    motion=[dict(shot=0,ms=400,observed="两个独立状态依次出现",motion="animation")],
                    comparisons={axis:dict(shot=0,ms=100,reference_ms=shot["example"]["start"],
                        ok=True,observed="fixture paired "+axis) for axis in AXES})

    def submit(self,a):
        return self.screen.call("video_precheck_submit",a)["status"]

    def test_motion_and_axes_required(self):
        a=self.args()
        with self.assertRaises(ValueError):
            self.submit(dict(a,comparisons={}))
        with self.assertRaises(ValueError):
            self.submit(dict(a,motion=[]))
        self.assertEqual(self.submit(a),"pending_full_review")

    def test_still_in_notes_blocks(self):
        a=self.args()
        a["observations"]["template"]="分屏对了，仍有静图推拉。"
        self.assertEqual(self.submit(a),"needs_revision")
        self.assertFalse(still_reported("未发现静图推拉"))

    def test_unknown_blocks(self):
        a=self.args()
        a["motion"][0]["motion"]="uncertain"
        self.assertEqual(self.submit(a),"needs_revision")

    def test_speaker_cannot_mask_static_broll(self):
        issues=check_motion(dict(shots=[dict(start=0,end=1000,layout="circle")]),
                            [dict(shot=0,ms=100,motion="speaker",observed="只有小窗人脸在动")])
        self.assertEqual(issues[0]["ms"],100)

    def test_legacy_scope(self):
        del self.scope["portrait"]
        self.save()
        self.assertEqual(self.screen.call("video_precheck_next",{})["status"],"needs_revision")

    def test_unchanged_repair(self):
        with patch("portrait_trial.repair",return_value=self.movie):
            with self.assertRaisesRegex(ValueError,"unchanged"):
                review_trial(self.movie,self.cfg,self.cfg["private"],None,None,retries=1,
                    screen_host=lambda r:dict(nonce=r["task"]["request"]["nonce"],
                        findings=[dict(ms=100,observed="still",fix="replace")]))

    def test_topic_gap_and_component(self):
        cfg=dict(self.cfg,topics={"process":["增长"]})
        with self.assertRaisesRegex(ValueError,"missing approved"):
            plan(cfg,2000)
        cfg["components"]={"process":"flow"}
        self.assertEqual(plan(cfg,2000)["shots"][0]["component"],"flow")

    def test_local_second_tag_precedes_remote(self):
        item=dict(tags=["second"],source="owned",path=str(self.movie),sha256=checksum(self.movie))
        cfg=dict(self.cfg,topics={"first":["增长"],"second":["增长"]},
                 motion={"queries":{"first":{}}},catalog=[item])
        with patch("portrait_recut.material",return_value=item), \
             patch("portrait_director.fingerprints",return_value=[1]), \
             patch("portrait_motion.check_footage",return_value={"pairs":3}):
            self.assertEqual(plan(cfg,2000)["shots"][0]["asset"]["sha256"],item["sha256"])

    def test_motion_outage_keeps_blocker(self):
        from portrait_recut import AssetGap
        cfg=dict(self.cfg,topics={"a":["增长"]},motion={"queries":{"a":{}}},
                 owner="fixture",search_db=":memory:",require_footage=False)
        with patch("motion_source.MotionLibrary.next",return_value=dict(
                candidates=[],log=[["search","q","timeout"]])),self.assertRaises(AssetGap) as error:
            plan(cfg,2000)
        self.assertTrue(error.exception.requests[0]["outage"])

    def test_early_outage_keeps_later_review_ticket(self):
        from portrait_recut import AssetGap
        cfg=dict(self.cfg,captions=[[0,2000,"第一项"],[2000,4000,"第二项"]],
                 topics={"a":["第一"],"b":["第二"]},motion={"queries":{"a":{},"b":{}}},
                 owner="fixture",search_db=":memory:")
        replies=[dict(candidates=[],log=[["search","q","timeout"]]),
                 dict(candidates=[{}],ticket="later",decision=None)]
        with patch("motion_source.MotionLibrary.next",side_effect=replies),self.assertRaises(AssetGap) as error:
            plan(cfg,4000)
        self.assertTrue(any(r.get("outage") for r in error.exception.requests))
        self.assertTrue(any(r.get("ticket")=="later" for r in error.exception.requests))

    def test_candidate_timing_is_read_only(self):
        from portrait_diagnostics import measured_layouts
        before=Path(self.cfg["profile"]).read_bytes()
        result=measured_layouts(self.cfg)
        self.assertEqual(result["layouts"]["host"]["median_ms"],2000)
        self.assertEqual(len(result["transitions"]),5)
        self.assertEqual(before,Path(self.cfg["profile"]).read_bytes())

    def test_source_clock_cache_is_never_a_candidate(self):
        import subprocess
        from portrait_diagnostics import source_clock, review_flags
        src=self.path/"input.mp4"
        subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=s=96x128:r=30",
                        "-f","lavfi","-i","anullsrc","-t","1",str(src)],check=True)
        cfg=dict(host=src,audio=src,cuts=[[0,6],[9,18]])
        env={"ffmpeg":"test"}
        first=source_clock(cfg,self.path,env)
        self.assertEqual(first["frames"],15)
        self.assertFalse(first["release"])
        self.assertTrue(source_clock(cfg,self.path,env)["reused"])
        receipt=Path(first["path"]).with_name("receipt.json")
        original=receipt.read_bytes()
        receipt.write_text(json.dumps(dict(json.loads(original),release=True,path="/wrong")))
        with self.assertRaisesRegex(ValueError,"changed source"):
            source_clock(cfg,self.path,env)
        receipt.write_bytes(original)
        Path(first["path"]).write_bytes(b"tampered")
        with self.assertRaisesRegex(ValueError,"changed source"):
            source_clock(cfg,self.path,env)
        flags=review_flags(self.cfg["captions"],[[1200,1300,"来",.3]])
        self.assertEqual(flags[0]["numbers"],["12%"])
        self.assertEqual(flags[1]["low_confidence"],[[1200,1300]])

    def test_invalid_optional_words_keep_failure_report(self):
        from portrait_diagnostics import record
        cfg=dict(self.cfg,diagnostic_words=str(self.movie))
        result=dict(status="needs_revision",requests=[dict(action="source_motion")])
        with patch("portrait_diagnostics.environment",return_value={}), \
             patch("portrait_diagnostics.source_clock",side_effect=ValueError("clock failed")):
            record(cfg,result)
        saved=json.loads(Path(result["diagnostics"]["report"]).read_bytes())
        self.assertEqual(saved["diagnostics"]["word_clock"],"invalid")
        self.assertEqual(saved["diagnostics"]["source_error"],"clock failed")
        self.assertEqual(saved["requests"],result["requests"])

    def test_exhausted_replacement(self):
        cfg=dict(self.cfg,topics={"process":["增长"]})
        old=[dict(self.plan["shots"][0],layout="circle",asset={"sha256":"rejected"})]
        findings=[dict(ms=500)]
        with self.assertRaisesRegex(ValueError,"missing approved"):
            plan(dict(cfg,require_footage=True),2000,old,findings)
        row=plan(cfg,2000,old,findings)["shots"][0]
        self.assertEqual(row["layout"],"host")
        self.assertEqual(row["retired_assets"],["rejected"])
        self.assertIsNone(row["asset"])
        cfg["components"]={"process":"flow"}
        self.assertEqual(plan(cfg,2000,old,findings)["shots"][0]["layout"],"diagram_host")

    def test_rebalance_never_counts_host(self):
        from portrait_recut import coverage, rebalance_footage
        profile={"layouts":{"circle":{"pct":45}}}
        shots=[dict(start=0,end=1000,layout="host"),
               dict(start=1000,end=2000,layout="full_scene",asset={"motion_probe":{"pairs":3}})]
        examples={"circle":[dict(start=30,end=1030)]}
        rebalance_footage(shots,profile,{})
        self.assertFalse(coverage(shots,profile)["ok"])
        rebalance_footage(shots,profile,examples)
        self.assertEqual(coverage(shots,profile)["actual"],50)
        self.assertEqual(shots[1]["example"],examples["circle"][0])
        self.assertEqual(shots[0]["layout"],"host")
        profile["layouts"]["circle"]["pct"]=70
        self.assertFalse(coverage(shots,profile)["ok"])

    def test_pending_motion_ticket_blocks_repair(self):
        cfg=dict(self.cfg,topics={"process":["增长"]},motion={"queries":{"process":{}}},
                 owner="test",search_db=":memory:",require_footage=False)
        old=[dict(self.plan["shots"][0],layout="circle",asset={"sha256":"rejected"})]
        with patch("motion_source.MotionLibrary") as library:
            library.return_value.next.return_value=dict(candidates=[{}],decision=None,ticket="open")
            with self.assertRaisesRegex(ValueError,"motion_next"):
                plan(cfg,2000,old,[dict(ms=500)])

    def test_spoken_pivot_returns_to_host(self):
        from portrait_hf import spans
        shot=self.plan["shots"][0]
        self.assertEqual(shot["return_to_host"],1000)
        rows=list(spans([shot],round(shot["end"]*.03)))
        self.assertEqual(rows[0][2],30)
        self.assertEqual(rows[1][1:],(30,round(shot["end"]*.03),"host"))

    def test_caption_repair_bound_to_rejected_cue(self):
        from portrait_trial import repair
        root=self.path/"root"
        root.mkdir()
        (root/"scope.json").write_text(json.dumps(self.scope))
        cfg=dict(self.cfg,caption_repairs=[[0,1000,"增长12%","增长百分之十二"]])
        screen=dict(request={},findings=[dict(ms=1100)])
        with self.assertRaisesRegex(ValueError,"unbound caption"):
            repair(root,cfg,screen)
        screen["findings"]=[dict(ms=100)]
        edited=root/"edited.mp4"
        edited.write_bytes(b"edited")
        with patch("portrait_trial.render",return_value=edited) as render:
            repair(root,cfg,screen)
            self.assertEqual(render.call_args.args[0]["captions"][0],[0,1000,"增长百分之十二"])
        self.assertEqual(cfg["captions"][0][2],"增长12%")

    def test_single_repair_survives_resume(self):
        from portrait_trial import produce,submit_screen
        first=produce(self.cfg,self.screen.root/"review.mp4")
        issue=dict(ms=100,observed="数字信息层级不清楚",fix="提高数字对比度")
        edited=self.path/"changed.mp4"
        edited.write_bytes(b"changed")
        self.plan["revision"]=1
        self.plan["shots"][0]["repairs"]=[issue]
        edited.with_suffix(".scope.json").write_text(json.dumps(dict(self.scope,sha256=checksum(edited))))
        def revision(*args,**kwargs):
            self.assertTrue(kwargs["staged"])
            yield from ("mix","encode","inspect")
            return edited
        with patch("portrait_trial.render",side_effect=revision) as render:
            second=submit_screen(self.cfg,first["candidate"],
                dict(nonce=first["request"]["nonce"],findings=[issue]))
            self.assertEqual(second["repair_checks"],[issue])
            self.assertNotEqual(first["request"]["nonce"],second["request"]["nonce"])
            answer=dict(nonce=second["request"]["nonce"],findings=[issue])
            with self.assertRaisesRegex(ValueError,"verification"):
                submit_screen(self.cfg,second["candidate"],answer)
            answer["rechecks"]=[dict(ms=100,ok=False,observed="调整后仍看不清关键数字")]
            result=submit_screen(self.cfg,second["candidate"],answer)
            self.assertEqual(result["status"],"pending_human_review")
            self.assertFalse(result["release"])
            self.assertEqual(result["findings"],[issue])
            self.assertEqual(result,produce(self.cfg,first["candidate"]))
            self.assertEqual(render.call_count,1)

    def test_clean_screen_to_human(self):
        from portrait_trial import produce
        self.submit(self.args())
        result=produce(self.cfg,self.screen.root/"review.mp4")
        self.assertEqual(result["status"],"pending_human_review")
        self.assertEqual(result["revision"],0)
        self.assertFalse(result["release"])

    def test_reject_wrong_reference(self):
        with self.assertRaises(ValueError):
            plan(dict(self.cfg,reference_sha256="other"),2000)

    def test_pan_and_freeze(self):
        im=np.random.default_rng(34).integers(0,256,(80,128),dtype="u1")
        for step in (0,2):
            raw=b"".join(np.roll(im,step*n,axis=1).tobytes() for n in range(4))
            with patch("portrait_motion.subprocess.check_output",return_value=raw):
                with self.assertRaisesRegex(ValueError,"pan/zoom"):
                    check_footage("test",1000)

    def test_reject_short_read(self):
        from portrait_hf import verify_frames
        with patch("portrait_hf.sp.check_output",return_value=b'{"streams":[{"nb_frames":"14","r_frame_rate":"30/1"}]}'):
            with self.assertRaisesRegex(ValueError,"short frame"):
                verify_frames(Path("fake"),15)

    def test_no_old_composite(self):
        from portrait_trial import render
        with self.assertRaisesRegex(ValueError,"original assets"):
            render(dict(self.cfg,motion_source="old.mp4"),self.path)

    def test_real_zoom_video(self):
        import subprocess
        from PIL import Image
        src=self.path/"still.png"
        a=np.random.default_rng(18).integers(0,256,(180,320),dtype="u1")
        Image.fromarray(a).save(src)
        mp4=self.path/"still.mp4"
        subprocess.run(["ffmpeg","-v","error","-i",str(src),"-vf",
            "scale=1280:-1,zoompan=z='zoom+0.002':x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2':d=60:s=320x180:fps=30",
            "-pix_fmt","yuv420p",str(mp4)],check=True)
        with self.assertRaisesRegex(ValueError,"pan/zoom"):
            check_footage(mp4,2000)

    def test_real_native_render(self):
        import subprocess
        from portrait_trial import produce
        from PIL import Image
        source=self.path/"host.mp4"
        audio=self.path/"audio.wav"
        subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","testsrc2=size=180x320:rate=30:duration=1",
                        "-c:v","libx264",str(source)],check=True)
        # Silent fixture for mux and clock validation only.
        import wave
        with wave.open(str(audio),"wb") as f:
            f.setparams((1,2,48000,0,"NONE","NONE"))
            f.writeframes(bytes(48000))
        cfg=dict(self.cfg,host=str(source),audio=str(audio),cuts=[[0,15]],captions=[[0,500,"test"]])
        # A real, silent reference fixture exercises mixed-track measurement.
        subprocess.run(["ffmpeg","-v","error","-y","-i",str(source),"-i",str(audio),
                        "-c:v","copy","-c:a","aac",str(cfg["reference"])],check=True)
        pin=checksum(cfg["reference"])
        cfg["reference_sha256"]=pin
        profile=Path(cfg["profile"])
        profile.write_text(json.dumps(dict(json.loads(profile.read_bytes()),pin=pin)))
        with closing(sqlite3.connect(profile.with_suffix(".sqlite"))) as db,db:
            db.execute("update segments set pin=?",(pin,))
        # Synthetic audio and scripted host decisions exercise the entire
        # transport. The independent reviewer is deliberately absent.
        raw=self.path/"take.mp4"
        subprocess.run(["ffmpeg","-v","error","-i",str(source),"-f","lavfi","-i",
                        "sine=frequency=330:duration=1","-c:v","copy","-c:a","aac",str(raw)],check=True)
        cfg.update(narration=str(raw))
        def fixture(q):
            replies={"narration_transcribe":[[0,450,"test",1,0]],
                     "narration_align":dict(cuts=[[0,15]],captions=[[0,500,"test"]]),
                     "portrait_direct":dict(style=dict(accent="#FFCC33"),cues={"0":dict(layout="host")})}
            return dict(nonce=q["nonce"],result=replies[q["purpose"]])
        blocked=produce(dict(cfg,require_music=True),screen_host=fixture)
        self.assertTrue(blocked["requires_assets"])
        task=produce(cfg)
        logs=(Path(cfg["private"])/"dag").glob("run-*.jsonl")
        runs=[[json.loads(row) for row in log.read_bytes().splitlines()] for log in logs]
        executed=[[row["node"].split("-",1)[1] for row in run if row["state"]=="started"] for run in runs]
        self.assertIn("runtime source roughcut splice finecut voice template director assets mix encode inspect precheck".split(),executed)
        self.assertIn("music_mood",task["director_axes"])
        self.assertFalse(task["direction"]["director"]["candidate"]["isolated_bgm"])
        self.assertEqual(task["status"],"precheck")
        stream=json.loads(subprocess.check_output(["ffprobe","-v","error","-select_streams","v:0",
            "-show_entries","stream=width,height,nb_frames","-of","json",task["candidate"]]))["streams"][0]
        self.assertEqual((stream["width"],stream["height"],int(stream["nb_frames"])),(720,1280,15))


    def test_no_layout_credit_for_stills_or_diagrams(self):
        from portrait_recut import coverage
        profile={"layouts":{"circle":{"pct":16},"split":{"pct":25}}}
        shots=[dict(layout="circle",start=0,end=500,asset={"path":"still.jpg"}),
               dict(layout="diagram_host",start=500,end=1000)]
        self.assertFalse(coverage(shots,profile)["ok"])
        shots[0]["asset"]["motion_probe"]={"pairs":3}
        self.assertTrue(coverage(shots,profile)["ok"])

    @ready
    def test_coverage_blocks_before_encoding(self):
        from portrait_trial import produce
        file=Path(self.cfg["profile"])
        data=json.loads(file.read_text())
        data["layouts"]["split"]["pct"]=30
        file.write_text(json.dumps(data))
        cfg=dict(self.cfg,host=str(self.movie),audio=str(self.movie),cuts=[[0,60]])
        with fixture_voice(cfg), patch("portrait_input.direct"), patch("portrait_trial.compose_project") as decode:
            result=produce(cfg)
            self.assertEqual(result["status"],"needs_revision")
            self.assertTrue(result["requires_assets"])
            decode.assert_not_called()
