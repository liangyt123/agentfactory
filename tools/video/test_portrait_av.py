from contextlib import closing
import sqlite3
import tempfile
import unittest
from pathlib import Path
from portrait_av import timeline
from template_direction import validate_notes


class Events(unittest.TestCase):
    def test_number_card_holds_until_visual_cut(self):
        from portrait_hf import active_number_card
        shot = dict(layout="dark", start=14567, end=17133,
                    cues=[[14567,15833,"中国企业500强"],[15833,17000,"世界品牌500强"]])
        for frame in range(437,514):
            self.assertTrue(active_number_card(shot, round(frame*1000/30)))
        self.assertFalse(active_number_card(shot,17133))
        self.assertFalse(active_number_card(dict(shot,return_to_host=17000),17000))
        shot["cues"].append([17000,17133,"下一个话题"])
        self.assertFalse(active_number_card(shot,17000))

    def test_sync_and_spacing(self):
        with tempfile.TemporaryDirectory() as folder:
            path=Path(folder)/"p.json"
            cfg=dict(profile=str(path),reference_sha256="ref")
            with closing(sqlite3.connect(path.with_suffix(".sqlite"))) as db,db:
                db.execute("create table av_events(pin,kind,delta_ms)")
                db.executemany("insert into av_events values(?,?,?)",
                    [("ref","cut",28),("ref","text_region",18),("other","text_region",-40)])
            shots=[dict(start=0,layout="host",cues=[[0,600,"1976年"],[600,1800,"11个裁缝"]]),
                   dict(start=1800,layout="circle",cues=[[1800,2500,"后来"]])]
            events=timeline(cfg,shots)
            self.assertEqual([x["at"] for x in events],[18,618,1828])
            self.assertEqual([x["effect"] for x in events],["tap",None,"swish"])
            with self.assertRaises(ValueError):
                timeline(dict(cfg,reference_sha256="unknown"),shots)

    def test_word_clock(self):
        from portrait_av import bind_anchors
        shots=[dict(cues=[[120,1600,"现在讲成本"]])]
        bind_anchors(shots,{"120":["成本",860]})
        self.assertEqual(shots[0]["word_anchors"]["120"],["成本",860])
        for invalid in ({"120":["成本",1600]},{"120":["品控",850]},{"0":["成本",850]}):
            with self.assertRaises(ValueError):
                bind_anchors(shots,invalid)

    def test_required_audio_evidence(self):
        with self.assertRaisesRegex(ValueError,"dimensions"):
            validate_notes({}, {}, ["sfx_density"])
