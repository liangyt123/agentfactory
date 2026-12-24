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
        from portrait_trial import frames
        with patch("portrait_trial.sp.run"),patch("portrait_trial.sp.Popen") as popen:
            popen.return_value.__enter__.return_value.stdout.read.return_value=b""
            with patch("portrait_trial.select.select",return_value=([1],[],[])), \
                    patch("portrait_trial.os.read",return_value=b""), frames("fake",20,20,1) as read:
                with self.assertRaisesRegex(ValueError,"short frame"):
                    read()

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
        task=produce(cfg)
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

    def test_coverage_blocks_before_encoding(self):
        from portrait_trial import produce
        file=Path(self.cfg["profile"])
        data=json.loads(file.read_text())
        data["layouts"]["split"]["pct"]=30
        file.write_text(json.dumps(data))
        cfg=dict(self.cfg,host=str(self.movie),audio=str(self.movie),cuts=[[0,60]])
        with patch("portrait_trial.frames") as decode:
            result=produce(cfg)
            self.assertEqual(result["status"],"needs_revision")
            self.assertTrue(result["requires_assets"])
            decode.assert_not_called()
