import json
from pathlib import Path
import os
import subprocess
import tempfile
import unittest

from freehand_provider import hash_file, validate_request, run, verify_run
from research_backend import native_command, native_cleanup, prepare_external


class BackendTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        for key in ("input", "work", "home"):
            (self.root/key).mkdir()
        (self.root/"task").write_text("study")
        self.req = {k: str(self.root/k) for k in ("input","work","home","task","output")}
        self.req.update(timeout_seconds=60, allow_network=False)
        self.request = self.root/"request.json"

    def test_native_explicit_and_hash_bound(self):
        exe = self.root/"freehand"
        exe.write_text("#!/bin/sh\nexit 0\n")
        exe.chmod(0o700)
        self.req.update(backend="native", native_executable=str(exe), native_sha256=hash_file(exe))
        with self.assertRaises(ValueError):
            validate_request(self.req)
        self.req.update(allow_network=True, allow_native_host_execution=True)
        validate_request(self.req)
        self.assertEqual(native_command(self.req, "session"), [str(exe), "--resume", "session", "--json", "-p", "-"])
        exe.write_text("changed")
        with self.assertRaises(ValueError):
            validate_request(self.req)

    def test_native_group_cleanup(self):
        proc = subprocess.Popen(["sleep", "30"], start_new_session=True)
        try:
            self.assertTrue(native_cleanup(proc))
            self.assertIsNotNone(proc.poll())
        finally:
            if proc.poll() is None:
                proc.kill()
                proc.wait()

    def test_external_actual_media_and_tamper(self):
        source = self.root/"input"/"fixture.mp4"
        subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","testsrc2=size=160x284:rate=30:duration=1","-c:v","libx264","-threads","1",str(source)],check=True)
        self.req.update(backend="external", media_verification=dict(source=source.name,start=3,end=30,step=5))
        self.request.write_text(json.dumps(self.req))
        prepared = prepare_external(self.req, validate_request(self.req))
        candidate = dict(schema="agentfactory.external-research-candidate/v1",
                         request_sha256=prepared["request_sha256"], findings=["candidate observation"],
                         unknowns=["mechanism unverified"], promotion_allowed=False)
        path = Path(prepared["candidate"])
        path.write_text(json.dumps(dict(candidate, promotion_allowed=True)))
        with self.assertRaises(ValueError):
            run(self.request)
        path.write_text(json.dumps(candidate))
        receipt = run(self.request)
        self.assertFalse(receipt["agent_process_started"])
        self.assertEqual(receipt["backend"],"external")
        result = verify_run(self.request, receipt)
        self.assertEqual(result["samples_verified"],6)
        self.assertFalse(result["promotion_allowed"])
        (self.root/"output"/"candidate.json").write_text("{}")
        with self.assertRaises(ValueError):
            verify_run(self.request, receipt)


if __name__ == "__main__":
    unittest.main()
