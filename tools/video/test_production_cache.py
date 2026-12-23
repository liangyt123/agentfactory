import json
import tempfile
from pathlib import Path
import unittest
from unittest.mock import patch
from audience import reference_features
from release_verified import checksum
from video_functions import local_repairs, VideoFunctions


class ProductionCache(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.source = self.root / "source.mp4"
        self.source.write_bytes(b"fixture")

    def test_reference_invalidation(self):
        db = self.root / "features.sqlite"
        with patch("audience.media") as inspect, patch("audience.subprocess.check_output") as run:
            inspect.return_value = dict(sha=checksum(self.source), ms=1000)
            run.side_effect = [b"ffmpeg 1", bytes(256), b"ffmpeg 1", b"ffmpeg 2", bytes(256)]
            for hit in [False, True, False]:
                data, cached = reference_features(self.source,checksum(self.source),db)
                self.assertEqual(data["seconds"],1)
                self.assertEqual(cached,hit)
            self.assertEqual(inspect.call_count,2)
            pin = checksum(self.source)
            self.source.write_bytes(b"changed")
            with self.assertRaises(ValueError):
                reference_features(self.source,pin,db)

    def test_repair_after_trim(self):
        root = self.root
        (root / "result.json").write_text(json.dumps(dict(verification=dict(
            frames=100, cuts=[[5, 15],[20,25]]))))
        (root / "visual.json").write_text(json.dumps(dict(
            scenes=[[0,44,"title"],[44,65,"graphic"]], actions=[[],["contrast"]])))
        receipt = root / "audience.json"
        answer = dict(status="reject", fixes=["low contrast at 1s"],
                      local_edits=[dict(ms=1000,action="contrast")])
        receipt.write_text(json.dumps(dict(viewer=dict(answer=answer))))
        pin = checksum(receipt)
        self.assertEqual(local_repairs(root,pin), [dict(scene=1,action="contrast")])
        answer["local_edits"][0]["action"] = "replace"
        receipt.write_text(json.dumps(dict(viewer=dict(answer=answer))))
        with self.assertRaises(ValueError):
            local_repairs(root,pin)
        self.assertEqual(local_repairs(root,checksum(receipt)),[])

    def test_cross_session_index(self):
        def new_host():
            host = VideoFunctions(self.source, self.root, {"raw":self.source}, "tester")
            host.env.pop("AF_RENDER_CACHE",None)
            return host
        with patch("video_functions.subprocess.Popen") as popen:
            host = new_host()
            jid = host.start("raw")["job_id"]
            job = host.jobs[jid]
            run = job["run"]
            run.mkdir()
            (run / "result.json").write_text("{}")
            (run / "review.mp4").write_bytes(b"candidate")
            host.render_index(job["cache_key"],jid)
            new_host().start("raw")
            self.assertEqual(popen.call_args.kwargs["env"]["AF_RENDER_CACHE"],str(run))
            self.source.write_bytes(b"new")
            new_host().start("raw")
            self.assertNotIn("AF_RENDER_CACHE",popen.call_args.kwargs["env"])
