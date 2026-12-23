import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock
from release_verified import checksum, verify_batches, export_verified, check_release


class ReleaseGate(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name) / "job" / "run"
        self.root.mkdir(parents=True)
        self.file = self.root / "review.mp4"
        self.file.write_bytes(b"clip")
        self.result = dict(
            artifact_id="job",
            filename="review.mp4",
            bytes=4,
            sha256=checksum(self.file),
        )

    def test_interrupted(self):
        (self.root / "run.json").write_text('{"stage":"auto","status":"failed"}')
        with self.assertRaisesRegex(ValueError, "incomplete"):
            check_release(self.file, self.result)

    def test_no_fallback_to_mux(self):
        host = Mock()
        host.call.side_effect = ValueError("not accepted")
        dest = self.root / "public.mp4"
        with self.assertRaises(ValueError):
            export_verified(host, "job", dest)
        self.assertFalse(dest.exists())
        host.artifact.assert_not_called()

    def test_repack(self):
        (self.root / "run.json").write_text('{"stage":"auto","status":"candidate"}')
        (self.root / "editorial.json").write_text(
            json.dumps(dict(status="sampled_visual_accept", sha=self.result["sha256"]))
        )
        self.file.write_bytes(b"edit")
        with self.assertRaisesRegex(ValueError, "substituted"):
            check_release(self.file, self.result)

    def test_batch_evidence(self):
        decision = "000002-auto-visual-review"
        folder = self.root / "decisions" / decision
        folder.mkdir(parents=True)

        def put(path, data):
            path.write_text(json.dumps(data))
            return checksum(path)

        v = {"sheets": ["frame"]}
        pin = put(self.root / "visual.json", v)
        batch = dict(status="accept", notes=[], summary="read frames")
        request = put(
            folder / "request.json",
            dict(
                id=decision,
                purpose="auto-visual-review",
                prompt="manifest " + pin + ".",
                attachments=[dict(sha256="frame")],
            ),
        )
        response = put(
            folder / "response.json",
            dict(request_sha256=request, reviewer="agent", result=batch),
        )
        receipt = dict(
            decision_id=decision,
            request_sha256=request,
            response_sha256=response,
            reviewer="agent",
            replayed=False,
        )
        verdict = dict(manifest=pin, batches=[batch], receipts=[receipt])
        verify_batches(self.root, verdict, v)
        receipt["replayed"] = True
        with self.assertRaises(ValueError):
            verify_batches(self.root, verdict, v)
        receipt["replayed"] = False
        put(folder / "response.json", {})
        with self.assertRaises(ValueError):
            verify_batches(self.root, verdict, v)
