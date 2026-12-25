from contextlib import closing
import sqlite3
import tempfile
import unittest
from pathlib import Path
from portrait_budget import schedule,metric,clock
from portrait_av import timeline,bind_anchors


class Budget(unittest.TestCase):
    def test_long_cue_split_without_double_audio(self):
        with tempfile.TemporaryDirectory() as tmp:
            cue=[0,18000,"行业制造成本"]
            cfg=dict(captions=[cue],topics={"line":["制造"]},reference_sha256="x",
                     profile=str(Path(tmp)/"test.json"))
            profile=dict(pin="x",layouts={"split":dict(pct=100,median_ms=1500)})
            result=schedule(cfg,profile,{"split":[]},[(0,18000,[cue])],18000)
            rows=result["rows"]
            self.assertTrue(clock(rows,[cue]))
            self.assertEqual(rows[-1]["end"],18000)
            self.assertTrue(all(a["end"]==b["start"] for a,b in zip(rows,rows[1:])))
            self.assertGreater(len(rows),8)
            self.assertEqual(result["selected"]["issues"],[])
            bind_anchors(rows,{"0":["成本",16200]})
            with closing(sqlite3.connect(Path(tmp)/"test.sqlite")) as db,db:
                self.assertEqual(db.execute("select count(*) from visual_budget").fetchone()[0],1)
                db.execute("create table av_events(pin,kind,delta_ms)")
                db.executemany("insert into av_events values(?,?,?)",[("x","cut",15),("x","text_region",18)])
            events=timeline(cfg,rows)
            self.assertEqual([e["at"] for e in events],[16218])
            rows[1]["cues"]=[]
            self.assertFalse(clock(rows,[cue]))

    def test_single_long_hold_fails(self):
        stat=metric([dict(start=0,end=6000,layout="split")],
                    dict(layouts=dict(split=dict(median_ms=1600,pct=100))),6000)
        self.assertIn("slow_split",stat["issues"])

    def test_short_trial(self):
        self.assertIsNone(schedule({},dict(layouts={}),{},[],500))
