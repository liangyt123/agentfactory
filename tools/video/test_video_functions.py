import hashlib, json, tempfile, unittest
from pathlib import Path
from unittest.mock import patch, Mock
from video_functions import VideoFunctions, tools, host_messages, dispatch, EXAMPLE


class HostTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        p = Path(temp.name)
        src = p / "source.mp4"
        src.write_bytes(b"media")
        self.host = VideoFunctions(src, p / "jobs", {"clip": src}, "host")
        with patch("video_functions.subprocess.Popen") as new:
            self.j = self.host.call("video_start", {"upload_id": "clip"})
            self.assertEqual(
                self.j, self.host.call("video_start", {"upload_id": "clip"})
            )
            new.assert_called_once()
        self.job = self.host.jobs[self.j["job_id"]]
        self.job["proc"].poll.return_value = None
        self.root = self.job["run"]
        self.req = (
            self.root / "decisions" / "000001-auto-visual-review" / "request.json"
        )
        self.req.parent.mkdir(parents=True)
        self.req.write_bytes(b"{}")
        self.pin = hashlib.sha256(self.req.read_bytes()).hexdigest()
        self.file = self.req.parent / "evidence-01.jpg"
        self.file.write_bytes(b"jpg")
        self.host.cli = Mock(
            return_value=json.dumps(
                dict(
                    status="ready",
                    request_sha256=self.pin,
                    request_path=str(self.req),
                    request=dict(
                        purpose="auto-visual-review",
                        attachments=[
                            dict(
                                name=self.file.name,
                                media_type="image/jpeg",
                                sha256=hashlib.sha256(b"jpg").hexdigest(),
                            )
                        ],
                    ),
                )
            )
        )
        (self.root / "visual.json").write_text('{"actions":[["contrast"]]}')
        self.args = dict(**self.j, request_sha256=self.pin, sheet=1)

    def test_reject(self):
        for name, args in [
            ("video_start", {"upload_id": "../file"}),
            ("video_start", {"upload_id": "clip", "command": "ls"}),
            ("video_next", dict(**self.j, wait_seconds=True)),
            ("video_result", self.j),
            ("video_evidence", dict(self.args, request_sha256="stale")),
            ("video_evidence", dict(self.args, sheet=0)),
        ]:
            with self.assertRaises(ValueError):
                self.host.call(name, args)
        self.file.write_bytes(b"tampered")
        with self.assertRaises(ValueError):
            self.host.call("video_evidence", self.args)

    def test_contract(self):
        verdict = dict(EXAMPLE, **self.j, request_sha256=self.pin)
        with self.assertRaises(ValueError):
            self.host.call("video_submit", verdict)
        self.host.call("video_evidence", self.args)
        self.assertEqual(self.host.call("video_submit", verdict)["status"], "submitted")
        self.assertEqual(
            json.loads(self.host.cli.call_args.args[1])["notes"], EXAMPLE["notes"]
        )
        verdict["notes"] = [dict(EXAMPLE["notes"][0], scene=3)]
        with self.assertRaises(ValueError):
            self.host.call("video_submit", verdict)

    def test_wire(self):
        for style in ["chat", "responses"]:
            self.assertEqual(len(tools(style)), 12)
            fn = dict(name="video_evidence", arguments=json.dumps(self.args))
            call = (
                dict(id="a", function=fn)
                if style == "chat"
                else dict(call_id="a", **fn)
            )
            messages = host_messages(self.host, [call], style)
            self.assertNotIn("base64", json.dumps(messages[0]))
            self.assertIn("data:image/jpeg;base64", json.dumps(messages[1]))
            self.assertEqual(
                dispatch(self.host, dict(id="err", name="other", arguments="{}"))[
                    "call_id"
                ],
                "err",
            )

    def test_candidate_requires_host_review(self):
        self.job["proc"].poll.return_value = 0
        (self.root / "run.json").write_text('{"stage":"auto","status":"candidate"}')
        path = self.root / "review.mp4"
        path.write_bytes(b"fixture")
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        (self.root / "editorial.json").write_text(json.dumps(dict(sha=digest)))
        self.assertEqual(self.host.poll(self.job)["status"], "candidate")
        with self.assertRaises(ValueError):
            self.host.call("video_result", self.j)
        jid = self.j["job_id"]
        state = self.host.call("video_next", dict(self.j, wait_seconds=0))
        self.assertEqual(state["next_tool"], "video_final_next")
        (self.root / "result.json").write_text("{}")
        with patch("release_verified.check_candidate"), patch("audience.assess") as assess:
            with self.assertRaises(RuntimeError):
                self.host.finalize(jid, Mock(), {digest})
            self.host.default_reference = dict(reference="ref", reference_sha256="pin")
            for name in ("input", "asr", "result"):
                (self.root / (name + ".json")).write_text('{"verification":{}}')
            (self.root / "visual.json").write_text("{}")
            report = {"viewer":{"answer":{"status":"reject","fixes":["repair the cut"],
                      "seam_checks":[{"ms":400,"clear":False}]}}}
            (self.root / "result.json").write_text(json.dumps({"verification":{"source":"test","cuts":[[12,18]]}}))
            raw = json.dumps(report).encode()
            (self.root / "audience.json").write_bytes(raw)
            assess.return_value = (["repair the cut"], hashlib.sha256(raw).hexdigest())
            previous = set()
            self.assertTrue(self.host.finalize(jid, Mock(), previous))
            self.assertIn(digest, previous)
            self.assertEqual(self.host.poll(self.job)["status"], "rejected")
            with patch("video_functions.subprocess.Popen") as new:
                second = self.host.retry(jid, {"upload_id": "clip"})
                self.assertNotEqual(second, jid)
                new.assert_called_once()
                self.assertEqual(json.loads(new.call_args.kwargs["env"]["AF_SPEECH_RECHECK"])["points"],[600])
            with self.assertRaises(ValueError):
                self.host.retry(jid, {"upload_id": "clip"})
            with self.assertRaises(ValueError):
                self.host.artifact(jid)

    def test_legacy_sampled_result_is_private(self):
        self.job["proc"].poll.return_value = 0
        path = self.root / "review.mp4"
        path.write_bytes(b"video")
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        for name, data in [
            ("result", dict(sha=digest)),
            ("run", dict(status="completed")),
            (
                "editorial",
                dict(
                    sha=digest,
                    status="sampled_visual_accept",
                    receipt=dict(result=dict(status="accept")),
                ),
            ),
        ]:
            (self.root / (name + ".json")).write_text(json.dumps(data))
        with self.assertRaises(ValueError):
            self.host.call("video_result", self.j)
        def store(name, obj):
            f = self.root / name
            f.write_text(json.dumps(obj))
            return hashlib.sha256(f.read_bytes()).hexdigest()
        identity = {"pending-review.mp4":digest}
        for name in ("director.yaml", "project.json", "rule.json"):
            identity[name] = store(name, {})
        identity["result.json"] = store("result.json",dict(sha=digest))
        identity["decoded.json"] = store("decoded.json",dict(decoded=400,sampled=80,failures=[]))
        sheets = [store(f"sheet-{i:02d}.jpg",i) for i in range(17)]
        pin = store("visual.json",dict(identity=identity,sampled=list(range(200)),sheets=sheets))
        review = dict(status="accept",summary="frames inspected")
        verdict = dict(result=review, manifest=pin,batches=[review],receipts=[dict(request_sha256="one",response_sha256="a")])
        def record():
            store("verdict.json",verdict)
            store("editorial.json",dict(sha=digest,status="sampled_visual_accept",receipt=verdict))
        record()
        with self.assertRaises(ValueError):
            self.host.call("video_result", self.j)
        verdict["batches"].append(review)
        verdict["receipts"].append(dict(request_sha256="two",response_sha256="b"))
        record()
        with self.assertRaises(ValueError):
            self.host.call("video_result", self.j)
        store("sheet-16.jpg", "changed")
        with self.assertRaises(ValueError):
            self.host.call("video_result", self.j)
        store("sheet-16.jpg",16)
        path.write_bytes(b"tampered")
        with self.assertRaises(ValueError):
            self.host.call("video_result", self.j)

    def test_template_and_script(self):
        self.host.templates = {
            "rabbit": dict(db=str(self.file), release="pin", selector="rabbit@v1")
        }
        self.host.scripts = {"clip": self.file}
        with patch("video_functions.subprocess.Popen") as run:
            j = self.host.call(
                "video_start", dict(upload_id="clip", template_id="rabbit")
            )
            argv = run.call_args.args[0]
            self.assertIn("-script", argv)
            self.assertIn("rabbit@v1", argv)
            self.assertNotEqual(self.j, j)
            for override in (dict(template_id="missing"), dict(script_id="different")):
                with self.assertRaises(ValueError):
                    self.host.call("video_start", dict(upload_id="clip", **override))
            run.assert_called_once()

    def test_script_submit(self):
        packet = json.loads(self.host.cli.return_value)
        packet["request"] = {"purpose": "auto-script-review"}
        self.host.cli.return_value = json.dumps(packet)
        (self.root / "alignment.json").write_text(
            '{"differences":[{"allowed":["keep"]}]}'
        )
        args = dict(
            **self.j,
            request_sha256=self.pin,
            status="checked",
            summary="matches",
            choices=[]
        )
        with self.assertRaises(ValueError):
            self.host.call("video_script_submit", args)
        args["choices"] = [dict(id=0, action="keep", reason="live speech")]
        self.assertEqual(
            self.host.call("video_script_submit", args)["status"], "submitted"
        )
        with self.assertRaises(ValueError):
            self.host.call("video_evidence", self.args)

    def test_paired_sidecar_requires_host_scope(self):
        src = self.host.uploads["clip"]
        src.with_suffix(".txt").write_text("授权口播文字稿")
        self.assertEqual(self.host.scripts, {})
        h = VideoFunctions(src, self.root, {"clip": src}, "host", paired_sidecars=True)
        self.assertEqual(h.scripts["clip"], src.with_suffix(".txt"))


