import copy
import hashlib
from pathlib import Path
import tempfile
import unittest

from select_document_evidence import select, verified_catalog


class SelectorTest(unittest.TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root=Path(self.tmp.name)
        self.content=b"<div>yields at auction</div><b>date and bidding</b>"
        self.h=hashlib.sha256(self.content).hexdigest()
        self.path=self.root/self.h
        self.path.write_bytes(self.content)
        self.doc={"id":"auction","url":"https://example.com/test",
            "label":"拍卖规则","type":"text/html","sha256":self.h,
            "witnesses":["yields at auction","date and bidding"],
            "concept_groups":[["拍卖","新发行"],["竞价","收益率"]],
            "display_fields":["竞价","收益率"]}
        self.catalog={"schema":"agentfactory.source-document-index/v1","documents":[self.doc]}

    def test_only_cooccurring_concepts_select(self):
        a=verified_catalog(self.catalog,self.root)
        rows=select([{"text":"拍卖很复杂。"},{"text":"来看国债拍卖的竞价。"}],a)
        self.assertEqual(len(rows),1)
        self.assertEqual(rows[0]["cue"],1)
        self.assertEqual(rows[0]["document_sha256"],self.h)
        self.assertNotIn("cut",rows[0])

    def test_ambiguous_source_does_not_pick_first(self):
        doc=copy.deepcopy(self.doc);doc["id"]="other"
        self.catalog["documents"].append(doc)
        result=select([{"text":"拍卖竞价"}],verified_catalog(self.catalog,self.root))
        self.assertEqual(result[0]["status"],"ambiguous")
        self.assertNotIn("source_url",result[0])

    def test_unverified_excerpt_is_rejected(self):
        self.doc["witnesses"][1]="claim absent"
        with self.assertRaisesRegex(ValueError,"authenticated witness"):
            verified_catalog(self.catalog,self.root)

    def test_changed_source_bytes_rejected(self):
        self.path.write_bytes(b"yields at auction date and bidding")
        with self.assertRaisesRegex(ValueError,"digest mismatch"):
            verified_catalog(self.catalog,self.root)


if __name__=="__main__":
    unittest.main()
