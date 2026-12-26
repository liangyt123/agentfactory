import hashlib
import json
from pathlib import Path
import re
import sys
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import configure
import template_policy as policy
import stepharbor_subagent as plugin


class Review(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.child = plugin.OpenCode(sys.executable, self.root)

    def test_reported_tones(self):
        colors = ["red", "white", "green", "blue"]
        tones = ["high"] * 3 + ["low"]
        data = dict(colors=colors, tones=["high (1320Hz)"] * 3 + ["low (440Hz)"])
        self.assertTrue(policy.matches_probe(data, colors, tones))
        self.assertFalse(policy.matches_probe(data, colors, tones[::-1]))
        data["tones"][0] = "high (440Hz)"
        self.assertFalse(policy.matches_probe(data, colors, tones))

    def test_independent_verdict(self):
        path = self.root / "evidence.json"
        path.write_bytes(b"[]")
        digest = hashlib.sha256(path.read_bytes()).hexdigest()
        task = dict(evidence_path=str(path), evidence_sha256=digest)
        req = dict(id="1", purpose="template_learning_verify", reference_sha256="ref",
                   task=task, fresh_context=True, nonce="n")
        answer = dict(audio=True, continuous=True, ok=False, observed="00:03 mismatch",
                      evidence_sha256=digest, nonce="n", reference_sha256="ref")

        def simulate(command, folder, timeout, progress):
            self.assertEqual(json.loads((folder/"request.json").read_bytes()), req)
            ticket = re.search(r'"ticket":"([a-f0-9]+)"', command[-1])[1]
            (folder/"reply.json").write_text(json.dumps(dict(ticket=ticket, result=answer)))

        with patch.object(plugin, "_run", simulate):
            reply = policy.respond(self.child, req)
            self.assertEqual(reply["nonce"], "n")
            self.assertIs(reply["result"]["ok"], False)
            answer.update(ok=True, continuous=False)
            self.assertIn("blocked", policy.respond(self.child, req))
            answer.update(continuous=True, nonce="old")
            self.assertIn("blocked", policy.respond(self.child, req))
            answer.update(nonce="n")
            self.assertTrue(policy.respond(self.child, req)["result"]["ok"])
            path.write_bytes(b"changed")
            self.assertIn("blocked", policy.respond(self.child, req))

    def test_host_isolation(self):
        host = self.root / "host.json"
        original = b'{"portrait":{"allow_draft_preview":true}}'
        host.write_bytes(original)
        framework = Path(plugin.__file__).resolve().parents[2]
        with patch.object(configure.subprocess, "run") as run:
            run.return_value.stdout = b'{"id":"probe","blocked":"no audio"}'
            with self.assertRaisesRegex(RuntimeError, "no audio"):
                configure.configure(host, framework, sys.executable)
            self.assertEqual(list(self.root.iterdir()), [host])
            run.return_value.stdout = json.dumps(dict(id="probe", model="mock", capabilities=policy.CAPS)).encode()
            out = configure.configure(host, framework, sys.executable)
        self.assertEqual(host.read_bytes(), original)
        new = json.loads(out.read_bytes())["portrait"]
        self.assertTrue(new["allow_draft_preview"])
        command = new["independent_template_review"]["command"]
        with zipfile.ZipFile(command[1]) as z:
            self.assertEqual(z.read("stepharbor_subagent.py"), Path(plugin.__file__).read_bytes())
        import subprocess
        result = subprocess.check_output(command, input=b'{"purpose":"wrong","id":"x"}')
        self.assertIn("blocked", json.loads(result))
        # Invalid requests never invoke a child or create progress files.
        self.assertFalse((out.parent / "progress").exists())
        with zipfile.ZipFile(command[1]) as z:
            self.assertIn(b"progress_dir=", z.read("__main__.py"))

    @unittest.skipUnless(__import__("shutil").which("ffmpeg"), "requires ffmpeg")
    def test_real_probe_with_scripted_child(self):
        def child(command, folder, timeout, progress):
            import subprocess
            movie = folder / "probe.mp4"
            subprocess.run(["ffmpeg", "-v", "error", "-i", str(movie),
                            "-map", "0:v", "-map", "0:a", "-f", "null", "-"], check=True)
            ticket = re.search(r'"ticket":"([a-f0-9]+)"', command[-1])[1]
            result = dict(colors=["red", "green", "blue", "white"],
                          tones=["low (440Hz)", "high", "low", "high"],
                          model="fixture", method="scripted")
            (folder/"reply.json").write_text(json.dumps(dict(ticket=ticket, result=result)))
        with patch.object(plugin, "_run", child), patch.object(policy.secrets, "SystemRandom"), \
             patch.object(policy.secrets, "choice", side_effect=["low", "high"] * 2):
            reply = policy.respond(self.child, dict(purpose="capabilities", id="p"))
        self.assertEqual(reply.get("capabilities"), policy.CAPS, reply)
