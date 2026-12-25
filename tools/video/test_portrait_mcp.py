"""Cross-process DAG tests with synthetic media and scripted host decisions."""
import json
import subprocess
import tempfile
import time
import unittest
from pathlib import Path

from video_mcp import call_host,load_host,tool_catalog


class Bridge(unittest.TestCase):
    def setUp(self):
        temp=tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.base=Path(temp.name)
        src=self.base/"take.mp4"
        subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=s=96x160:r=30:d=2",
                        "-f","lavfi","-i","sine=frequency=330:duration=2","-c:v","libx264",
                        "-c:a","aac",str(src)],check=True)
        self.config=self.base/"host.json"
        self.config.write_text(json.dumps(dict(root=str(self.base),uploads={"clip":str(src)},
                                                portrait=dict(voice_only=True))))
        self.host=load_host(self.config)
        self.job=self.host.call("video_start",dict(upload_id="clip",duration_seconds=1))["job_id"]
        self.addCleanup(self.cleanup_worker)

    def cleanup_worker(self):
        self.call("video_cancel")
        from portrait_lock import exclusive
        path=self.host.root/self.job/"worker.lock"
        for i in range(100):
            with path.open("a+b") as f:
                try:
                    exclusive(f)
                    return
                except BlockingIOError:
                    time.sleep(.05)

    def call(self,name,**args):
        reply=call_host(self.host,name,dict(job_id=self.job,**args))
        self.assertNotIn("error",reply)
        return reply["result"]

    def wait(self,*states):
        for _ in range(400):
            r=self.call("video_next")
            if r["status"] in states:
                return r
            if r["status"] in ("failed","blocked"):
                self.fail(self.call("video_result"))
            time.sleep(.05)
        self.fail(r)

    def test_reconnect_and_evidence(self):
        self.assertEqual(len(tool_catalog(self.host.spec)),8)
        a=self.wait("awaiting_decision")
        self.assertEqual(a["task"]["purpose"],"narration_transcribe")
        self.assertNotIn(str(self.base),json.dumps(a))
        self.host=load_host(self.config)
        self.assertEqual(self.call("video_resume")["request_id"],a["request_id"])
        self.assertEqual(self.call("video_next"),a)
        key=a["task"]["task"]["source"]["evidence_id"]
        for kind in ("audio","frame","video"):
            self.assertTrue(self.call("video_evidence",evidence_id=key,kind=kind)["media_b64"])
        args=dict(request_id=a["request_id"],answer=dict(result=[[0,800,"voice",1,0]]))
        self.call("video_submit",**args)
        self.assertEqual(self.call("video_submit",**args)["status"],"already_submitted")
        b=self.wait("awaiting_decision")
        self.assertEqual(b["task"]["purpose"],"narration_align")
        self.assertIn("error",call_host(self.host,"video_submit",dict(job_id=self.job,
                     request_id=a["request_id"],answer=dict(result=[]))))
        self.call("video_submit",request_id=b["request_id"],answer=dict(result=dict(
                  cuts=[[0,30]],captions=[[0,1000,"voice"]])))
        self.wait("finished")
        out=self.call("video_result")["result"]
        self.assertEqual(out["status"],"voice_ready")
        self.assertFalse(out["release"])
        self.assertIn("evidence_id",out["speech_preview"]["path"])
        self.assertNotIn(str(self.base),json.dumps(out))

    def finish_voice(self):
        a=self.wait("awaiting_decision")
        self.call("video_submit",request_id=a["request_id"],answer=dict(result=[[0,800,"voice",1,0]]))
        b=self.wait("awaiting_decision")
        self.call("video_submit",request_id=b["request_id"],answer=dict(result=dict(
                  cuts=[[0,30]],captions=[[0,1000,"voice"]])))
        self.wait("finished")

    def test_content_key_and_integrity(self):
        self.finish_voice()
        root=self.host.root/self.job
        (self.base/"take.mp4").rename(self.base/"renamed.mp4")
        self.host.config["uploads"]["clip"]=str(self.base/"renamed.mp4")
        args=dict(upload_id="clip",duration_seconds=1)
        hit=self.host.call("video_start",args)
        self.assertTrue(hit["reused"])
        self.assertEqual(hit["job_id"],self.job)
        proof=json.loads((root/"outcome.json").read_bytes())["speech_preview"]
        Path(proof["path"]).write_bytes(b"corrupt")
        self.assertIn("error",call_host(self.host,"video_result",dict(job_id=self.job)))
        job=self.host.call("video_start",args)
        self.assertNotEqual(job["job_id"],self.job)
        self.job=job["job_id"]
        self.wait("finished")
        self.assertEqual(self.call("video_result")["result"]["cache_hits"],
                         ["narration_transcribe","narration_align","speech_pcm"])

    def test_script_and_model_change(self):
        self.finish_voice()
        script=self.base/"text.txt"
        script.write_text("revised")
        self.host.config["scripts"]={"new":str(script)}
        args=dict(upload_id="clip",duration_seconds=1,script_id="new")
        self.job=self.host.call("video_start",args)["job_id"]
        task=self.wait("awaiting_decision")["task"]
        self.assertEqual(task["purpose"],"narration_align")
        self.assertEqual(task["task"]["manuscript"],"revised")
        self.cleanup_worker()
        self.host.config["cache_versions"]={"model":"changed"}
        self.job=self.host.call("video_start",args)["job_id"]
        self.assertEqual(self.wait("awaiting_decision")["task"]["purpose"],"narration_transcribe")

    def test_concurrent_starts(self):
        from concurrent.futures import ThreadPoolExecutor
        from unittest.mock import patch
        def submit(_):
            return load_host(self.config).call("video_start",dict(upload_id="clip",duration_seconds=2))
        self.wait("awaiting_decision")
        with patch("portrait_mcp.launch") as launch, ThreadPoolExecutor(max_workers=4) as pool:
            jobs=list(pool.map(submit,range(6)))
            self.assertEqual(len({j["job_id"] for j in jobs}),1)
            self.assertEqual(sum(not j["reused"] for j in jobs),1)
            launch.assert_called_once()
            self.assertNotEqual(jobs[0]["job_id"],self.job)
            fresh=self.host.call("video_start",dict(upload_id="clip",duration_seconds=1,force_new=True))
            self.assertNotEqual(self.job,fresh["job_id"])
            self.assertFalse(fresh["reused"])

    def test_cancel_and_restart(self):
        a=self.wait("awaiting_decision")
        self.assertEqual(self.call("video_cancel")["status"],"cancelled")
        self.cleanup_worker()
        self.call("video_resume")
        b=self.wait("awaiting_decision")
        self.assertNotEqual(a["request_id"],b["request_id"])
        self.call("video_submit",request_id=b["request_id"],answer=dict(blocked="cannot hear"))
        self.wait("blocked")
        self.assertFalse(self.call("video_result")["result"]["release"])

    def test_interrupted_process_and_stale_ticket(self):
        from portrait_mcp import save
        old=self.wait("awaiting_decision")
        self.cleanup_worker()
        root=self.host.root/self.job
        save(root/"state.json",dict(status="running",job_id=self.job))
        self.assertEqual(self.call("video_status")["status"],"interrupted")
        self.call("video_resume")
        new=self.wait("awaiting_decision")
        self.assertNotEqual(new["request_id"],old["request_id"])
        self.assertIn("error",call_host(self.host,"video_submit",dict(job_id=self.job,
                      request_id=old["request_id"],answer=dict(blocked="late"))))

    def test_reject_external_paths(self):
        self.wait("awaiting_decision")
        for name,args in [("video_status",dict(job_id="../other")),
                          ("video_start",dict(upload_id="clip",private="/tmp")),
                          ("video_evidence",dict(job_id=self.job,evidence_id="/etc/passwd",kind="audio"))]:
            self.assertIn("error",call_host(self.host,name,args))
