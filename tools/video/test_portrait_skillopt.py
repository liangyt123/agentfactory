import json
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
from unittest import TestCase
from unittest.mock import patch

import portrait_skillopt as bridge
from portrait_trial import produce
from skillopt_host_decision import HostDecision, RESPONSE
from skillopt_editorial import propose

from test_portrait_runtime import ready

class Feedback(TestCase):
    def setUp(self):
        from test_portrait import Portrait
        self.fx=Portrait()
        self.fx.setUp()
        self.addCleanup(self.fx.doCleanups)
        self.cfg=dict(self.fx.cfg,narration=str(self.fx.movie))
        self.calls=[]

    def host(self,q):
        self.calls.append(q["purpose"])
        if q["purpose"]=="narration_transcribe":
            return dict(nonce=q["nonce"],result=[[0,300,"voice",1,0]])
        if q["purpose"]=="narration_align":
            result=dict(cuts=[[0,60]],captions=[[0,2000,"私有台词"]])
        else:
            result=dict(cues={},private="private result")
        return dict(nonce=q["nonce"],result=result)

    @ready
    def fail(self):
        info=json.dumps(dict(streams=[dict(codec_type="video",duration="2"),dict(codec_type="audio")]))
        with patch("portrait_input.sp.check_output",return_value=info),patch("portrait_input.cut_audio",
                  side_effect=lambda src,cuts,out:out.write_bytes(b"test")),patch("portrait_trial.render") as render:
            result=produce(self.cfg,screen_host=self.host)
            render.assert_not_called()
        self.assertEqual(result["status"],"needs_revision")
        return result["skillopt"]

    def test_missing_provider_and_binding(self):
        with patch.dict("os.environ",AF_SKILLOPT_PYTHON="/nonexistent/python"):
            row=self.fail()
            self.assertEqual(row["status"],"awaiting_provider")
            self.assertEqual(self.calls,["narration_transcribe","narration_align","portrait_direct","portrait_direct"])
            self.assertEqual(bridge.resume(self.cfg,row["job"]),row)
            root=Path(self.cfg["private"])/"portrait-skillopt"/row["job"]
            self.assertNotIn("私有台词",(root/"training.json").read_text())
            self.assertNotIn("private result",(root/"failure.json").read_text())
            with self.assertRaises(ValueError):
                bridge.resume(dict(self.cfg,reference_sha256="wrong"),row["job"])
            (root/"baseline.md").write_text("tampered")
            with self.assertRaises(ValueError):
                bridge.resume(self.cfg,row["job"])

    def test_file_handoff_resume_and_candidate_quarantine(self):
        def worker(cmd,**kwargs):
            host=HostDecision(cmd[cmd.index("--decision-dir")+1])
            read=lambda k:Path(cmd[cmd.index(k)+1]).read_text()
            def reflect(*a,**kw):
                return json.loads(host.exchange("fixture","no source")[0])
            candidate=propose(read("--skill"),json.loads(read("--training")),reflect)
            if host.pending:
                return SimpleNamespace(returncode=75)
            Path(cmd[cmd.index("--output")+1]).write_text(candidate)
            return SimpleNamespace(returncode=0)
        before=bridge.baseline()
        with patch("portrait_skillopt.subprocess.run",side_effect=worker) as run:
            row=self.fail()
            job=row["job"]
            self.assertEqual(row["status"],"waiting_for_host")
            self.assertEqual(row,bridge.resume(self.cfg,job))
            self.assertEqual(run.call_count,1)
            response=Path(row["request"]).with_name("response.json")
            response.write_text(json.dumps(dict(schema=RESPONSE,reviewer="fixture",request_sha256=row["request_sha256"],
                result=dict(patch=dict(reasoning="test",edits=[dict(op="append",content="Check cue coverage.")] )))))
            out=bridge.resume(self.cfg,job)
            self.assertEqual(out["status"],"awaiting_independent_validation")
            from portrait_versions import draft
            record=draft(Path(out["candidate"]).parent)
            self.assertEqual(record["axis"],"layer_subtitle")
            self.assertEqual(record["parent"],out["rollback_sha256"])
            self.assertIsNone(record["reviewer"])
            self.assertFalse(out["promotion_allowed"] or out["release"])
            self.assertEqual(out,bridge.resume(self.cfg,job))
            self.assertEqual(run.call_count,2)
            self.assertEqual(bridge.baseline(),before)
            Path(out["candidate"]).write_text("changed")
            with self.assertRaises(ValueError):
                bridge.resume(self.cfg,job)

    def test_screen_symptom_never_trains_director(self):
        with TemporaryDirectory() as path,patch("portrait_skillopt.dispatch") as worker:
            root=Path(path)
            data=dict(status="pending_full_review",request={"sha256":"fixture"},
                      findings=[dict(ms=3,axis="motion",observed="private commentary")])
            bridge.record_review(root,{},data)
            self.assertFalse(list(root.iterdir()))
            data["status"]="needs_revision"
            for _ in range(2):
                bridge.record_review(root,{},data)
            files=list(root.iterdir())
            self.assertEqual(len(files),1)
            self.assertNotIn("private commentary",files[0].read_text())
            self.assertEqual(json.loads(files[0].read_bytes())["cases"][0]["target"],"motion_review")
            worker.assert_not_called()

    def test_fresh_host_bridge(self):
        with TemporaryDirectory() as tmp:
            p=Path(tmp)/"reflection"
            host=HostDecision(p)
            host.exchange("system","safe training only")
            ticket=dict(request=str(host.request),request_sha256=bridge.digest(host.request.read_bytes()))
            self.assertFalse(bridge.relay(lambda q:dict(nonce="stale"),ticket))
            self.assertFalse(host.response.exists())
            def reply(q):
                return dict(nonce=q["nonce"],request_sha256=q["request_sha256"],reviewer="fixture",
                            result=dict(patch=dict(reasoning="abstain",edits=[])))
            self.assertTrue(bridge.relay(reply,ticket))
            out,_=HostDecision(p).exchange("system","safe training only")
            self.assertEqual(json.loads(out)["patch"]["edits"],[])
