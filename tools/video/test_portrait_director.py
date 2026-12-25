import tempfile
import unittest
import wave
from pathlib import Path
from unittest.mock import patch
from portrait_director import (AXES,assess_asset,brief,choose_mix,curve_distance,
                               verify_director,checksum)


class Director(unittest.TestCase):
    def test_rejected_ticket_is_not_pending(self):
        from portrait_diagnostics import motion_gaps
        rows=motion_gaps([dict(action="motion_rejected",start=0,end=1200,tag="chip",ticket="old"),
                          dict(action="source_motion",start=0,end=1200,tags=["chip"])])
        self.assertEqual(rows[0]["attempts"][0]["events"],{"host_rejected":1})

    def test_private_speech_never_becomes_a_public_keyword(self):
        from portrait_director import shot_topics,shot_query
        from free_motion import terms
        from portrait_input import controls
        cues=[[0,900,"闪迪股价私有句"],[900,1800,"闪存私有句"]]
        result=controls(dict(style=dict(accent="#EECC55"),cues={
            "0":dict(topic="storage",layout="host",query="stock ticker"),
            "900":dict(topic="storage",layout="host",query="flash chip")}),
            cues,dict(layouts={"host":{}}))
        spec=result["public_queries"]["storage"]
        first,second=[shot_query(spec,[c],shot_topics([c]),[]) for c in cues]
        self.assertEqual(first["query"],"stock ticker")
        self.assertEqual(second["query"],"flash chip")
        self.assertNotIn("stock ticker",terms(second))
        self.assertNotIn("私有句",str(terms(first)))
        self.assertNotEqual(first["scope"],second["scope"])
        self.assertIsNone(shot_query(spec,[[2000,2900,"别的句子"]],[],[]))
        self.assertNotEqual(shot_query(spec,cues,[],[],window=[0,900])["scope"],
                            shot_query(spec,cues,[],[],window=[900,1800])["scope"])

    @patch("portrait_director.fingerprints",return_value=[0])
    def test_subject_detail_preserves_action_and_source_checks(self,_):
        item=dict(source="a",sha256="1")
        cfg=dict(visual_evidence={"1":dict(subject="needle",observed="needle moves",actions=["sewing"])})
        prior=dict(source="a",subjects=["sewing"],depicted=["wheel"],hashes=[65535])
        result=assess_asset(item,["transport"],[prior,prior],cfg)
        self.assertEqual(set(result["reasons"]),{"source_reuse","action_mismatch"})
        prior["depicted"]=["needle"]
        self.assertIn("subject_run",assess_asset(item,["sewing"],[prior,prior],cfg)["reasons"])

    @patch("portrait_director.fingerprints",return_value=[1234,1235])
    def test_action_and_reuse(self,_):
        item=dict(source="a",sha256="1",title="sewing machine",tags=["AI"])
        needs=brief([[0,500,"品牌如何靠AI转型"]],{})
        mark=assess_asset(item,needs,[],{})
        self.assertIn("action_mismatch",mark["reasons"])
        mark=assess_asset(dict(item,sha256="2"),["sewing"],[mark,mark],{})
        self.assertEqual(set(mark["reasons"]),{"source_reuse","similar_framing","subject_run"})
        truck=dict(item,title="autonomous mobile robot")
        self.assertFalse(assess_asset(truck,["transport"],[],{})["reasons"])
        self.assertIn("action_mismatch",assess_asset(truck,["scheduling"],[],{})["reasons"])

    def test_review(self):
        plan=dict(shots=[dict(start=0,end=500,example=dict(start=500,end=900))])
        axes={k:dict(shot=0,ms=120,reference_ms=600,ok=True,observed=k+" reference comparison") for k in AXES}
        with self.assertRaises(ValueError):
            verify_director(plan,dict(director_axes=axes))
        answer=dict(director_shots=[dict(shot=0,ms=100,claim="衣片连续流转",visible="衣片保持静止",
                    reason="未展示输送动作",ok=False,fix="补充吊挂输送实拍")],director_axes=axes)
        self.assertEqual(verify_director(plan,answer)[0]["axis"],"visual_semantics")
        del axes["music_curve"]
        with self.assertRaises(ValueError):
            verify_director(plan,answer)

    def test_music(self):
        data=dict(curve=[dict(rms_db=-20,bass_share=.2,periodicity=.25)])
        self.assertEqual(curve_distance(data,data),0)
        with tempfile.TemporaryDirectory() as folder:
            base=Path(folder)/"base.wav"
            other=Path(folder)/"other.wav"
            for p in (base,other):
                with wave.open(str(p),"wb") as w:
                    w.setparams((1,2,48000,0,"NONE","NONE"))
                    w.writeframes(bytes(48000))
            # Different container bytes, same silent clock.
            with other.open("ab") as f:
                f.write(b"JUNK"+bytes(4))
            row=dict(source="fixture",path=str(other),sha256=checksum(other),base_sha256=checksum(base),
                     mood="urgent",rights="owned")
            cfg=dict(audio=str(base),music_intent="urgent",aligned_mixes=[row])
            self.assertIsNone(choose_mix(cfg,data))
            with patch("wave.Wave_read.readframes",side_effect=[b"alternate",b"base"]):
                self.assertEqual(choose_mix(cfg,data),row)
            self.assertIsNone(choose_mix(cfg,data,row["sha256"]))
            row["rights"]="unknown"
            self.assertIsNone(choose_mix(cfg,data))
