import unittest
from unittest.mock import patch, Mock
import numpy as np
import semantic
import review


class Semantics(unittest.TestCase):
    def test_word_locks(self):
        s = "高端产能全部用去造AI芯片了而且国产替代还在继续"
        cues = semantic.clauses(s, [(5*i, 5*i+5) for i in range(len(s))],
                                5*len(s), ["国产替代"])
        self.assertEqual("".join(row[2] for row in cues), s)
        for term in ("AI芯片", "国产替代"):
            self.assertTrue(any(term in row[2] for row in cues))

    def test_context(self):
        enc = Mock()
        enc.vectors.return_value = np.array([[0, 1], [1, 0], [1, 0]])
        def fix(s, conf, pair=("代替", "替代")):
            return semantic.context_terms(s, [conf]*len(s),
                                          [(*pair, "国产", .8)], enc)[0]
        self.assertEqual(fix("国产代替", .3), "国产替代")
        self.assertEqual(fix("人工代替", .3), "人工代替")
        self.assertEqual(fix("国产代替", .9), "国产代替")
        with self.assertRaises(ValueError):
            fix("国产一元", .3, ("一元", "二元"))
        enc.vectors.return_value = np.array([[1, 0], [0, 1], [1, 0]])
        self.assertEqual(fix("国产代替", .3), "国产代替")

    def test_recheck(self):
        font = Mock()
        font.getlength.side_effect = lambda s: 36 * len(s)
        text = "示例"*9
        cap = ["caption", [0, text], {}]
        self.assertEqual(review.examine(([cap, ["text", [0, text], {}]], None), font),
                         ["duplicate", "small_type"])
        cap[2]["wrap"] = 9
        self.assertEqual(review.examine(([cap], None), font), [])

    @patch.object(review.cv, "VideoCapture")
    def test_mix(self, capture):
        img = np.zeros((960, 540, 3), np.uint8)
        img[500:, :, 2] = 210
        capture.return_value.read.return_value = True, img
        capture.return_value.grab.return_value = False
        ops = [["paste", [], {}], ["mix", ["a", "b", 1], {}]]
        p = {"frames": [(ops, None)], "preferences": {"theme": "red"}}
        def failures():
            return review.inspect_video("preview", p, {"cuts": []})["failures"]
        self.assertEqual(failures(), [])
        img[:] = img[:, :, ::-1].copy()
        self.assertEqual(failures(), [(0, "theme")])


class ProtectedPhrases(unittest.TestCase):
    def test_domain_terms_remain_intact(self):
        from pathlib import Path
        import json
        terms = json.loads(Path(__file__).with_name("narrative.yaml").read_text())["protected_phrases"]
        text = "智能吊挂系统载着半成品衣片有序流转"
        cues = semantic.clauses(text, [(5*i, 5*i+5) for i in range(len(text))],
                                5*len(text),terms)
        self.assertEqual("".join(c[2] for c in cues),text)
        self.assertTrue(any("半成品衣片" in c[2] for c in cues))
