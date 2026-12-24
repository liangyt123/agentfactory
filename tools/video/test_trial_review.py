import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from release_verified import checksum, copy_verified
from test_audience import fixture, seed, problem
from trial_review import review_trial


class TrialTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = Path(tmp.name)
        self.ref = self.dir/"master.mp4"
        self.ref.write_bytes(b"reference")
        self.movie = self.dir/"piece.mp4"
        self.movie.write_bytes(b"trial")
        seed(self.movie)
        self.dest = self.dir/"ok.preview.mp4"
        self.cfg = dict(reference=self.ref, reference_sha256=checksum(self.ref))
        for mock in (patch("audience.media",lambda p: dict(sha=checksum(p),ms=30000)),
                     patch("audience.reference_features",return_value=(
                         dict(stream=dict(sha=checksum(self.ref),ms=30000)),False))):
            mock.start()
            self.addCleanup(mock.stop)

    def trial(self, decide=fixture, **kw):
        return review_trial(self.movie,self.cfg,self.dir/"private",self.dest,decide,**kw)

    def test_missing_reader(self):
        self.assertEqual(self.trial(None)["status"],"pending_review")
        with self.assertRaises(RuntimeError):
            self.trial(lambda *a: dict(status="unavailable"))
        self.assertFalse(self.dest.exists())

    def test_sampled(self):
        with self.assertRaises(ValueError):
            self.trial(lambda *a: dict(fixture(*a),mode="sampled"))
        self.assertFalse(self.dest.exists())

    def test_rejection_loop(self):
        def reject(*args):
            return dict(fixture(*args),status="reject",issues=problem(),fixes=["00:02 improve contrast"])
        self.assertEqual(self.trial(reject)["status"],"rejected")
        with self.assertRaises(ValueError):
            self.trial(reject,revise=lambda _: self.movie,retries=1)
        self.assertFalse(self.dest.exists())

    def test_revised_trial_restarts_both_roles(self):
        roles = []
        def decide(*args):
            roles.append(args[0])
            a = fixture(*args)
            if len(roles)==1:
                a.update(status="reject",issues=problem(),fixes=["00:02 improve contrast"])
            return a
        def revise(fixes):
            self.assertFalse(self.dest.exists())
            self.movie.write_bytes(b"changed")
            seed(self.movie)
            return self.movie
        self.trial(decide,revise=revise,retries=1)
        self.assertEqual(roles,["auto-template-av","auto-shots-av","auto-semantics-av","auto-viewer-av","auto-challenge-av"]*2)
        self.assertEqual(self.dest.read_bytes(),b"changed")

    def test_substitution(self):
        state = self.trial()
        original = next(self.dir.glob("private/*/run/review.mp4"))
        target = self.dir/"other.preview.mp4"
        self.ref.write_bytes(b"replaced")
        with self.assertRaises(ValueError):
            copy_verified(original,state,target)
        self.ref.write_bytes(b"reference")
        original.write_bytes(b"replaced")
        with self.assertRaises(ValueError):
            copy_verified(original,state,target)
        self.assertFalse(target.exists())
        self.assertEqual(self.dest.read_bytes(),b"trial")

    def test_no_master(self):
        self.dest = self.dir/"master-out.mp4"
        with self.assertRaises(ValueError):
            self.trial()
        self.assertFalse(self.dest.exists())

    def test_missing_scope(self):
        self.movie.with_suffix(".scope.json").unlink()
        with self.assertRaises(ValueError):
            self.trial()
        self.assertFalse(self.dest.exists())

    def test_coverage_and_numbers(self):
        for role,mutation in [
            ("shots",lambda a:a["checks"].pop()),
            ("shots",lambda a:a["checks"][0].update(middle="")),
            ("shots",lambda a:a["checks"].reverse()),
            ("semantics",lambda a:a["checks"].pop()),
            ("semantics",lambda a:a["checks"][0].update(visual_states=["15年","31年"])),
            ("semantics",lambda a:a["checks"][0].update(heard_numbers=["31台"])),
            ("semantics",lambda a:a["checks"][0].update(ok=False)),
            ("challenge",lambda a:a["checks"].pop()),
            ("viewer",lambda a:a.update(issues=problem())),
        ]:
            def bad(purpose,prompt,images):
                answer = fixture(purpose,prompt,images)
                if purpose=="auto-"+role+"-av":
                    mutation(answer)
                return answer
            with self.subTest(role=role), self.assertRaises(ValueError):
                self.trial(bad)
            self.assertFalse(self.dest.exists())

    def test_wrong_duration_and_stale_caption_list(self):
        path = self.movie.with_suffix(".scope.json")
        data = json.loads(path.read_text())
        data["shots"][-1][-1] -= 1
        path.write_text(json.dumps(data))
        with self.assertRaises(ValueError):
            self.trial()
        seed(self.movie)
        self.movie.write_bytes(b"second version")
        with self.assertRaises(ValueError):
            self.trial()

    def test_production_cut_mapping(self):
        from review_scope import scope
        root = self.dir/"run"
        root.mkdir()
        identity = {}
        for name,data in [("director.yaml",dict(scenes=[dict(start=0,end=40),dict(start=40,end=90)],
                            captions=[[0,30,"第一句"],[30,40,"去掉"],[40,90,"第二句"]])),
                          ("verification.json",dict(cuts=[[30,40]],frames=80))]:
            path=root/name
            path.write_text(json.dumps(data))
            identity[name]=checksum(path)
        (root/"visual.json").write_text(json.dumps(dict(identity=identity)))
        rows=scope(root,dict(ms=2667))
        self.assertEqual([r["start"] for r in rows["shots"]],[0,1000])
        self.assertEqual([r["text"] for r in rows["semantics"]],["第一句","第二句"])
        (root/"director.yaml").write_text("{}")
        with self.assertRaises(ValueError):
            scope(root,dict(ms=2667))


