from pathlib import Path
import hashlib
import tempfile
import json
from types import SimpleNamespace
from contextlib import nullcontext
import unittest
from unittest.mock import Mock

import resume_public_motion as resume


class Resume(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name).resolve()
        self.state = dict(status="blocked", result=dict(requires_assets=True))
        self.host = SimpleNamespace(python="worker", call=Mock(return_value={"status":"starting"}))
        self.api = SimpleNamespace(
            transaction=lambda r: nullcontext(self.state), exclusive=Mock(),
            job_key=lambda cfg, py: hashlib.sha256(json.dumps(
                {k:v for k,v in cfg.items() if k!="_job_key"}, sort_keys=True).encode()).hexdigest(),
            save=lambda p,data:p.write_text(json.dumps(data)))
        self.cfg = dict(private=str(self.root),worker_interpreter="worker",
                        independent_template_review={"command":["/original"]},preferences={"keep":1})
        self.cfg["_job_key"] = self.api.job_key(self.cfg,"worker")
        self.path = self.root / "config.json"
        self.api.save(self.path,self.cfg)

    def go(self):
        self.api.save(self.root/"state.json",self.state)
        resume.migrate(self.host,self.root,self.api,True)

    def test_backup_and_idempotence(self):
        self.go()
        new = resume.read(self.path)
        self.assertTrue(new["allow_public_search"])
        self.assertEqual(new["preferences"]["keep"],1)
        self.assertEqual(new["independent_template_review"],self.cfg["independent_template_review"])
        self.assertEqual(new["_job_key"],self.api.job_key(new,"worker"))
        self.assertEqual(resume.read(next(self.root.glob("before-*.json"))),self.cfg)
        with self.assertRaises(ValueError):
            self.go()
        self.host.call.assert_called_once_with("video_resume",dict(job_id=self.root.name))

    def test_active_or_locked(self):
        self.state["status"]="running"
        self.go()
        self.state["status"]="blocked"
        self.api.exclusive.side_effect=BlockingIOError
        with self.assertRaises(BlockingIOError):
            self.go()
        self.host.call.assert_not_called()
        self.assertEqual(resume.read(self.path),self.cfg)

    def test_fingerprint(self):
        self.api.save(self.path,dict(self.cfg,reference="different"))
        with self.assertRaises(ValueError):
            self.go()
        self.host.call.assert_not_called()
