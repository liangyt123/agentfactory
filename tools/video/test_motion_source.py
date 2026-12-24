import hashlib
import json
import sqlite3
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from motion_source import MotionLibrary, host_call, download, entry, credits, search, LICENSES
from release_verified import checksum


class MotionTests(unittest.TestCase):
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
