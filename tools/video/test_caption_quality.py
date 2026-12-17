import ctypes.util
import unittest

from caption_quality import assessment, contextual_terms, DUAL_ASR, preview_allowed


def sample():
    return [
        dict(text="40万亿美元的美债等于金融危机要来了吗？",
             asr_readings=["40万亿美元的美债等于金融位积要来了吗?", "40万亿美元的美债等于金融危机要来了吗？"]),
        dict(text="所以债务变多，不能单独证明慰机要来了。",
             asr_readings=["所以债务变多不能单独证明位积要来了。", "所以债务变多，不能单独证明慰机要来了。"]),
    ]


class QualityGate(unittest.TestCase):
    def test_raw_asr_requires_explicit_preview(self):
        with self.assertRaisesRegex(ValueError,"not verified"):
            preview_allowed({"schema":DUAL_ASR},False)
        preview_allowed({"schema":DUAL_ASR},True)
        self.assertFalse(assessment({"schema":DUAL_ASR},sample())["publishable"])

    @unittest.skipUnless(ctypes.util.find_library("icui18n"),"ICU unavailable")
    def test_finance_crisis_context_preserves_negation(self):
        seq=sample()
        contextual_terms(seq)
        self.assertEqual(seq[1]["display_text"],"所以债务变多，不能单独证明危机要来了。")
        self.assertIn("慰机",seq[1]["text"])
        self.assertFalse(assessment({"schema":DUAL_ASR},seq)["publishable"])

    @unittest.skipUnless(ctypes.util.find_library("icui18n"),"ICU unavailable")
    def test_unknown_context_or_disagreement_cannot_replace(self):
        base=sample()
        seq=base[1:]
        contextual_terms(seq)
        self.assertNotIn("display_text",seq[0])
        seq=sample()
        seq[1]["asr_readings"][0]="所以债务变多不能单独证明套利要来了。"
        contextual_terms(seq)
        self.assertNotIn("display_text",seq[1])
