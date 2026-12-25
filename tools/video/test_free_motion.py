import json
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from free_motion import candidates, query, terms, stock_download


class FreeSearch(unittest.TestCase):
    def test_sparse_first_result_does_not_hide_more_specific_alias(self):
        def commons(spec,log):
            if spec["query"]=="datacenter":
                return [dict(source="talk",title="Opening speech")]
            return [dict(source="rack",title="Server rack maintenance")]
        with patch.dict(os.environ,clear=True):
            rows=list(candidates(dict(query="datacenter"),2000,self.cache,commons,[]))
        self.assertEqual([r["source"] for r in rows],["rack","talk"])

    def test_rejected_sources_do_not_stop_alias_search(self):
        spec=dict(query="factory",aliases=["production line"],excluded_sources=["rejected"])
        def commons(query,log):
            return [dict(source="rejected" if query["query"]=="factory" else "new")]
        with patch("free_motion.stock",return_value=([dict(source="rejected")],[])):
            self.assertEqual(list(candidates(spec,3000,self.cache,commons,[])),[dict(source="new")])

    def setUp(self):
        tmp=tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.cache=Path(tmp.name)

    def test_no_keys(self):
        log=[]
        def commons(spec,events):
            if spec['query']=='garment hanging system':
                return [{"source":"ok"}]
            return []
        with patch.dict(os.environ,clear=True),patch('free_motion.request') as request:
            result=list(candidates(dict(query="智能吊挂"),3500,self.cache,commons,log))
            request.assert_not_called()
        self.assertEqual(result,[dict(source="ok")])
        self.assertEqual(len(log),2)
        self.assertIn("自动导引搬运车",terms(dict(query="AGV")))

    @patch.dict(os.environ,{"PIXABAY_API_KEY":"secret-key"})
    def test_pixabay(self):
        hit=dict(id=4,pageURL="https://pixabay.com/videos/a",user="user",duration=5,
                 videos=dict(medium=dict(width=1280,height=720,url="https://cdn.pixabay.com/x.mp4")))
        with patch('free_motion.request',return_value=json.dumps(dict(hits=[hit])).encode()) as request:
            row=query("Pixabay","textile",self.cache)[0]
            self.assertEqual(row["author"],"user")
            query("Pixabay","textile",self.cache)
            request.assert_called_once()
            self.assertNotIn("secret-key",json.dumps(row))
            self.assertNotIn("secret-key",next(self.cache.iterdir()).read_text())

    @patch.dict(os.environ,{"PEXELS_API_KEY":"secret-key"})
    def test_pexels(self):
        files=[dict(width=w,height=h,file_type="video/mp4",link="https://videos.pexels.com/clip.mp4")
               for w,h in [(640,360),(1920,1080)]]
        video=dict(id=42,url="https://www.pexels.com/video/a",user=dict(name="Creator"),duration=6,video_files=files)
        with patch('free_motion.request',return_value=json.dumps(dict(videos=[video])).encode()) as req:
            r=query("Pexels","robot",self.cache)[0]
            self.assertEqual(r["height"],1080)
            self.assertEqual(req.call_args.args[1]["Authorization"],"secret-key")
        with self.assertRaises(ValueError):
            stock_download(dict(r,url="https://notapproved.com/video"),self.cache,1024)

