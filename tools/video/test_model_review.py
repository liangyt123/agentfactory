import hashlib
import json
from pathlib import Path
import sys
import tempfile
import unittest
from model_review import CommandReviewer

# Private transport harness. No accept responses, even in fixtures.
STUB = """
import sys,json,hashlib
from pathlib import Path
req=json.load(sys.stdin)
out=dict(id=req["id"],model="fixture")
out["capabilities"]=["script","images","continuous_av","isolated_context"]
if req["purpose"]!="capabilities":
    assert req["fresh_context"]
    out["image_digests"]=[hashlib.sha256(i.encode()).hexdigest() for i in req["images"]]
    out["playback"]={}
    for name,p in req["files"].items():
        assert p not in req["prompt"]
        out["playback"][name]=dict(sha=hashlib.sha256(Path(p).read_bytes()).hexdigest(),video_ms=10,audio=True,continuous=True)
    out["result"]={"status":"block"}
if len(sys.argv)>1:
    if sys.argv[1]=="silent" and out.get("playback"):
        out["playback"]["candidate"]["audio"]=False
    else:
        out.pop(sys.argv[1],None)
print(json.dumps(out))
"""


class TestModelReview(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.file = Path(temp.name) / "media.mp4"
        self.file.write_bytes(b"fixture")
        self.cmd = [sys.executable,"-c",STUB]

    def test_isolated_transport(self):
        c = CommandReviewer(self.cmd).preflight()
        self.assertEqual(c("auto-visual-review","p",["img"])["status"],"block")
        self.assertEqual(c("auto-script-review","p",[])["status"],"block")
        for role in ["viewer","template"]:
            keys = ["candidate"] if role=="viewer" else ["candidate","reference"]
            prompt = json.dumps(dict(files={k:str(self.file) for k in keys},
                                     media={k:dict(sha=hashlib.sha256(b"fixture").hexdigest(),ms=10) for k in keys}))
            self.assertEqual(c("auto-"+role+"-av",prompt,[])["status"],"block")
            with self.assertRaises(ValueError):
                CommandReviewer(self.cmd+["playback"])("auto-"+role+"-av",prompt,[])
            with self.assertRaises(ValueError):
                CommandReviewer(self.cmd+["silent"])("auto-"+role+"-av",prompt,[])

    def test_fail_closed(self):
        with self.assertRaises(RuntimeError):
            CommandReviewer(self.cmd+["capabilities"]).preflight()
        with self.assertRaises(ValueError):
            CommandReviewer(self.cmd+["id"]).preflight()
        with self.assertRaises(ValueError):
            CommandReviewer(self.cmd+["image_digests"])("auto-visual-review","p",["img"])
        with self.assertRaises(ValueError):
            CommandReviewer(self.cmd)("auto-visual-review","p",[])
