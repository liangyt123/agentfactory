import unittest
from manuscript import align, apply


def words(s):
    return [
        dict(start=i * 0.2, end=(i + 1) * 0.2, text=c, confidence=0.75)
        for i, c in enumerate(s)
    ]


class ManuscriptTest(unittest.TestCase):
    def test_swap_and_clocks(self):
        src = words("推动国产代替在经员代工领域发展")
        d = align(src, "推动国产替代，在晶圆代工领域发展。")
        self.assertEqual([x["script"] for x in d["differences"]], ["替代", "晶圆"])
        edited = apply(src, d, [dict(id=i, action="use_script") for i in range(2)])
        self.assertEqual(
            "".join(x["text"] for x in edited), "推动国产替代在晶圆代工领域发展"
        )
        self.assertEqual([x["start"] for x in src], [x["start"] for x in edited])

    def test_no_invention(self):
        src = words("今天来聊芯片产业")
        d = align(src, "今天来聊芯片产业和市场")
        self.assertEqual(d["differences"][0]["allowed"], ["keep"])
        with self.assertRaises(ValueError):
            apply(src, d, [dict(id=0, action="use_script")])
        self.assertEqual(align(src, "今天，来聊芯片产业。")["differences"], [])
        with self.assertRaises(ValueError):
            align(src, "全文无关的故事")

    def test_quantity(self):
        for old, new in [
            ("20%", "21%"),
            ("12GB", "12TB"),
            ("20%", "20"),
            ("100元", "100万"),
            ("3月", "3年"),
        ]:
            packet = align(
                words("目前市场数字为" + old + "左右"), "目前市场数字为" + new + "左右"
            )
            self.assertTrue(any(not d["allowed"] for d in packet["differences"]))

    def test_keep_live_words(self):
        src = words("这次我觉得趋势很明确")
        d = align(src, "这次我们觉得趋势很明确")
        self.assertEqual(apply(src, d, [dict(id=0, action="keep")]), src)
