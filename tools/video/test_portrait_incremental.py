import copy
import hashlib
import json
from pathlib import Path
from unittest import TestCase
from unittest.mock import patch
from portrait_incremental import interval,workers,Prepared,render_picture
from portrait_trial import produce
import tempfile


class Incremental(TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root=Path(self.tmp.name)/"render"/"project"
        self.root.mkdir(parents=True)
        self.plan=dict(shots=[dict(start=i*1000,end=(i+1)*1000,layout="host",
                        cues=[[i*1000,(i+1)*1000,"test"]]) for i in range(6)])
        self.keys=[0,30,120,150,180]

    def test_bounds_and_anchors(self):
        after=copy.deepcopy(self.plan)
        after["shots"][2]["repairs"]=[dict(axis="music_curve")]
        self.assertIsNone(interval(self.plan,after,self.keys))
        after["av_events"]=[dict(ms=2000,word="test",anchor=2300)]
        self.assertEqual(interval(self.plan,after,self.keys),(30,120))
        after["shots"][-1]["layout"]="split"
        self.assertEqual(interval(self.plan,after,self.keys),(30,180))
        after["shots"][0]["end"]=1010
        self.assertEqual(interval(self.plan,after,self.keys),(0,180))

    def test_hardware_limit(self):
        self.assertEqual(workers(dict(render_workers=1)),1)
        with self.assertRaises(ValueError):
            workers(dict(render_workers=0))

    @patch("portrait_incremental.sp.check_output",return_value=b"ffmpeg test")
    def test_cache_and_corruption(self,version):
        cache=Prepared(self.root,[720,1280])
        path=self.root/"host.mp4"
        cache.obtain(path,["hash1"],lambda:path.write_bytes(b"first"))
        path.unlink()
        cache.obtain(path,["hash1"],lambda:self.fail("cache missed"))
        self.assertEqual(path.read_bytes(),b"first")
        blob=self.root/".content"/hashlib.sha256(b"first").hexdigest()
        blob.write_bytes(b"wrong")
        cache.obtain(path,["hash1"],lambda:path.write_bytes(b"first"))
        self.assertEqual(blob.read_bytes(),b"first")
        self.assertEqual(cache.hits,["host.mp4"])
        cache.obtain(path,["hash2"],lambda:path.write_bytes(b"new"))
        self.assertEqual(path.read_bytes(),b"new")

    @patch("portrait_incremental.splice")
    @patch("portrait_incremental.packets")
    def test_dispatch_only_repaired_gop(self,probe,splice):
        from release_verified import checksum
        probe.return_value=self.keys
        path=self.root/"base.mp4"
        path.write_bytes(b"old")
        cfg=dict(_repair_pin=checksum(path))
        self.plan.update(composition=dict(runtime_key="same"),inputs=dict(host="input"))
        changed=copy.deepcopy(self.plan)
        changed["shots"][2]["cues"][0][2]="repaired"
        calls=[]
        def run(*args):
            calls.append(args)
            Path(args[args.index("--output")+1]).write_bytes(b"replacement")
        _,report=render_picture(run,self.root,changed,self.plan,path,180,cfg,"same")
        self.assertEqual(report["reused"],90)
        offset=calls[0].index("--start")
        self.assertEqual(calls[0][offset:offset+4],("--start","1.000000000","--end","4.000000000"))
        splice.assert_called_once()
        same,report=render_picture(run,self.root,self.plan,self.plan,path,180,cfg,"same")
        self.assertEqual((same,report["reused"],len(calls)),(path,180,1))
        _,report=render_picture(run,self.root,changed,self.plan,path,180,cfg,"changed")
        self.assertEqual(report["reused"],0)
        self.assertNotIn("--start",calls[-1])

    def test_source_pin_required(self):
        path=self.root/"base.mp4"
        path.write_bytes(b"replaced")
        self.plan["composition"]=dict(runtime_key="same")
        with self.assertRaisesRegex(ValueError,"changed repair"):
            render_picture(None,self.root,self.plan,self.plan,path,180,dict(_repair_pin="bad"),"same")


class Dispatch(TestCase):
    def setUp(self):
        from test_portrait import Portrait
        self.case=Portrait()
        self.case.setUp()
        self.addCleanup(self.case.doCleanups)
        self.cfg=self.case.cfg
        self.movie=self.case.screen.root/"review.mp4"

    def test_registered_host_called_without_per_run_argument(self):
        from portrait_trial import review_session
        from trial_review import _screen_host
        def host(req):
            if req["purpose"]=="capabilities":
                return {"capabilities":[]}
            self.assertEqual(req["purpose"],"video_precheck")
            return self.case.args()
        with review_session(host):
            result=produce(self.cfg,self.movie)
        self.assertIsNone(_screen_host.get())
        self.assertEqual(result["status"],"blocked_with_preview")
        self.assertEqual(result["stage"],"full_review")
        self.assertIn("capability",result["reason"])
        self.assertFalse(result["release"])
        from portrait_usage import report
        calls={r["purpose"]:r["calls"] for r in report(self.cfg["private"])}
        self.assertEqual(calls["video_precheck"],1)
        self.assertEqual(calls["capabilities"],1)

    def test_session_isolation_and_missing_host(self):
        from portrait_trial import review_session
        from contextvars import Context
        with review_session(lambda _:self.fail("leaked host")):
            result=Context().run(produce,self.cfg,self.movie)
        self.assertEqual(result["waiting_for"],"review_host")
        self.assertFalse(result["running"])
        self.assertFalse(result["release"])

    def test_timeout(self):
        from model_review import read_host_line, HostDisconnected
        from threading import Event
        from unittest.mock import patch
        done=Event()
        try:
            with patch("builtins.input",side_effect=lambda:done.wait(2)):
                with self.assertRaisesRegex(HostDisconnected,"timeout"):
                    read_host_line(0.05)
        finally:
            done.set()

    def test_cli_default_call_eof_and_resume(self):
        import subprocess,sys
        cfg=self.case.path/"config.json"
        cfg.write_text(json.dumps(self.cfg,default=str))
        cmd=[sys.executable,str(Path(__file__).with_name("portrait_trial.py")),str(cfg),
             "--resume",str(self.movie)]
        closed=subprocess.run(cmd,input="",capture_output=True,text=True,timeout=30)
        self.assertEqual(closed.returncode,2,closed.stderr)
        req,waiting=map(json.loads,closed.stdout.splitlines())
        self.assertEqual(req["purpose"],"video_precheck")
        self.assertEqual(waiting["waiting_for"],"review_host")
        self.assertFalse((self.movie.parent/"precheck-result.json").exists())
        with subprocess.Popen(cmd,stdin=subprocess.PIPE,stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE,text=True) as proc:
            ready=json.loads(proc.stdout.readline())
            self.assertEqual(req["task"]["request"],ready["task"]["request"])
            self.assertNotEqual(req["id"],ready["id"])
            reply=dict(self.case.args(),id=ready["id"])
            out,err=proc.communicate(json.dumps(reply)+"\n",timeout=30)
            self.assertEqual(proc.returncode,2,err)
            caps,blocked=map(json.loads,out.splitlines())
            self.assertEqual(caps["purpose"],"capabilities")
            self.assertEqual(blocked["status"],"blocked_with_preview")
            self.assertEqual(blocked["stage"],"full_review")
            self.assertFalse(blocked["release"])
            self.assertEqual(Path(blocked["resume"]),self.movie.resolve())

    def test_direct_review_lease_retry_and_replay(self):
        def callback(req):
            self.assertEqual(req["purpose"],"video_precheck")
            self.assertTrue(req["fresh_context"])
            busy=produce(self.cfg,self.movie,screen_host=lambda _:self.fail("duplicate"))
            self.assertEqual(busy["status"],"precheck_running")
            return self.case.args()
        with self.assertRaisesRegex(ValueError,"stale screen"):
            produce(self.cfg,self.movie,screen_host=lambda _:dict(nonce="bad"))
        result=produce(self.cfg,self.movie,screen_host=callback)
        self.assertEqual(result["status"],"pending_human_review")
        self.assertFalse(result["release"])
        self.assertEqual(produce(self.cfg,self.movie,screen_host=lambda _:self.fail("duplicate")),result)

    def test_auto_revision_and_recheck(self):
        issue=dict(ms=100,observed="测试数字对比不足",fix="提高数字对比")
        revised=self.case.path/"revised.mp4"
        revised.write_bytes(b"test-only")
        plan=self.case.plan
        plan["revision"]=1
        plan["shots"][0]["repairs"]=[issue]
        from release_verified import checksum
        revised.with_suffix(".scope.json").write_text(json.dumps(dict(self.case.scope,sha256=checksum(revised))))
        calls=[]
        def review(q):
            t=q["task"]
            calls.append(t["request"]["nonce"])
            checks=[dict(ms=x["ms"],ok=False,observed="测试复核仍未达到要求") for x in t["repair_checks"]]
            return dict(nonce=calls[-1],findings=[issue],rechecks=checks)
        def rerender(*args,**kwargs):
            self.assertTrue(kwargs["staged"])
            yield from ("mix","encode","inspect")
            return revised
        with patch("portrait_trial.render",side_effect=rerender) as render:
            from portrait_trial import review_session
            with review_session(review):
                result=produce(self.cfg,self.movie)
        log=next((Path(self.cfg["private"])/"dag").glob("run-*.jsonl"))
        events=[json.loads(row) for row in log.read_bytes().splitlines()]
        executed=[e["node"].split("-",1)[1] for e in events if e["state"] not in ("started","skipped")]
        self.assertEqual(executed,["runtime","template","restore","precheck","repair","assets","mix","encode","inspect","precheck"])
        self.assertEqual((len(set(calls)),render.call_count),(2,1))
        self.assertEqual(result["status"],"blocked_with_preview")
        self.assertFalse(result["release"])
        self.assertEqual(result["screen"]["findings"],[issue])
        self.assertEqual(Path(result["candidate"]).read_bytes(),b"test-only")


class PacketReuse(TestCase):
    def test_real_range_keeps_decoded_pixels(self):
        import subprocess
        from portrait_incremental import splice,packets
        from portrait_hf import ff
        with tempfile.TemporaryDirectory() as folder:
            root=Path(folder)
            old=root/"old.mp4"
            patch_clip=root/"change.mp4"
            out=root/"new.mp4"
            for path,n,src in [(old,60,"testsrc2"),(patch_clip,15,"smptebars")]:
                ff("-f","lavfi","-i",src+"=size=160x90:rate=30",
                   "-frames:v",str(n),"-c:v","libx264","-g","15","-bf","0",
                   "-sc_threshold","0","-video_track_timescale","15360",path)
            self.assertEqual(packets(old,60),[0,15,30,45,60])
            splice(old,patch_clip,out,15,30,60)
            def frames(path):
                raw=subprocess.check_output(["ffmpeg","-v","error","-i",path,"-f","framemd5","-"])
                return [row.split(b",")[-1] for row in raw.splitlines() if not row.startswith(b"#")]
            first=frames(old)
            self.assertEqual(first[:15]+frames(patch_clip)+first[30:],frames(out))

    def test_review_copy_retains_checks(self):
        from trial_review import review_payload
        shot=dict(asset=dict(sha256="asset",path="local",title="scene"),example=dict(start=0,end=50))
        task=dict(direction=dict(shots=[shot],director=dict(shots=[dict(hashes=[1],needs=["fabric"])])),
                  repair_checks=[dict(ms=17)],request=dict(nonce="pin"))
        brief=review_payload(task)
        self.assertEqual(brief["repair_checks"],task["repair_checks"])
        self.assertEqual(brief["direction"]["shots"][0]["example"],shot["example"])
        self.assertNotIn("hashes",brief["direction"]["director"]["shots"][0])
        self.assertIn("hashes",task["direction"]["director"]["shots"][0])
