import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from release_verified import copy_verified, checksum


class HumanGate(unittest.TestCase):
    @patch("release_verified.check_release")
    def test_host_boundary(self, check):
        with tempfile.TemporaryDirectory() as tmp:
            movie = Path(tmp)/"review.mp4"
            movie.write_bytes(b"original")
            result = dict(status="pending_human_review", artifact_id="job", sha256=checksum(movie), audience_sha256="review")
            target = Path(tmp)/"formal.mp4"
            preview = Path(tmp)/"human.preview.mp4"
            copy_verified(movie, result, preview)
            self.assertEqual(preview.read_bytes(), movie.read_bytes())
            ok = dict(job_id="job", sha256=checksum(movie), audience_sha256="review", decision="approve")
            for lookup in (None, True, lambda *_: None, lambda *_: dict(ok, decision="reject"),
                           lambda *_: dict(ok, sha256="changed"), lambda *_: dict(ok, job_id="other"),
                           lambda *_: dict(ok, audience_sha256="prior")):
                with self.assertRaises(ValueError):
                    copy_verified(movie, result, target, human_review=lookup)
                self.assertFalse(target.exists())
            copy_verified(movie, result, target, human_review=lambda *_: ok)
            self.assertEqual(target.read_bytes(), movie.read_bytes())
