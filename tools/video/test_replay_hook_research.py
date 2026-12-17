import copy
import hashlib
from pathlib import Path
import sqlite3
from tempfile import TemporaryDirectory
import unittest
from types import SimpleNamespace

from replay_hook_research import HookResearch, cue_beats, trial_style
from replay_relation import CAPTION_TOP, caption, font
from template_emphasis_trial import MODE, OP, SCHEMA, TABLE, encoded, digest

DIGEST = hashlib.sha256(b"target audio").hexdigest()
CUE = {"start": 53.54, "end": 58.04, "text":"下次看到美债新高，先问谁在持有，再问借钱变贵了没有。"}
WORDS = [
    {"start": 55.52,"end":55.70,"text":"线","probability":.82},
    {"start": 55.70,"end":55.86,"text":"问","probability":.98},
    {"start": 56.66,"end":56.82,"text":"再","probability":.56},
    {"start": 56.82,"end":56.96,"text":"问","probability":.98},
]
RAW = {"source_sha256":DIGEST,"segments":[{"start":53.54,"end":58.04,"words":WORDS}]}


class CueBeatsTest(unittest.TestCase):
    def test_same_words_and_only_target_word_anchors(self):
        result=cue_beats([CUE],DIGEST,RAW,True)
        self.assertTrue(result["applied"])
        self.assertEqual("".join(piece["text"] for piece in result["sections"].values()),CUE["text"])
        self.assertEqual(result["sections"]["first"]["frames"],[1666,1700])
        self.assertEqual(result["sections"]["second"]["frames"],[1700,1742])

    def test_preserves_negation_and_unrelated_plain_statement(self):
        negative={"start":53.54,"end":58.04,"text":"所以债务变多，不能单独证明危机要来了。"}
        result=cue_beats([negative],DIGEST,RAW,True)
        self.assertFalse(result["applied"])
        self.assertEqual(result["reason"],"no_exact_paired_closing_questions")

    def test_no_acoustic_or_inconsistent_binding_ordinary(self):
        self.assertFalse(cue_beats([CUE],DIGEST,RAW,False)["applied"])
        self.assertFalse(cue_beats([CUE],"0"*64,RAW,True)["applied"])
        for i,field,val in [(2,"start",56.0),(2,"probability",.51),(3,"probability",.7)]:
            raw=copy.deepcopy(RAW)
            raw["segments"][0]["words"][i][field]=val
            self.assertFalse(cue_beats([CUE],DIGEST,raw,True)["applied"])

    def test_emphasis_replaces_normal_caption_not_an_extra_overlay(self):
        style=self.style()
        beats=cue_beats([CUE],DIGEST,RAW,True)
        with TemporaryDirectory() as d:
            db=Path(d)/"fixture.trial.sqlite"
            z=self.write_db(db,style)
            t=trial_style(db,z,"same_topic_trial:rabbit_debt:r1:holders",beats)
        r=SimpleNamespace(beats=beats,trial=t,beat_frames={},caption_cache={})
        def at(i):
            return HookResearch.caption(r,i=i,cue_index=0,fallback=CUE["text"],
                                        normal=caption,font=font,normal_top=CAPTION_TOP)
        prefix, top=at(1610)
        a,top1=at(1670)
        b,top2=at(1705)
        self.assertEqual(prefix.tobytes(),caption("下次看到美债新高，").tobytes())
        self.assertEqual((top,top1,top2),(CAPTION_TOP,0,0))
        self.assertNotEqual(a.tobytes(),b.tobytes())
        self.assertEqual(a.getpixel((40,834)),(136,88,99,255))
        self.assertEqual(b.getpixel((40,834)),(136,88,99,255))
        self.assertEqual(a.getpixel((534,760)),(25,74,94,255))
        self.assertEqual(r.beat_frames,{"prefix":1,"first":1,"second":1})
        r.trial=dict(accepted=False)
        r.beat_frames={}
        ordinary, top=at(1670)
        self.assertEqual(ordinary.tobytes(),caption(CUE["text"]).tobytes())
        self.assertEqual(top,CAPTION_TOP)
        self.assertEqual(r.beat_frames,{})

    def test_missing_wrong_mode_revision_topic_and_damaged_db_fall_back(self):
        beats=cue_beats([CUE],DIGEST,RAW,True)
        with TemporaryDirectory() as d:
            db=Path(d)/"fixture.trial.sqlite"
            z=self.write_db(db,self.style())
            scope="same_topic_trial:rabbit_debt:r1:holders"
            for loc,hash_,sel in [(None,None,None),(db,z,"release:rabbit_debt:r1:holders"),
                                  (db,z,"same_topic_trial:rabbit_debt:r2:holders"),
                                  (db,z,"same_topic_trial:rabbit_debt:r1:other_topic"),
                                  (db,"0"*64,scope)]:
                self.assertFalse(trial_style(loc,hash_,sel,beats)["accepted"])
            self.assertFalse(trial_style(db,z,scope,dict(applied=False))["accepted"])

    @staticmethod
    def style():
        return dict(op=OP,keep_live_speaker=True,align_to_target_cues=True,
                    normal_caption_visibility="suppress_while_active",shared_backing=True,beat_count=2,
                    rails=[dict(box=[.0,.81,.52,.03],composite_rgb="#885863"),
                           dict(box=[.37,.727,.594,.081],composite_rgb="#194a5e")],
                    glyph_composite_rgb="#bf5342", anchor_y=.785,
                    cadence=dict(enter_seconds=.47,first_beat_seconds=1.53,
                                 exchange_seconds=.43,second_beat_seconds=.83),fade_default_opacity=.6)

    @staticmethod
    def write_db(path, style):
        evidence={k+"_sha256":DIGEST for k in ("source","explanation","holdout","holdout_freeze","census",
                                              "positive_replay","negative_replay")}
        evidence.update(geometry_samples=5,heldout_replicated=False,causation_established=False,
                        caveats=["Synthetic renderer unit fixture, not promoted evidence."])
        payload=dict(schema=SCHEMA,status="trial_only",template_id="rabbit_debt",revision="r1",topic="holders",
                     allowance=dict(mode=MODE,source_observed_intent="subject_then_predicate",
                                    permitted_target_intents=["subject_then_predicate","linked_questions"],
                                    same_topic_only=True,promotion_allowed=False),
                     action=style,evidence=evidence)
        with sqlite3.connect(path) as c:
            t=encoded(payload)
            c.execute(f"CREATE TABLE {TABLE}(template_id TEXT, revision TEXT, op TEXT,payload TEXT,sha256 TEXT)")
            c.execute(f"INSERT INTO {TABLE} VALUES(?,?,?,?,?)",("rabbit_debt","r1",OP,t,digest(t)))
        return hashlib.sha256(path.read_bytes()).hexdigest()


if __name__=="__main__":
    unittest.main()
