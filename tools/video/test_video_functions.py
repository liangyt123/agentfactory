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
            self.assertEqual(len(tools(style)), 5)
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

    def test_verified_result(self):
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
        self.assertEqual(self.host.call("video_result", self.j)["sha256"], digest)
        path.write_bytes(b"tampered")
        with self.assertRaises(ValueError):
            self.host.call("video_result", self.j)
