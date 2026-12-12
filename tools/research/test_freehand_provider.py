import json
from pathlib import Path
import tempfile
import unittest
from freehand_provider import parse_events, validate_request, docker_command, input_manifest


class FreeHandProviderTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = Path(self.tmp.name)
        for name in ("input", "work", "home"):
            (self.root/name).mkdir()
        (self.root/"task").write_text("research")
        self.req = {k: str(self.root/k) for k in ("input", "work", "home", "task", "output")}
        self.req.update(image="sha256:"+"a"*64, timeout_seconds=60, allow_network=False)
        self.sid = "20261212-123000-aabbcc"
        self.events = self.root/"events"

    def write_events(self, status="done", resumed=False):
        self.events.write_text("\n".join(json.dumps(x) for x in [
            dict(type="session", schema=1, id=self.sid, version="0.1.5", resumed=resumed),
            dict(type="model_call", turn=1), dict(type="tool_start", name="bash"),
            dict(type="tool_end", name="bash"), dict(type="result", status=status, session="/home/"+self.sid)
        ])+"\n")

    def test_docker_boundary(self):
        p = validate_request(self.req)
        cmd = docker_command(self.req, p, "fixed-test-name", None, 1000, 1000)
        self.assertIn("none", cmd)
        self.assertIn("--read-only", cmd)
        self.assertIn("type=bind,src="+str(p["input"])+",dst=/input,readonly", cmd)
        self.assertEqual(cmd[-3:], ["--json", "-p", "-"])
        self.assertNotIn("--privileged", cmd)

    def test_request_rejects_overlapping_mounts_and_tag(self):
        self.req["home"] = self.req["work"]
        with self.assertRaises(ValueError):
            validate_request(self.req)
        self.req["home"] = str(self.root/"home")
        self.req["image"] = "freehand:latest"
        with self.assertRaises(ValueError):
            validate_request(self.req)

    def test_events_and_resume(self):
        self.write_events()
        self.assertTrue(parse_events(self.events)["completed"])
        self.write_events(resumed=True)
        self.assertEqual(parse_events(self.events, self.sid)["session_id"], self.sid)
        with self.assertRaises(ValueError):
            parse_events(self.events, "20261212-123000-ffffff")

    def test_stopped_never_passes(self):
        self.write_events("stopped_max_cost")
        self.assertFalse(parse_events(self.events)["completed"])
        self.events.write_text('{"type":"result","status":"done"}\n')
        with self.assertRaises(ValueError):
            parse_events(self.events)

    def test_immutable_input_manifest(self):
        p = self.root/"input"
        a = input_manifest(p)
        (p/"file").write_text("x")
        self.assertNotEqual(a, input_manifest(p))
        (p/"link").symlink_to(self.root/"task")
        with self.assertRaises(ValueError):
            input_manifest(p)


if __name__ == "__main__":
    unittest.main()
