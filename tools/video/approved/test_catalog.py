import unittest
from auto import correct, asset_match, plan, draw


class CatalogTests(unittest.TestCase):
    def test_context_confidence_and_alignment(self):
        terms = [("经员代工", "晶圆代工", "芯片|半导体")]
        text = "芯片经员代工增长20%"
        low = [0.4] * len(text)
        result, log = correct(text, low, terms)
        self.assertEqual(result, "芯片晶圆代工增长20%")
        self.assertEqual(log[0]["offset"], 2)
        self.assertEqual(correct(text, [1] * len(text), terms), (text, []))
        self.assertEqual(correct("经员代工", low, terms), ("经员代工", []))
        with self.assertRaises(ValueError):
            correct(text, low, [("20", "25", "芯片")])
        with self.assertRaises(ValueError):
            correct(text, low, [("经员", "晶圆厂", "芯片")])

    def test_unrelated_assets_and_exact_phrase(self):
        items = [
            ("a.jpg", "a", "服务器|机柜", "author"),
            ("b.jpg", "b", "服务器集群", "author"),
        ]
        self.assertEqual(asset_match("服务器集群", items), ("服务器集群", "b.jpg"))
        self.assertEqual(asset_match("企业订单", items), (None, None))
        rule = dict(median_shot_frames=60, sustained_cadence={"p75_frames": 150})
        caps = [[0, 80, "开场词"], [90, 130, "真实完整词组"], [170, 240, "不该突出"]]
        scenes = plan(caps, rule, vocabulary=["完整词组"])
        self.assertEqual([s["text"] for s in scenes], ["开场词", "完整词组"])
        self.assertEqual(
            len(plan(caps, rule, uncertain=[(110, "整")], vocabulary=["完整词组"])), 1
        )

    def test_image_buffers(self):
        ops, dst = draw(
            12,
            "字幕",
            dict(
                role="illustration",
                start=0,
                end=90,
                text="服务器",
                image=2,
                box=[0, 0, 450],
            ),
            "#ffffff",
            4,
        )
        self.assertEqual(dst, 8)
        self.assertEqual(ops[-1][0], "caption")
        self.assertEqual(ops[-1][1][0], dst)


if __name__ == "__main__":
    unittest.main()
