import hashlib
import json
import sqlite3
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from motion_source import MotionLibrary, host_call, download, entry, credits, search, LICENSES, discover
from release_verified import checksum


class MotionTests(unittest.TestCase):
    def test_gap_log_distinguishes_download_motion_and_license(self):
        from portrait_diagnostics import motion_gaps
        rows=motion_gaps([dict(action="motion_unavailable",tag="a",start=0,end=800,
            log=[["search","q",0],["search","r","busy"],["not_cleared","x","license"],
                 ["no_moving_window","clip"],["download_failed","other","TimeoutError"],
                 ["excluded_source","old"]]),
            dict(action="source_motion",start=0,end=800,tags=["a"]),
            dict(action="source_motion",start=800,end=1600,tags=["a"])])
        self.assertEqual(rows[0]["attempts"][0]["events"],dict(empty=1,search_failed=1,
                         clearance_license=1,no_moving_window=1,download_failed=1,excluded_source=1))
        self.assertFalse(rows[1]["attempts"])
    def setUp(self):
        tmp=tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root=Path(tmp.name)
        self.path=self.root/"c.mp4"
        self.path.write_bytes(b"clip")
        self.info=dict(mime="video/webm",url="https://upload.wikimedia.org/wikipedia/commons/f.webm",
                       descriptionurl="https://commons.wikimedia.org/wiki/File:f.webm",
                       sha1=hashlib.sha1(b"clip").hexdigest(),size=4,
                       extmetadata={k:dict(value=v) for k,v in dict(
                           Artist="<b>A</b>",Restrictions="",LicenseShortName="CC BY 4.0",
                           LicenseUrl=LICENSES["CC BY 4.0"]).items()})
        self.page=dict(title="File:f.webm",imageinfo=[self.info])
        self.cfg=dict(database=str(self.root/"library.db"),owner="u",cache=str(self.root),
                      queries=dict(move=dict(query="transport",durations=[3500])))
        self.args=dict(tag="move",duration_ms=3500)
        self.c=dict(entry(self.page),id="id",path=str(self.path),sha256=checksum(self.path),
                    start_ms=0,usage="industry_example",changes="trim")
        mock=patch("motion_source.discover",return_value=dict(candidates=[self.c],log=[]))
        self.mock=mock.start()
        self.addCleanup(mock.stop)

    def test_inventory_includes_unreviewed_data_without_granting_rights(self):
        self.info["extmetadata"].pop("LicenseShortName")
        rows=[]
        payload=json.dumps({"query":{"pages":{"1":self.page}}}).encode()
        with patch("motion_source.fetch",return_value=payload):
            self.assertEqual(list(search(dict(query="chip"),[],inventory=rows)),[])
            self.assertEqual(list(search(dict(query="chip"),[])),[])
        self.assertEqual(rows[0]["url"],self.info["url"])
        self.assertFalse(rows[0]["release"])

    def test_license(self):
        self.assertEqual(entry(self.page)["author"],"A")
        for field,value in (("LicenseShortName","CC BY-ND 4.0"),("LicenseUrl","unrelated"),
                            ("Restrictions","personality"),("Artist","")):
            with patch.dict(self.info["extmetadata"],{field:dict(value=value)}):
                self.assertIsNone(entry(self.page))
        with patch.dict(self.info,url="https://upload.wikimedia.org.example/test.webm"):
            self.assertIsNone(entry(self.page))

    def test_category_fallback(self):
        replies=[b'{"error":{"code":"busy"}}',json.dumps(dict(query=dict(pages={"1":self.page}))).encode()]
        with patch("motion_source.fetch",side_effect=replies):
            self.assertEqual(len(list(search(dict(query="machine",categories=["Machines"]),[]))),1)

    def test_metadata_shared_but_not_window_or_category(self):
        def lookup(spec, log):
            log.append(["search",spec["query"],1])
            return [entry(self.page)]
        memo={}
        with patch("motion_source.search",side_effect=lookup) as fetch, \
             patch("free_motion.stock",return_value=([],[])), \
             patch("motion_source.download",return_value=self.path), \
             patch("motion_source.windows",return_value=[]) as windows:
            for ms,category in [(2500,"A"),(5000,"A"),(2500,"B")]:
                report=discover(dict(query="machine",categories=[category]),
                                "tag",ms,self.root,metadata=memo)
                self.assertEqual(report["log"][0],["search","machine",1])
            self.assertEqual(fetch.call_count,2)
            self.assertEqual([c.args[1] for c in windows.call_args_list],[2500,5000,2500])

    def test_corruption(self):
        with patch("motion_source.fetch",return_value=b"nope"):
            with self.assertRaises(ValueError):
                download(self.c,self.root)

    def test_job_and_cache(self):
        job={}
        data=host_call(job,self.cfg,"video_motion_next",self.args)
        self.assertNotIn("path",data["candidates"][0])
        args=dict(self.args,ticket=data["ticket"],selected="id",notes=[dict(candidate="id",note="AGV moving")])
        with self.assertRaises(ValueError):
            host_call(job,self.cfg,"video_motion_submit",args)
        with patch("motion_source.subprocess.check_output",return_value=b"jpg"):
            host_call(job,self.cfg,"video_motion_evidence",dict(args,candidate="id"))
        with self.assertRaises(ValueError):
            host_call(job,self.cfg,"video_motion_submit",dict(args,selected="fake"))
        host_call(job,self.cfg,"video_motion_submit",args)
        with sqlite3.connect(self.cfg["database"]) as db:
            lib=MotionLibrary(db,"u",self.cfg)
            self.assertEqual(lib.resolve("move",3500)["id"],"id")
            self.path.write_bytes(b"swap")
            with self.assertRaises(ValueError):
                lib.resolve("move",3500)
            self.mock.assert_called_once()
            self.assertIsNone(MotionLibrary(db,"v",self.cfg).next("move",3500)["decision"])
        db.close()

    def test_credits(self):
        (self.root/"scope.json").write_text(json.dumps(dict(direction=dict(shots=[dict(start=0,end=3500,asset=self.c)]))))
        row=credits(self.path)[0]
        self.assertEqual(row["source"],self.info["descriptionurl"])
        self.assertNotIn("path",row)