class HostIntegration(unittest.TestCase):
    def setUp(self):
        TrialTests.setUp(self)
        self.cfg.update(private=str(self.dir/"private"),destination=str(self.dest))
        self.cfg["reference"]=str(self.ref)
        from trial_review import stage
        self.path=stage(self.movie,self.cfg,self.cfg["private"])/"review.mp4"

    def test_stale(self):
        from trial_review import run_trial
        self.path.write_bytes(b"wrong")
        with self.assertRaises(ValueError):
            run_trial(self.path,self.cfg,resume=True)

    def test_no_host(self):
        from trial_review import run_trial
        with patch("builtins.input",side_effect=EOFError),patch("builtins.print"):
            with self.assertRaises(RuntimeError):
                run_trial(self.path,self.cfg,resume=True,stdio=True)
        self.assertFalse(self.dest.exists())

    def test_revision(self):
        from trial_review import run_trial
        requests=[]
        def reply():
            q=requests[-1]
            data=dict(id=q["id"],model="mock")
            if q["purpose"]=="capabilities":
                data.update(capabilities=["script","images","continuous_av","isolated_context"])
            elif q["purpose"]=="revise-trial":
                self.assertEqual(q["fixes"],["00:02 improve contrast"])
                new=self.dir/"private"/"new.mp4"
                new.write_bytes(b"corrected")
                seed(new)
                data.update(movie=str(new),sha256=q["sha256"])
            else:
                req=json.loads(q["prompt"])
                req["files"]=q["files"]
                answer=fixture(q["purpose"],json.dumps(req),[])
                if len(requests)==2:
                    answer.update(status="reject",issues=problem(),fixes=["00:02 improve contrast"])
                data.update(result=answer,playback={k:dict(sha=v["sha"],video_ms=v["ms"],
                            continuous=True,audio=True) for k,v in req["media"].items()})
            return json.dumps(data)
        with patch("builtins.input",side_effect=reply),patch("builtins.print",side_effect=lambda x,**kw:requests.append(json.loads(x))):
            result=run_trial(self.path,self.cfg,resume=True,stdio=True)
        self.assertEqual(result["status"],"reviewed_trial")
        self.assertEqual(self.dest.read_bytes(),b"corrected")
        self.assertEqual(len(requests),12)

    def test_direct_screen(self):
        from precheck import Precheck
        from trial_review import run_trial
        self.cfg["direct_precheck"]=True
        task=run_trial(self.path,self.cfg,resume=True)
        screen=Precheck(self.path.parent,self.cfg)
        args=dict(nonce=task["request"]["nonce"],findings=[])
        with self.assertRaises(ValueError):
            screen.call("video_precheck_submit",args)
        args["findings"]=[dict(ms=10,observed="abrupt",fix="move cut")]
        with self.assertRaises(ValueError):
            screen.call("video_precheck_submit",dict(args,nonce="wrong"))
        screen.call("video_precheck_submit",args)
        self.assertEqual(run_trial(self.path,self.cfg,resume=True)["status"],"needs_revision")
        self.assertFalse(self.dest.exists())
