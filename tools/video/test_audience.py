import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import Mock, patch
from audience import assess, checksum, validate
from produce_auto import produce
from release_verified import check_release


def inventory(movie):
    return dict(sha256=checksum(movie),shots=[[0,10000],[10000,30000]],
                captions=[[0,5000,"连续31年"],[6000,12000,"智能排产"]])


def seed(movie):
    file = movie.with_suffix(".scope.json")
    file.write_text(json.dumps(inventory(movie)))
    (movie.parent/"scope.json").write_bytes(file.read_bytes())
    (movie.parent/"trial.json").write_text(json.dumps(dict(sha256=checksum(movie),scope_sha256=checksum(file))))


def problem():
    return [dict(ms=400,severity="P1",cause="test problem",fix="change cut")]


def fixture(role, prompt, images):
    req = json.loads(prompt)
    spans = [dict(picture="picture event " + str(i), sound="spoken line " + str(i),
                  continuity="handoff to " + str(i), **{"from": i, "to": i+10000})
             for i in (0, 10000, 20000)]
    checks = [dict(id=r["id"],ok=True,heard_numbers=r.get("numbers",[]),
                   caption_numbers=r.get("numbers",[]),visual_states=r.get("numbers",[]),
                   **{k:"test observation "+k+r["id"] for k in req["required_fields"]})
              for r in req.get("scope",[])]
    return dict(issues=[],checks=checks,nonce=req["nonce"], media=req["media"], mode="continuous_av",
                status="accept", overall="test overall observation", timeline=spans,
                fixes=[], axes={key: dict(score=4, why="test reason " + key,
                                         **{k: 500 for k in req["media"]})
                                for key in req["axes"]})


