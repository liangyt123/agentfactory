import unittest

from observe_dual_asr import reconcile
from replay_relation_contract import amount_is_corroborated


class DualObservationTests(unittest.TestCase):
    def setup_inputs(self, first, second):
        src = "a" * 64
        primary = dict(source_sha256=src, segments=[dict(start=1, end=2, text=first)])
        alternate = dict(source_sha256=src, segments=[dict(start=1, end=2, text=second, whisper=first)])
        return primary, alternate, src

    def test_different_units_and_exact_digits(self):
        args = self.setup_inputs("其中月32.4万亿油公中持有。", "其中约32.4万溢由宫中持有。")
        result, audit = reconcile(*args)
        self.assertEqual(result[0]["text"], "其中月32.4万亿，油公中持有。")
        self.assertEqual(audit[0]["numerals_present_in_both"], ["32.4"])
        self.assertEqual(audit[0]["caption_status"], "unverified")

    def test_disagreement_cannot_supply_amount(self):
        args = self.setup_inputs("这是32.4万亿美元。", "这是23.4万亿美元。")
        result, audit = reconcile(*args)
        v = dict(schema="agentfactory.dual-asr-observed-narration/v1", utterances=result,
                 numeric_consensus=[audit[0]["numerals_present_in_both"]])
        self.assertFalse(amount_is_corroborated(v, 0, "23.4"))
        self.assertFalse(amount_is_corroborated(v, 0, "32.4"))

    def test_signed_alternate_does_not_corroborate_positive(self):
        args = self.setup_inputs("32.4万亿美元。", "负32.4万亿美元。")
        _, audit = reconcile(*args)
        self.assertEqual(audit[0]["numerals_present_in_both"], [])

    def test_alignment_must_match(self):
        p,a,src=self.setup_inputs("已有证据", "新观察")
        a["segments"][0]["start"] = 1.1
        with self.assertRaisesRegex(ValueError, "boundaries disagree"):
            reconcile(p,a,src)