class PullGate(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        base = Path(tmp.name)
        self.movie = base / "job/run/review.mp4"
        self.movie.parent.mkdir(parents=True)
        self.movie.write_bytes(b"test movie")
        from test_audience import seed
        seed(self.movie)
        ref = base / "ref.mp4"
        ref.write_bytes(b"test reference")
        from release_verified import checksum
        self.spool = base / "private"
        self.h = VideoFunctions(ref, base, {}, "test", playback_root=self.spool,
                                default_reference=dict(reference=ref, reference_sha256=checksum(ref)))
        import threading
        self.job = dict(run=self.movie.parent, lock=threading.Lock(), key=("clip", None, None),
                        resumed_sha=checksum(self.movie))
        self.h.jobs["job"] = self.job
        for name in ("input", "asr", "result", "editorial", "run"):
            self.movie.with_name(name+".json").write_text(json.dumps(dict(status="candidate",sha=checksum(self.movie))))
        for item in (patch("release_verified.check_candidate"),
                     patch("audience.media", lambda p: dict(sha=checksum(p), ms=30000)),
                     patch("audience.reference_features", return_value=(dict(stream=dict(sha=checksum(ref),ms=30000)),True))):
            item.start()
            self.addCleanup(item.stop)

    def call(self, kind, **kwargs):
        return self.h.call("video_final_"+kind, dict(job_id="job", **kwargs))

    def role(self, context, reject=False):
        from test_audience import fixture
        req = self.call("next")["request"]
        self.assertNotIn("files", req)
        answer = fixture(None, json.dumps(req), [])
        if reject:
            from test_audience import problem
            answer.update(status="reject",issues=problem(), fixes=["1000 ms repair caption contrast"])
        args = dict(nonce=req["nonce"], answer_json=json.dumps(answer))
        for key, stream in req["media"].items():
            handle = self.call("evidence", media=key, nonce=req["nonce"])["handle"]
            file = self.spool / (handle+".played.json")
            if not file.exists():
                with self.assertRaises(ValueError):
                    self.call("submit", **args)
            file.write_text(json.dumps(dict(context=context,handle=handle,nonce=req["nonce"],
                                            sha=stream["sha"],video_ms=stream["ms"],audio=True,continuous=True)))
        return args

    def test_isolation(self):
        args = self.role("first")
        self.assertEqual(self.call("submit", **args)["status"], "next_role")
        with self.assertRaises(ValueError):
            self.call("submit", **args)
        self.job.pop("av_contexts")
        with self.assertRaises(ValueError):
            self.call("submit", **self.role("first"))
        for context in ["second","third","fourth"]:
            self.assertEqual(self.call("submit", **self.role(context))["status"], "next_role")
        self.assertEqual(self.call("submit", **self.role("fifth"))["status"], "completed")

    def test_retry(self):
        self.call("submit", **self.role("first", True))
        for context in ["third","fourth","fifth"]:
            self.assertEqual(self.call("submit", **self.role(context))["status"], "next_role")
        self.h.jobs["child"] = {}
        with patch.object(self.h, "retry", return_value="child"), patch("video_functions.local_repairs"):
            self.assertEqual(self.call("submit", **self.role("second"))["status"], "reworking")
        self.assertTrue(self.h.jobs["child"]["av_feedback"])
        self.assertNotIn("approval", self.job)

class SpeechClockTests(unittest.TestCase):
    def test_inverse_at_rounded_and_multiple_cuts(self):
        from video_functions import source_points
        self.assertEqual(source_points([100,333,1000],[[10,13],[25,28]]),[100,433,1200])
