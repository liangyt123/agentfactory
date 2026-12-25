import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

from model_review import HostDisconnected
from portrait_learning import validate
from portrait_media import route,window_evidence
from release_verified import checksum


class Media(unittest.TestCase):
    def test_window_and_rejection_contract(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp)
            ref=root/"fixture.mp4"
            subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","testsrc2=s=128x192:r=30",
                            "-f","lavfi","-i","sine=frequency=440:sample_rate=48000","-t","1",str(ref)],check=True)
            req=dict(reference=str(ref),reference_sha256=checksum(ref),nonce="unique",
                     purpose="template_window_review",contract="review",fresh_context=True,
                     task=dict(window=[6,18],context=[3,21],fps=30,frames=30,cuts=[10]))
            data=window_evidence(req,root)
            self.assertEqual((data["frames"],data["samples"]),(18,28800))
            script=root/"reject.py"
            script.write_text('''import json,sys
q=json.load(sys.stdin)
if q["purpose"]=="capabilities":
    r=dict(model="fixture",capabilities=["script","images","continuous_av","isolated_context"])
else:
    assert "reference" not in q
    r=json.JSONDecoder().raw_decode(q["contract"].split("example: ",1)[1])[0]
    if sys.argv[1]!="copy": r["result"]["observed"]="fixture: continuous test pattern at frame 10"
    if sys.argv[1]=="short": r["playback"]["frames"]-=1
r["id"]=q["id"]
print(json.dumps(r))
''')
            spec=dict(kind="local",model="fixture",reviewer=dict(command=[sys.executable,str(script),"reject"]))
            cfg=dict(private=tmp,media_tool=spec)
            version=subprocess.check_output(["ffmpeg","-version"])
            with patch("portrait_media.decode",return_value=version) as cached:
                self.assertEqual(window_evidence(req,root),data)
                cached.assert_called_once_with("-version")
            for kind in ("local","external"):
                spec.update(kind=kind,allow_private_media=False)
                if kind=="external":
                    with self.assertRaises(ValueError):
                        route(cfg,None)
                    spec["allow_private_media"]=True
                reply=route(cfg,None)(req)
                validate(req["purpose"],reply["result"],req["task"])
                self.assertFalse(reply["result"]["ok"])
            spec["reviewer"]["command"][-1]="short"
            with self.assertRaises(HostDisconnected):
                route(cfg,None)(req)
            spec["reviewer"]["command"][-1]="copy"
            with self.assertRaisesRegex(HostDisconnected,"example text"):
                route(cfg,None)(req)
            with self.assertRaises(HostDisconnected):
                route(dict(private=tmp,media_tool=dict(kind="measure")),None)(req)
            Path(data["path"]).write_bytes(b"corrupt")
            with self.assertRaisesRegex(ValueError,"stale"):
                window_evidence(req,root)
