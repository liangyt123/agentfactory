import copy
import sqlite3
from pathlib import Path
import tempfile
import unittest

from infer_replay_relation import find_relation, select_compatible_rule

HASHES={"source":"a"*64,"narration":"b"*64,"evidence":"c"*64}
VOICE=dict(schema="agentfactory.approved-synthetic-narration/v1",source_sha256=HASHES["source"],
           utterances=[dict(text=x) for x in (
                "先看一个具体账目。","记住这是同一笔钱。","合计为十二万美元。",
                "其中八万美元，由甲方承担。","另外四万美元，由乙方承担。","我们讲讲影响。")])
EVIDENCE=dict(data=[{"d":"2026-10-01","o":"80000","p":"40000","z":"120000"}],
    meta=dict(dataTypes={"d":"DATE","o":"CURRENCY","p":"CURRENCY","z":"CURRENCY"},
              dataFormats={x:"$10.20" for x in ("o","p","z")}))
class InferenceTest(unittest.TestCase):
    def infer(self,voice=VOICE,evidence=EVIDENCE):
        return find_relation(voice,evidence,"fixture publisher","fixture dataset",HASHES)

    def test_structured_amounts_no_fixed_field_or_cue_ids(self):
        f,t=self.infer()
        self.assertEqual(f["relation"],"part_whole")
        self.assertEqual(f["scale"],10000)
        self.assertEqual([x["field"] for x in [f["total"],*f["parts"]]],["z","o","p"])
        self.assertEqual(t["cue_ordinals"],[2,3,4])
        self.assertEqual([p["label"] for p in f["parts"]],["甲方承担","乙方承担"])

    def test_numbers_without_relational_semantics_abstain(self):
        b=copy.deepcopy(VOICE)
        b["utterances"][3]["text"]="这个数字是八万美元。"
        b["utterances"][4]["text"]="再提到四万美元。"
        with self.assertRaisesRegex(ValueError,"no uniquely supported relation"):
            self.infer(voice=b)

    def test_exact_partition_not_just_rounded_amounts(self):
        t=copy.deepcopy(EVIDENCE);t["data"][0]["p"]="39999"
        with self.assertRaisesRegex(ValueError,"no uniquely supported"):
            self.infer(evidence=t)

    def test_inconsistent_currency_formats_abstain(self):
        e=copy.deepcopy(EVIDENCE);e["meta"]["dataFormats"]["o"]="¥10.00"
        with self.assertRaisesRegex(ValueError,"no uniquely supported"):
            self.infer(evidence=e)

    def test_source_identity_must_bind(self):
        v=copy.deepcopy(VOICE);v["source_sha256"]="0"*64
        with self.assertRaisesRegex(ValueError,"not bound"):
            self.infer(voice=v)

    def test_no_recipe_no_fallback(self):
        with tempfile.TemporaryDirectory() as d:
            p=Path(d)/"rules.sqlite"
            with sqlite3.connect(p) as c:
                c.execute("create table learned_recipe(id primary key,payload,sha256)")
            with self.assertRaisesRegex(ValueError,"no unique validated recipe"):
                select_compatible_rule(p,"part_whole")


if __name__=="__main__":
    unittest.main()
