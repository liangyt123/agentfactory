import json
import os
from pathlib import Path
from tempfile import TemporaryDirectory
from types import SimpleNamespace
import unittest

from skillopt_host_decision import HostDecision, RESPONSE, digest


def fake_module():
    def no_fallback(**_):
        raise AssertionError("network transport must not be called")
    module = SimpleNamespace(chat_optimizer=no_fallback)
    def reflect(*args, **kwargs):
        raw, _ = module.chat_optimizer(system="Analyze", user="sanitized train failure")
        return json.loads(raw)
    module.run_error_analyst_minibatch = reflect
    return module


class HostRegression(unittest.TestCase):
    def test_pending_resume_does_not_use_model_sdk(self):
        with TemporaryDirectory() as tmp:
            p = Path(tmp, "reflection-01")
            m = fake_module()
            original = m.chat_optimizer
            host = HostDecision(p)
            first = host.reflect(m)
            self.assertEqual(first["patch"]["edits"], [])
            self.assertTrue(host.pending)
            request = json.loads(host.request.read_bytes())
            self.assertEqual(request["id"], p.name)
            self.assertNotIn("attachments", request)
            self.assertEqual(request["output_specification"]["status"], "available")
            self.assertEqual(p.stat().st_mode & 0o077, 0)
            self.assertIs(m.chat_optimizer, original)
            result = {"patch": {"reasoning": "avoid an unsuitable image", "edits": [
                {"op": "append", "content": "Keep questions on the presenter unless they need visual evidence."}]}}
            host.response.write_text(json.dumps(dict(schema=RESPONSE, request_sha256=digest(host.request.read_bytes()),
                                                     reviewer="host-test", result=result)))
            resume = HostDecision(p)
            self.assertEqual(resume.reflect(m), result)
            self.assertFalse(resume.pending)

    def test_changed_inputs_bad_identity_and_duplicate_response_fields_are_blocked(self):
        with TemporaryDirectory() as tmp:
            d = HostDecision(Path(tmp, "reflection-01"))
            d.exchange("Analyze", "v1")
            with self.assertRaisesRegex(ValueError, "request changed"):
                d.exchange("Analyze", "v2")
            d.response.write_text(json.dumps(dict(schema=RESPONSE, request_sha256="0"*64,
                                                  reviewer="host-test", result={})))
            with self.assertRaisesRegex(ValueError, "does not bind"):
                d.exchange("Analyze", "v1")
            d.response.write_text('{"schema":"x","schema":"y"}')
            with self.assertRaisesRegex(ValueError, "duplicate field"):
                d.exchange("Analyze", "v1")

    def test_symlink_decision_response_not_followed(self):
        with TemporaryDirectory() as tmp:
            d = HostDecision(Path(tmp, "reflection-01"))
            d.exchange("Analyze", "v1")
            dest = Path(tmp, "elsewhere")
            dest.write_text("{}")
            os.symlink(dest, d.response)
            with self.assertRaisesRegex(ValueError, "regular file"):
                d.exchange("Analyze", "v1")


if __name__ == "__main__":
    unittest.main()
