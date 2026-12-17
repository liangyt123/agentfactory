#!/usr/bin/env python3
"""Policy and pixel seams for same-topic containment (synthetic fixtures)."""
import copy
import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

from PIL import Image, ImageChops
from replay_relation_contract import sha
from replay_relation_containment import ContainmentReplay, HISTORICAL_FIELDS, TIC, TIC_URL, plan_containment
from replay_relation_documents import Documents


class ContainmentTest(unittest.TestCase):
    def setUp(self):
        t=tempfile.TemporaryDirectory()
        self.addCleanup(t.cleanup)
        self.raw=Path(t.name)/"raw.json"
        self.hash="b"*64
        self.cues=[
            dict(start=4,end=6,text="另外是另一份。"),
            dict(start=6,end=9,text="先看清楚，这不是国内和国外各占多少。"),
            dict(start=9.3,end=12.2,text="外国投资者持有的，只是公众持有的一部分。"),
            dict(start=12.5,end=16.2,text="真想回答谁在增持，得用同口径的数据看变化。"),
            dict(start=16.4,end=17.7,text="再看别的问题。"),
        ]
        self.trk=dict(source_sha256=self.hash,segments=[])
        words=[
            [(6.8,7.0,"不是"),(7.0,7.3,"国内"),(7.6,7.95,"国外")],
            [(9.3,9.9,"外国投资者"),(10.0,10.2,"只是"),(11.8,12.16,"一部分")],
            [(14.1,14.45,"口径")],
        ]
        for i,cue in enumerate(self.cues):
            self.trk["segments"].append(dict(start=cue["start"],end=cue["end"],words=[] if i not in (1,2,3) else
                [dict(start=a,end=b,text=s,probability=.96) for a,b,s in words[i-1]]))
        self.flush()
        self.scene=SimpleNamespace(
            values=[dict(field=v,cue=i-2) for i,v in enumerate(HISTORICAL_FIELDS)],
            facts=dict(publisher="美国财政部",dataset="Debt to the Penny",as_of="2026-09-30"),
            plan=dict(leave=[6,6]), a=dict(zoom_box=[.02,.04,.96,.78]),
            palette=dict(background=(23,30,42),dark=(0,0,0),foreground=(250,250,250),accent=(242,155,90)),
            graph=lambda w,h,u,v:Image.new("RGB",(w,h),(23,30,42)),
            documents=None)
        self.evidence={"classification":"non_quantitative_schematic","no_foreign_numbers":True}

    def flush(self):
        self.raw.write_text(json.dumps(self.trk,ensure_ascii=False))
        self.voice=dict(source_sha256=self.hash,raw_asr_sha256=sha(self.raw))

    def adapter(self):
        with patch("replay_relation_containment.verified_definition",return_value=self.evidence):
            return ContainmentReplay(self.scene,self.cues,self.voice,self.hash,self.raw,Path("."))

    def test_uses_real_target_relative_markers_no_foreign_quantity(self):
        p=self.adapter().plan
        self.assertTrue(p["applied"],p)
        self.assertEqual([p[k] for k in ("first","denial_frame","subject_frame","subset_frame",
                                          "comparison_basis_frame","stop")],[180,204,279,300,423,486])
        self.assertIsNone(p["foreign_quantity"])
        self.assertFalse(p["promotion_allowed"])
        for row in self.cues+self.trk["segments"]:
            row["start"]+=2
            row["end"]+=2
            for word in row.get("words",[]):
                word["start"]+=2
                word["end"]+=2
        self.scene.plan["leave"]=[8,8]
        self.flush()
        q=self.adapter().plan
        self.assertEqual(q["subset_frame"],p["subset_frame"]+60)

    def test_does_not_infer_or_treat_a_question_as_a_relation(self):
        c=self.cues[2]
        for text in ("外国投资者持有的不是公众持有的一部分。","外国投资者持有的是公众持有的一部分吗？",
                     "外国投资者的份额是多少？","外国投资者占公众持有的四成。"):
            with self.subTest(text=text):
                c["text"]=text
                self.assertIn("no unambiguous",self.adapter().plan["reason"])

    def test_missing_anti_partition_missing_markers_or_unsupported_publisher_abstain(self):
        orig=copy.deepcopy(self.cues)
        self.cues[1]["text"]="这里是国内和国外各占多少。"
        self.assertFalse(self.adapter().plan["applied"])
        self.cues=orig
        self.trk["segments"][2]["words"][1]["probability"]=.49
        self.flush()
        self.assertIn("uncertain",self.adapter().plan["reason"])
        self.scene.facts["publisher"]="not the Treasury"
        self.assertIn("no existing verified Treasury",self.adapter().plan["reason"])

    def test_untrusted_raw_receipt_and_missing_documents_abstain(self):
        self.raw.write_bytes(self.raw.read_bytes()+b" ")
        self.assertIn("word track not bound",self.adapter().plan["reason"])
        self.flush()
        p=plan_containment(self.cues,self.voice,self.hash,self.raw,self.scene,None)
        self.assertFalse(p["applied"])
        self.assertIn("date-matched",p["reason"])

    def test_does_not_cover_preexisting_evidence_cards(self):
        self.scene.documents=SimpleNamespace(receipt=dict(groups=[dict(changes=[[11,11.2]],leave=[17,17.2])]))
        self.assertIn("would replace",self.adapter().plan["reason"])

    def test_direct_handoff_holds_hint_and_only_blends_into_exact_following_document(self):
        called=[]
        host=Image.new("RGB",(576,1024),(132,110,95))
        def entry(actual,t,*,entry_backdrop=None):
            self.assertIs(actual,host)
            self.assertIsNotNone(entry_backdrop)
            called.append(t)
            return entry_backdrop
        group=dict(members=[dict(cue=4,document_sha256=TIC,source_url=TIC_URL)],
                   changes=[[16.3,16.4]],leave=[17.7,17.9])
        self.scene.documents=SimpleNamespace(receipt=dict(groups=[group]),frame=entry)
        a=self.adapter()
        hint=a.frame(host,16.0)
        for f in (485,486,488,489,491):
            self.assertIsNone(ImageChops.difference(hint,a.frame(host,f/30)).getbbox())
        self.assertEqual(len(called),2)
        self.assertIsNone(a.frame(host,16.4))
        self.assertEqual(a.receipt()["document_crossfade_frames"],2)
        group["members"][0]["cue"]=5
        b=self.adapter()
        self.assertIsNone(b.handoff)
        self.assertIsNone(b.frame(host,16.2))

    def test_document_entry_backdrop_does_not_replace_live_inset(self):
        doc=object.__new__(Documents)
        doc.count=doc.host_frames=0
        doc.live=True
        doc.receipt={"context_px":[100,100,100,100]}
        proof=Image.new("RGB",(576,1024),(255,0,0))
        host=Image.new("RGB",proof.size,(0,255,0))
        previous=Image.new("RGB",proof.size,(0,0,255))
        doc.scenes=[(dict(changes=[[1,2]],leave=[3,4]),[proof])]
        self.assertEqual(doc.frame(host,1,entry_backdrop=previous).getpixel((0,0)),(0,0,255))
        f=doc.frame(host,1.5,entry_backdrop=previous)
        self.assertEqual(f.getpixel((0,0)),(127,0,127))
        self.assertEqual(f.getpixel((105,105)),(0,127,127))
        self.assertEqual(doc.frame(host,2,entry_backdrop=previous).getpixel((105,105)),(0,255,0))
        self.assertEqual(doc.host_frames,3)

    def test_preserves_header_and_ratio_strip_and_opens_at_support(self):
        app=self.adapter()
        host=Image.new("RGB",(576,1024),(132,110,95))
        self.assertIsNone(app.frame(host,5.99))
        old=app.frame(host,6)
        at=app.frame(host,9.9)
        same=app.frame(host,10.0)
        inserted=app.frame(host,10.3)
        self.assertIsNone(ImageChops.difference(at,same).getbbox())
        self.assertIsNotNone(ImageChops.difference(same,inserted).getbbox())
        self.assertIsNone(ImageChops.difference(old.crop((0,0,576,299)),inserted.crop((0,0,576,299))).getbbox())
        self.assertIsNone(app.frame(host,16.2))


if __name__=="__main__":
    unittest.main()