class FinalGate(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.movie = Path(folder.name) / "review.mp4"
        self.movie.write_bytes(b"fixture")
        seed(self.movie)
        self.ref = self.movie.with_name("reference.mp4")
        self.ref.write_bytes(b"other")
        self.cfg = dict(reference=self.ref, reference_sha256=checksum(self.ref))
        self.path = self.movie.parent / "audience.json"
        cached = patch("audience.reference_features",
                       return_value=(dict(stream=dict(sha=checksum(self.ref), ms=30000)), True))
        cached.start()
        self.addCleanup(cached.stop)
        fake = patch("audience.media", lambda p: dict(sha=checksum(p), ms=30000))
        fake.start()
        self.addCleanup(fake.stop)

    def test_receipt(self):
        fixes, pin = assess(self.movie, self.cfg, fixture)
        self.assertFalse(fixes)
        result = dict(sha256=checksum(self.movie), audience_sha256=pin)
        with patch("release_verified.check_candidate"):
            check_release(self.movie, result)
            self.path.write_text("{}")
            with self.assertRaises(ValueError):
                check_release(self.movie, result)

    def test_missing_and_stale(self):
        assess(self.movie, self.cfg, fixture)
        reports = json.loads(self.path.read_text())
        for role, report in reports.items():
            r, a = report["request"], report["answer"]
            self.assertEqual("reference" in r["media"], role == "template")
            for bad in (dict(mode="frames"), dict(nonce="old"),
                        dict(timeline=a["timeline"][:-1]),
                        dict(timeline=a["timeline"][1:]), dict(axes={}),
                        dict(fixes=["unresolved issue"])):
                with self.assertRaises(ValueError):
                    validate(r, dict(a, **bad))

    def test_one_veto(self):
        def reject(*args):
            a = fixture(*args)
            if args[0] == "auto-viewer-av":
                a["axes"]["pace"]["score"] = 2
                a.update(status="reject",issues=problem(), fixes=["shorten pause at 9s"])
            return a
        fixes, pin = assess(self.movie, self.cfg, reject)
        self.assertTrue(fixes)
        with patch("release_verified.check_candidate"), self.assertRaises(ValueError):
            check_release(self.movie, dict(sha256=checksum(self.movie), audience_sha256=pin))

    def test_missing_reader(self):
        with self.assertRaises(RuntimeError):
            assess(self.movie, self.cfg, lambda *args: dict(status="unavailable"))
        self.assertFalse(self.path.exists())

    def test_reference(self):
        self.cfg["reference_sha256"] = "stale"
        with self.assertRaises(ValueError):
            assess(self.movie, self.cfg, fixture)

    def test_rework(self):
        host = Mock()
        host.call.side_effect = [dict(job_id="a"), dict(status="candidate"),
                                 dict(status="candidate"), dict(status="candidate"),
                                 dict(artifact_id="c")]
        host.finalize.side_effect = [["adjust pacing"], ["repair mix"], []]
        host.retry.side_effect = ["b", "c"]
        self.assertEqual(produce(host, {}, Mock()), dict(artifact_id="c"))
        self.assertEqual(host.retry.call_count, 2)
        results = [c.args[1] for c in host.call.call_args_list if c.args[0] == "video_result"]
        self.assertEqual(results, [dict(job_id="c")])


class Restart(unittest.TestCase):
    def test_resume_only_missing_review(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)/"job"/"run"
            root.mkdir(parents=True)
            movie, ref = root/"review.mp4",root/"ref.mp4"
            movie.write_bytes(b"movie")
            seed(movie)
            ref.write_bytes(b"ref")
            cfg=dict(reference=ref,reference_sha256=checksum(ref))
            calls=[]
            def callback(role,prompt,images):
                calls.append((role,json.loads(prompt)["nonce"]))
                if len(calls)==2:
                    raise InterruptedError()
                return fixture(role,prompt,images)
            with patch("audience.media",return_value=dict(sha=checksum(movie),ms=30000)) as probe, patch(
                 "audience.reference_features",return_value=(dict(stream=dict(sha=checksum(ref),ms=30000)),True)):
                with self.assertRaises(InterruptedError):
                    assess(movie,cfg,callback)
                self.assertFalse((root/"audience.json").exists())
                result=assess(movie,cfg,callback)
                self.assertEqual(result,assess(movie,cfg,callback))
                self.assertEqual([x[0] for x in calls],["auto-template-av","auto-shots-av","auto-shots-av","auto-semantics-av","auto-viewer-av","auto-challenge-av"])
                self.assertEqual(calls[1],calls[2])
                probe.assert_called_once()
                with self.assertRaises(ValueError):
                    assess(movie,dict(cfg,preferences=dict(theme="other")),callback)
                movie.write_bytes(b"changed")
                with self.assertRaises(ValueError):
                    assess(movie,cfg,callback)


class SpeechSeams(unittest.TestCase):
    def test_clock_and_required_listening(self):
        from audience import review_seams, AXES
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            proof = root / "verification.json"
            proof.write_text(json.dumps(dict(cuts=[[12, 18]], frames=90)))
            (root/"visual.json").write_text(json.dumps(dict(
                joins=[[11,18],[35,36]], identity={"verification.json":checksum(proof)})))
            points = review_seams(root)
            self.assertEqual(points, [400,1000])
            req = dict(nonce="test", role="viewer", media=dict(candidate=dict(ms=30000)),
                       axes=AXES["viewer"], listen_ms=points)
            answer = fixture(None,json.dumps(req),[])
            with self.assertRaises(ValueError):
                validate(req,answer)
            answer["seam_checks"] = [dict(ms=t,heard="test audible join "+str(t),clear=True)
                                     for t in points]
            self.assertTrue(validate(req,answer))
            answer["seam_checks"][0]["clear"] = False
            with self.assertRaises(ValueError):
                validate(req,answer)
            answer.update(status="reject",issues=problem(), fixes=["400ms remove broken restart"])
            self.assertFalse(validate(req,answer))
            proof.write_text("{}")
            with self.assertRaises(ValueError):
                review_seams(root)

class SpeechEventClock(unittest.TestCase):
    def test_repaired_and_unrepaired_points_without_visual_joins(self):
        from audience import review_seams
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            proof = root/"verification.json"
            proof.write_text(json.dumps(dict(cuts=[[12,18]],frames=90)))
            director = root/"director.yaml"
            director.write_text(json.dumps(dict(semantic=dict(
                speech_events=[dict(ms=1500),dict(ms=500)],
                speech_repairs=[["onset",1800]],
                synthetic_speech=dict(target_ms=[2000,2400])))))
            (root/"visual.json").write_text(json.dumps(dict(joins=[],identity={
                "director.yaml":checksum(director),"verification.json":checksum(proof)})))
            self.assertEqual(review_seams(root),[400,1300,1600,1800,2200])
            director.write_text("{}")
            with self.assertRaises(ValueError):
                review_seams(root)
