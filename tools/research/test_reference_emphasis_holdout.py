import json
from pathlib import Path
import tempfile
import unittest

import numpy as np

from reference_emphasis_holdout import BOUNDARY, assess, conclude, digest, freeze


def visual_fixture(second=False, rails=True):
    """Synthetic mask and rail geometry only; not evidence of an actual style."""
    im=np.full((568,320,3),38,np.uint8)
    if rails:
        im[410:442,153:]=(41,77,120)
        im[428:460,:167]=159
        for left in (154,169,186) if second else (58,72,87,101,115,126):
            im[434:444,left:left+5]=(197,81,47)
    else:
        for left in (60,71,85,95,110):
            im[436:443,left:left+4]=228
    return im


class HoldoutTests(unittest.TestCase):
    def test_same_context_with_visual_change_is_distinct_from_one_static_wordmark(self):
        x,y=visual_fixture(),visual_fixture(second=True)
        pictures=[(1850,x),(1853,x),(1856,x),(1871,y),(1874,y),(1877,y)]
        self.assertEqual(assess(pictures)["status"],"two_glyph_states_on_shared_rails")
        self.assertEqual(assess([(1850,x),(1871,x)])["status"],"unknown")
        blank=visual_fixture(rails=False)
        self.assertEqual(assess([(1850,blank),(1856,blank),(1862,blank)])["status"],
                         "observed_without_two_beat_rails")

    def test_frozen_selection_separates_opportunities_controls_and_training(self):
        source="a"*64
        text=json.dumps(dict(source_sha256=source,segments=[
            dict(start=59.3,end=60.1,text="答案是但不能混入训练"),
            dict(start=65,end=67,text="答案是声音文本"),
            dict(start=74,end=74.5,text="你猜到了"),
            dict(start=87,end=89,text="说白了"),
            dict(start=103,end=104,text="我们再看另一个"),
        ]),ensure_ascii=False).encode()
        report=json.dumps(dict(status="frozen_hypotheses_only",source_sha256=source,asr_sha256=digest(text),
            decode=dict(frames=1800,time_base="1/15360"),rules=[
                dict(id="06",frames=[1500,1700],counterexample="f280–334",label="说明",
                     hypothesis="候选，不证明语用因果。",pending="验证")]),ensure_ascii=False).encode()
        with tempfile.TemporaryDirectory() as d:
            d=Path(d)
            a,b=d/"report.json",d/"speech.json"
            a.write_bytes(report); b.write_bytes(text)
            frozen=freeze(a,b,digest(report),source)
            train,hold=frozen["windows"][:2],frozen["windows"][2:]
            self.assertTrue(all(r["end"]<=BOUNDARY for r in train))
            self.assertTrue(all(r["start"]>BOUNDARY for r in hold))
            self.assertTrue(all(r["cue"]!=0 for r in hold))
            self.assertFalse(frozen["promotion_allowed"])
            with self.assertRaisesRegex(ValueError,"exact frozen explanation"):
                freeze(a,b,"f"*64,source)
            b.write_bytes(text+b"\n")
            with self.assertRaisesRegex(ValueError,"source or speech"):
                freeze(a,b,digest(report),source)

    def test_zero_positive_or_failed_calibration_never_promotes(self):
        def outcome(role, f, status):
            return dict(window=f,role=role,status=status)
        a=outcome("training_positive","first_minute_emphasis","two_glyph_states_on_shared_rails")
        b=outcome("training_negative","first_minute_plain_same_meaning","observed_without_two_beat_rails")
        c=outcome("answer_opportunity","answer_1","observed_without_two_beat_rails")
        d=outcome("recap_control","control_1","observed_without_two_beat_rails")
        r=conclude([a,b,c,d])
        self.assertEqual(r["status"],"underpowered_no_heldout_reveal_positive")
        self.assertFalse(r["promotion_allowed"])
        self.assertFalse(r["causation_established"])
        r=conclude([dict(a,status="unknown"),b,dict(c,status=a["status"]),d])
        self.assertEqual(r["status"],"detector_unqualified_abstained")

if __name__=="__main__":
    unittest.main()
