"""Geometry and admission controls, not target acceptance."""
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import numpy as np

from learn_replay_additive import HEIGHT, WIDTH, detect, fit, speech_signal, observe_speech, classify, inventory


def test_frames():
    data=np.full((36,HEIGHT,WIDTH,3),201,np.uint8)
    data[...,0]=219
    data[...,1]=216
    data[:,12:63,9:57]=[61,83,109]  # unchanged earlier visual; not a new blank target
    data[17:,72:156,54:]=[22,36,57]
    data[17:,78:150:5,65:100]=[215,216,207]
    return data


def evidence(block, role="document_added_to_existing_visual", fold=0, rect=None):
    return dict(block=block, fold=fold, role=role, pixel_box=rect or [54,72,108,156],
                old_anchor_extent=[9,12,57,63],old_persists=.92,
                stable_composite_seconds_lower_bound=.8333)


class AdditiveTests(unittest.TestCase):
    def test_stable_document_area_and_prior_visual_detected(self):
        f=test_frames()
        r,error=detect(f,17)
        self.assertIsNone(error)
        self.assertEqual(r["pixel_box"],[54,72,108,156])
        self.assertGreater(r["old_persists"],.91)
        self.assertNotIn("raw_image",r)
        self.assertTrue(inventory(f)[0])

    def test_no_earlier_anchor_rejects_visual_entry(self):
        f=test_frames()
        f[:,:64]=f[0,0,0]
        r,error=detect(f,17)
        self.assertIsNone(r)
        self.assertEqual(error,"no_retained_old_visual")

    def test_replacement_and_motion_are_not_addition(self):
        f=test_frames()
        f[:17,72:156,54:]=17
        r,error=detect(f,17)
        self.assertIsNone(r)
        self.assertEqual(error,"replacement_not_addition")
        f=test_frames()
        f[23:,72:156,54:]=f[0,0,0]
        self.assertIsNone(detect(f,17)[0])

    def test_same_episode_or_flags_cannot_be_counted_as_document_repetition(self):
        rows=[evidence(3),evidence(3),evidence(5,"new_region_not_corroborated_as_document")]
        r,failed=fit(rows,"a"*64,"b"*64)
        self.assertIsNone(r)
        self.assertEqual(failed["distinct_document_training_blocks"],1)
        self.assertEqual(failed["training_unconfirmed_visual_additions"],1)

    def test_geometry_must_recur_with_non_document_contrast(self):
        non_doc=evidence(5,"new_region_not_corroborated_as_document")
        self.assertIsNone(fit([evidence(3),evidence(4)],"a"*64,"b"*64)[0])
        self.assertIsNone(fit([evidence(3),evidence(4,rect=[0,0,55,70]),non_doc],"a"*64,"b"*64)[0])
        seed=[evidence(3),evidence(4),non_doc]
        baseline=fit(seed,"a"*64,"b"*64)[0]
        self.assertEqual(baseline,fit(seed+[evidence(20,fold=1)],"a"*64,"b"*64)[0])
        self.assertEqual(baseline["status"],"candidate")
        self.assertEqual(baseline["action"]["op"],"evidence_additive_overlay")

    def test_images_cannot_establish_a_document_just_from_spoken_vocabulary(self):
        event=dict(sample=96,block=0)
        cues=[dict(start=15.4,end=17.2,text="他发表了一篇文章")]
        self.assertTrue(speech_signal(cues,event))
        with patch("learn_replay_additive.document_signal",return_value=dict(candidate_document=False)):
            got=classify("ignored",event,cues,"program")
        self.assertEqual(got["role"],"new_region_not_corroborated_as_document")
        self.assertFalse(speech_signal([dict(**{**cues[0],"text":"这里不看文章"})], event))
        self.assertFalse(speech_signal([dict(start=15,end=31,text="报告")],event))

    def test_speech_requires_source_binding(self):
        with tempfile.TemporaryDirectory() as tmp:
            path=Path(tmp)/"bad.json"
            path.write_text('{"source_sha256":"x","segments":[]}')
            with self.assertRaisesRegex(ValueError,"same source_sha256"):
                observe_speech(path,"a"*64)


if __name__=="__main__":
    unittest.main()
