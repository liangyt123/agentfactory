"""Contract regressions for the draft60 bypass. Fixtures never attest real speech."""
import json
import subprocess
import tempfile
import unittest
import wave
from pathlib import Path
from unittest.mock import patch

from portrait_trial import produce
from portrait_voice import inherited_joins, roughcut, validate_review, sample
from release_verified import checksum

from test_portrait_runtime import ready

class Voice(unittest.TestCase):
    def setUp(self):
        tmp=tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root=Path(tmp.name)
        self.src=self.root/"source.mp4"
        subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=s=64x96:r=30:d=2",
                        "-f","lavfi","-i","anullsrc=r=48000:cl=mono","-t","2",
                        "-c:v","libx264","-c:a","aac",str(self.src)],check=True)
        self.cfg=dict(private=str(self.root),host=str(self.src),cuts=[[0,30]],
                      captions=[[0,1000,"old"]],allow_draft_preview=True)

    @ready
    def test_old_configuration_cannot_jump_to_template_or_render(self):
        with patch("portrait_trial.prepare_template") as learn,patch("portrait_trial.render") as render:
            result=produce(self.cfg)
            self.assertEqual(result["reason"],"narration_transcribe")
            self.assertFalse(result["release"])
            learn.assert_not_called()
            render.assert_not_called()

    def test_real_voice_clock_reuse_and_tamper(self):
        calls=[]
        def host(q):
            calls.append(q["purpose"])
            if q["purpose"]=="narration_transcribe":
                return dict(nonce=q["nonce"],result=[[0,300,"voice",1,0]])
            if q["purpose"]=="narration_align":
                answer=dict(cuts=[[0,15],[30,45]],captions=[[0,1000,"corrected"]])
            else:
                self.assertEqual(q["task"]["join_times"],[500])
                answer=[dict(ms=500,ok=True,observed="fixture only")]
            return dict(nonce=q["nonce"],result=answer)
        cfg=dict(self.cfg,voice_only=True)
        first=produce(cfg,screen_host=host)
        self.assertEqual(calls,["narration_transcribe","narration_align","narration_join_review"])
        self.assertEqual(first["speech_preview"]["frames"],30)
        self.assertFalse(first["release"])
        record=json.loads(Path(first["voice"]["path"]).read_bytes())
        self.assertEqual(record["captions"],[[0,1000,"corrected"]])
        self.assertEqual(record["cuts"],[[0,15],[30,45]])
        self.assertEqual(produce(dict(cfg,reference="other"))["voice"],first["voice"])
        Path(first["audio"]).write_bytes(b"modified")
        with self.assertRaisesRegex(ValueError,"changed voice PCM"):
            produce(cfg)

    @ready
    def test_graph_retake_splice_direction_and_resume(self):
        from test_portrait import Portrait
        fx=Portrait()
        fx.setUp()
        self.addCleanup(fx.doCleanups)
        # Synthetic track and scripted decisions test transport only.
        src=self.root/"take.mp4"
        subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=s=64x96:r=30:d=6",
                        "-f","lavfi","-i","sine=frequency=330:sample_rate=48000:duration=6",
                        "-c:v","libx264","-c:a","aac",str(src)],check=True)
        cfg=dict(fx.cfg,narration=str(src),require_music=True)
        calls=[]
        def host(q):
            purpose=q["purpose"]
            calls.append(purpose)
            if purpose=="narration_transcribe":
                answer=[[i*400,i*400+360,w,1,0] for i,w in enumerate(
                    ["先看","产业","真相","产业真相","为什么","闪迪"])]
            elif purpose=="narration_align":
                self.assertIn("retake",json.dumps(q["task"]["go_candidates"]))
                answer=dict(cuts=[[0,12],[36,180]],captions=[
                    [0,400,"先看"],[400,2400,"产业真相"],[3000,4500,"但这不是危机的结论"]])
            elif purpose=="narration_join_review":
                answer=[dict(ms=400,ok=True,observed="synthetic fixture")]
            else:
                self.assertEqual(purpose,"portrait_direct")
                fine=q["task"]["finecut"]
                self.assertTrue(fine["seams"][0]["passed"])
                self.assertIn("但这不是危机的结论",json.dumps(fine["cards"],ensure_ascii=False))
                answer=dict(style=dict(accent="#FFCC33"),cues={
                    str(a):dict(layout="host") for a,_,_ in q["task"]["captions"]})
            return dict(nonce=q["nonce"],result=answer)
        result=produce(cfg,screen_host=host)
        self.assertTrue(result["requires_assets"])
        self.assertFalse(result["release"])
        self.assertEqual(calls,["narration_transcribe","narration_align","narration_join_review","portrait_direct"])
        folder=Path(cfg["private"])/"dag"
        log=next(folder.glob("run-*.jsonl"))
        rows=[json.loads(r) for r in log.read_bytes().splitlines()]
        self.assertEqual([r["node"].split("-",1)[1] for r in rows if r["state"]=="started"],
                         ["runtime","source","roughcut","splice","finecut","voice","template","director"])
        self.assertEqual(produce(cfg)["voice"],result["voice"])

    def go_bundle(self):
        movie=self.root/"roughcut.mp4"
        movie.write_bytes(self.src.read_bytes())
        sub=self.root/"roughcut.srt"
        sub.write_bytes(b"fixture")
        receipt=dict(schema_version="agentfactory.roughcut-receipt/v1",
                     status="structural_checks_passed_not_semantically_verified",
                     video_sha256=checksum(movie),subtitle_sha256=checksum(sub),video_frames=60,
                     edl=dict(fps=30,output_frames=60,keep_map=[
                         dict(output_frames=dict(start_frame=a,end_frame=b)) for a,b in [(0,30),(30,60)]]))
        (self.root/"receipt.json").write_text(json.dumps(receipt))
        return sub

    def test_go_edl_and_subtitle_identity(self):
        sub=self.go_bundle()
        task=dict(roughcut=roughcut(self.root))
        self.assertEqual(inherited_joins(task,[[15,45]]),[500])
        self.assertEqual(inherited_joins(task,[[0,20],[40,60]]),[])
        sub.write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError,"Go roughcut"):
            roughcut(self.root)

    def test_sample_keeps_multiple_reviewed_spans(self):
        path=self.root/"long.wav"
        with wave.open(str(path),"wb") as w:
            w.setparams((1,2,48000,0,"NONE","NONE"))
            w.writeframes(bytes(180*3200))
        cfg=dict(audio=str(path),cuts=[[0,90],[120,210]],captions=[[0,6000,"one"]])
        sample(cfg,self.root)
        self.assertEqual(cfg["cuts"],[[0,90],[120,180]])
        self.assertEqual(cfg["captions"],[[0,5000,"one"]])

    def test_cue_coverage_and_deleted_word_clock(self):
        task=dict(review_cues=[0],prior_captions=[[0,500,"old"]])
        lines=[[0,500,"fixed"]]
        answer=dict(cue_checks=[dict(cue=0,output=0,text="fixed",observed="heard in fixture")])
        validate_review(task,answer,([[0,15]],lines))
        with self.assertRaisesRegex(ValueError,"missing cue"):
            validate_review(task,{},([[0,15]],lines))
        with self.assertRaisesRegex(ValueError,"disagrees"):
            validate_review(task,answer,([[15,30]],lines))


    def test_real_legacy_prefix_and_corrected_cue(self):
        audio=self.root/"prefix.wav"
        with wave.open(str(audio),"wb") as stream:
            stream.setparams((2,2,48000,0,"NONE","NONE"))
            stream.writeframes(bytes(47900*4))
        words=self.root/"words.json"
        words.write_text(json.dumps([[0,400,"old",0.2]]))
        cfg=dict(self.cfg,audio=str(audio),diagnostic_words=str(words),voice_only=True)
        def host(q):
            self.assertEqual(q["task"]["review_cues"],[0])
            self.assertEqual(q["task"]["target_frames"],30)
            return dict(nonce=q["nonce"],result=dict(cuts=[[0,30]],captions=[[0,1000,"fixed"]],
                cue_checks=[dict(cue=0,output=0,text="fixed",observed="fixture only")]))
        ready=produce(cfg,screen_host=host)
        record=json.loads(Path(ready["voice"]["path"]).read_bytes())
        self.assertEqual(record["checked_cues"],[0])
        self.assertEqual(record["captions"][0][2],"fixed")

    @ready
    def test_no_skipping_review_on_host_failure(self):
        def host(q):
            return dict(nonce=q["nonce"],blocked="unavailable")
        with patch("portrait_trial.render") as render:
            result=produce(self.cfg,screen_host=host)
            self.assertEqual(result["status"],"waiting_for_production_host")
            self.assertFalse(result["release"])
            render.assert_not_called()

    def test_go_clock_reaches_review_before_template(self):
        self.go_bundle()
        calls=[]
        def host(q):
            calls.append(q["purpose"])
            if q["purpose"]=="narration_transcribe":
                return dict(nonce=q["nonce"],result=[[0,300,"voice",1,0]])
            if q["purpose"]=="narration_align":
                self.assertEqual(q["task"]["roughcut"]["joins"],[30])
                return dict(nonce=q["nonce"],result=dict(cuts=[[0,60]],captions=[[0,2000,"voice"]]))
            self.assertEqual(q["task"]["join_times"],[1000])
            return dict(nonce=q["nonce"],blocked="listen required")
        cfg=dict(private=str(self.root),roughcut_dir=str(self.root),voice_only=True)
        result=produce(cfg,screen_host=host)
        self.assertEqual(calls,["narration_transcribe","narration_align","narration_join_review"])
        self.assertEqual(result["status"],"waiting_for_production_host")
        self.assertFalse(result["release"])
