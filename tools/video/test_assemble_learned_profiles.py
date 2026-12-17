import hashlib
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest

from assemble_learned_profiles import assemble


class AssembleTest(unittest.TestCase):
    def setUp(self):
        self.temp=tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.d=Path(self.temp.name)

    def seed(self,n,rule,video="a"*64,status="candidate",color="#ABCDEF"):
        p=self.d/n
        raw=json.dumps(dict(schema="learn-replay/v1",status=status,evidence=dict(source_sha256=video),action=dict(background=color)))
        h=hashlib.sha256(raw.encode()).hexdigest()
        with sqlite3.connect(p) as c:
            c.execute("CREATE TABLE learned_recipe(id TEXT PRIMARY KEY,payload TEXT,sha256 TEXT)")
            c.execute("INSERT INTO learned_recipe VALUES(?,?,?)",(rule,raw,h))
        return p,h

    def test_identity_and_status_do_not_change(self):
        a,h=self.seed("a.sqlite","compare_full")
        b,j=self.seed("b.sqlite","evidence_inset_swap")
        out=self.d/"all.sqlite"
        z=assemble([a,b],out)
        self.assertEqual(z["input_dbs"][0]["rows"]["compare_full"],h)
        with sqlite3.connect(out) as c:
            self.assertEqual(dict(c.execute("select id,sha256 from learned_recipe")),{
                "compare_full":h,"evidence_inset_swap":j})
        with self.assertRaisesRegex(ValueError,"already exists"):
            assemble([a],out)

    def test_no_cross_sources_conflicts_or_promotion(self):
        a,_=self.seed("a.sqlite","compare_full")
        cases=[
            (self.seed("other.sqlite","evidence_inset_swap",video="b"*64)[0],"different acquisition"),
            (self.seed("conflict.sqlite","compare_full",color="#123456")[0],"conflicting"),
            (self.seed("release.sqlite","evidence_inset_swap",status="released")[0],"improperly promoted")]
        for b,error in cases:
            out=self.d/"should-not-exist.sqlite"
            with self.subTest(b=b),self.assertRaisesRegex(ValueError,error):
                assemble([a,b],out)
            self.assertFalse(out.exists())


if __name__=="__main__":
    unittest.main()
