import os
import sqlite3
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from media_plan import compose_media, media_distribution, media_profile, allocate_media


class MediaPlan(unittest.TestCase):
    def setUp(self):
        self.caps = [(0, 60, "订单进入"), (60, 120, "面料供应"), (120, 180, "生产线"), (180, 240, "订单进入")]
        self.assets = [("a.png", "one", "订单进入", "original"), ("b.png", "two", "面料供应", "original")]
        self.portrait = dict(box=[0, 200, 400])
        self.routes = [("订单进入","面料供应","a.png","接单","订单"),
                       ("面料供应","生产线","b.png","备料","供货")]
        self.profile = dict(media_floor=.24,visual_floor=.38,quarter_floor=.28)

    def plan(self, scenes=(), cuts=()):
        return compose_media(scenes, self.caps, self.routes, self.assets, self.portrait, cuts)

    def test_scoped(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp)/"media.sqlite"
            with sqlite3.connect(path) as db:
                db.executescript(Path(__file__).with_name("media_routes.sql").read_text())
                db.execute("INSERT INTO media_profiles VALUES('one','ref',.24,.38,.28)")
                db.execute("INSERT INTO media_routes VALUES('one','a','text','next','a.png','title','note')")
            with patch.dict(os.environ, AF_VIDEO_CATALOG=str(path)):
                self.assertEqual(media_profile(dict(rule="two",source="a")), (None, []))
                self.assertEqual(media_profile(dict(rule="one",source="b"))[1], [])
                self.assertEqual(len(media_profile(dict(rule="one",source="a"))[1]), 1)

    def test_panel_and_metric(self):
        a,b = self.plan([dict(role="metric",start=12,end=58,text="5%")])
        self.assertTrue(a["carry_out"] and b["carry_in"])
        self.assertEqual(a["timed_metrics"], [(12,58,"5%")])
        with self.assertRaises(ValueError):
            self.plan([dict(role="sequence",start=12,end=90,text="关键流程")])
        with self.assertRaises(ValueError):
            self.plan(cuts=[(36,48)])

    def test_no_repeated_asset_or_ambiguous_match(self):
        self.caps.append((240,300,"面料供应"))
        with self.assertRaises(ValueError):
            self.plan()
        self.caps.pop()
        self.assets[1] = ("b.png","one","面料供应","other")
        with self.assertRaises(ValueError):
            self.plan()

    def test_retained_quarters_and_plain_labels(self):
        img = ([("paste",[],{}),("cover",[2],{}),("clone",[],{})],4)
        label = ([("slide",[],{})],3)
        rows = [img,label]*8
        self.assertEqual(media_distribution(rows,[(0,4)],self.profile)["frames"],12)
        with self.assertRaisesRegex(ValueError,"weak quarters"):
            media_distribution([img]*12+[label]*4,[],self.profile)
        with self.assertRaises(ValueError):
            media_distribution([label]*16,[],self.profile)

    def test_allocate_distinct(self):
        plan = allocate_media([], self.caps, self.assets, self.portrait, [])
        self.assertEqual([s["asset"] for s in plan],["a.png","b.png"])
        self.assertTrue(plan[0]["carry_out"])

    def test_long_chapter_with_no_media(self):
        from media_plan import chapter_coverage
        frames = [([("slide", [], {})], 0)] * 1100
        with self.assertRaisesRegex(ValueError, "unillustrated"):
            chapter_coverage([], frames, [])
        self.assertEqual(chapter_coverage([], frames, [(100,400)])[0]["longest_host"],800)
