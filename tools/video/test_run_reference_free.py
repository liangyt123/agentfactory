import hashlib
import json
from pathlib import Path
import shutil
from subprocess import run
import sys
import tempfile
import unittest

ENTRY=Path(__file__).with_name("run_reference_free.py")


@unittest.skipUnless(all(shutil.which(x) for x in ("unshare","bwrap")), "Linux isolation tools unavailable")
class ReferenceFreeTest(unittest.TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root=Path(self.tmp.name)
        self.seed=self.root/"fixture.txt"
        self.seed.write_text("allowed")
        self.app=self.root/"app.py"
        self.app.write_text("""from pathlib import Path
assert Path('/in/seed.txt').read_text()=='allowed'
assert not Path('/workspace').exists() and not Path('/home/agent').exists()
try:
    Path('/in/seed.txt').write_text('oops')
except OSError:
    pass
else:
    raise RuntimeError('input writing unexpectedly allowed')
Path('/out/replay.txt').write_text('visible result')
""")

    def call(self, *opts):
        return run([sys.executable,str(ENTRY),
            "--main","app.py","--code",f"app.py={self.app}",
            "--input",f"seed.txt={self.seed}","--out",str(self.root/"out"),*opts],
            capture_output=True,text=True)

    def test_only_declared_data_is_mounted(self):
        r=self.call()
        self.assertEqual(r.returncode,0,r.stderr)
        p=json.loads((self.root/"out"/"_sandbox-proof.json").read_text())
        self.assertTrue(p["isolation_asserted"])
        self.assertTrue(p["read_only_mounts_unchanged"])
        self.assertEqual(self.seed.read_text(),"allowed")
        self.assertIn("replay.txt",p["outputs_sha256"])

    def test_denied_hash_rejected_before_running(self):
        r=self.call("--deny-sha",hashlib.sha256(self.seed.read_bytes()).hexdigest())
        self.assertEqual(r.returncode,1,r.stderr)
        self.assertIn("forbidden reference digest",r.stderr)
        self.assertFalse((self.root/"out"/"replay.txt").exists())


if __name__=="__main__":
    unittest.main()
