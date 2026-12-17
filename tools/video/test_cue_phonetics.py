import ctypes.util
import unittest

from select_document_evidence import select


@unittest.skipUnless(ctypes.util.find_library("icui18n"), "ICU no Mandarin transliterator")
class PhoneticSelectorTest(unittest.TestCase):
    def setUp(self):
        self.catalog={"auction":{"concept_groups":[["新发国债"],["收益率"]],
            "url":"https://example.com/source","sha256":"0"*64,"label":"拍卖",
            "display_fields":["收益率"]}}

    def test_two_decoder_topic_keys_without_editing_caption(self):
        cue=dict(text="信法国债，要求多高收益率。",asr_readings=[
            "信法国债，收益率。","信法国，债的受益率。"])
        copies=dict(cue)
        result=select([cue],self.catalog)
        self.assertEqual(cue,copies)
        self.assertEqual(result[0]["match_mode"],"dual_audio_phonetic")

    def test_one_decoder_is_insufficient(self):
        cue=dict(text="信法国债，收益率。",asr_readings=[
            "信法国债，收益率。","这个数字是什么意思？"])
        self.assertEqual(select([cue],self.catalog),[])

    def test_requires_separate_concepts(self):
        cue=dict(text="信法国债。",asr_readings=["信法国债。","信法国债。"])
        self.assertEqual(select([cue],self.catalog),[])
