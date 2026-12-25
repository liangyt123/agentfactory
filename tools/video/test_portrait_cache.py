"""Offline cache contracts. No subprocess, model, renderer or network required."""
from pathlib import Path
from contextlib import closing
import sqlite3
import hashlib
import tempfile
import unittest
from unittest.mock import patch

from portrait_cache import Cache,decision,job_key,template_digest
from portrait_mcp import PortraitHost,read,save


class ContentIndex(unittest.TestCase):
    def setUp(self):
        folder=tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.base=Path(folder.name)
        self.src=self.base/"source.mov"
        self.src.write_bytes(b"same bytes")
        self.cache=Cache(self.base)

    def test_template_content_and_wal(self):
        fp=self.base/"example.sqlite"
        with closing(sqlite3.connect(fp)) as db:
            db.execute("pragma journal_mode=wal")
            db.execute("create table segments(layout)")
            a=template_digest(fp)
            db.execute("create table visual_budget(id)")
            db.execute("insert into visual_budget values(1)")
            db.commit()
            self.assertEqual(template_digest(fp),a)
            db.execute("insert into segments values('host')")
            db.commit()
            self.assertNotEqual(template_digest(fp),a)

    def test_dependency_keys(self):
        cfg=dict(narration=str(self.src),target_frames=30,manuscript="draft")
        first=job_key(cfg,"worker")
        other=self.base/"renamed.mp4"
        other.write_bytes(self.src.read_bytes())
        self.assertEqual(job_key(dict(cfg,narration=str(other)),"worker"),first)
        for changes in [dict(target_frames=90),dict(manuscript="new"),
                        dict(cache_versions=dict(model="v2")),dict(preferences=dict(style="other"))]:
            self.assertNotEqual(job_key(dict(cfg,**changes),"worker"),first)
        self.src.write_bytes(b"changed")
        self.assertNotEqual(job_key(cfg,"worker"),first)

    def test_cross_template_and_workspace(self):
        task=dict(source="old",sha256="source",manuscript="script")
        key=decision({},"narration_align",task)
        self.assertEqual(key,decision({},"narration_align",dict(task,source="renamed")))
        self.assertNotEqual(key,decision({},"narration_align",dict(task,manuscript="new")))
        self.assertNotEqual(key,decision({"narration_transcribe":2},"narration_align",task))
        self.assertIsNone(decision({},"video_precheck",task))
        self.assertIsNone(decision({},"template_learning_verify",task))

    def test_dependency_pin(self):
        vendor=Path(__file__).parent/"stepharbor_vendor"
        sha=hashlib.sha256((vendor/"stepharbor_cache.py").read_text().encode()).hexdigest()
        self.assertIn("SHA256 "+sha,(vendor/"README.md").read_text())

    @patch("portrait_usage.record")
    @patch("portrait_usage.invoke")
    def test_shared_receipt(self,invoke,record):
        from portrait_input import request
        invoke.side_effect=lambda path,host,msg:dict(nonce=msg["nonce"],result=[1])
        def run(name,cache):
            cfg=dict(private=str(self.base/name),_cache=cache,_portrait_host=True)
            return request(cfg,"narration_transcribe",dict(source=name,sha256="same"),tuple)
        self.assertEqual(run("one",self.cache),(1,))
        self.assertEqual(run("two",Cache(self.base)),(1,))
        self.assertEqual(run("two",None),(1,))
        self.assertEqual(invoke.call_count,1)
        other=self.base/"other"
        other.mkdir()
        run("three",Cache(other))
        self.assertEqual(invoke.call_count,2)

    @patch("portrait_mcp.launch")
    def test_reopen_and_version_binding(self,launch):
        config=dict(root=str(self.base),uploads={"source":str(self.src)},portrait=dict(voice_only=True))
        args=dict(upload_id="source")
        first=PortraitHost(config)
        start=first.start(args)
        root=first.root/start["job_id"]
        saved=read(root/"config.json")
        self.assertEqual(saved["_job_key"],job_key(saved,first.python))
        self.assertTrue(PortraitHost(config).start(args)["reused"])
        self.assertEqual(launch.call_count,1)
        self.assertFalse(PortraitHost(dict(config,cache_versions=dict(epoch="2"))).start(args)["reused"])
        save(root/"state.json",dict(status="cancelled"))
        self.assertFalse(first.start(args)["reused"])

    @patch("portrait_mcp.launch")
    def test_concurrent_claim_then_corrupt_output(self,launch):
        from concurrent.futures import ThreadPoolExecutor
        from portrait_cache import products
        cfg=dict(root=str(self.base),uploads={"source":str(self.src)},portrait=dict(voice_only=True))
        host=PortraitHost(cfg)
        args=dict(upload_id="source")
        with ThreadPoolExecutor(4) as pool:
            results=list(pool.map(host.start,[args]*4))
        self.assertEqual(launch.call_count,1)
        self.assertEqual(len({r["job_id"] for r in results}),1)
        root=host.root/results[0]["job_id"]
        clip=root/"preview.mp4"
        clip.write_bytes(b"ok")
        result=dict(candidate=str(clip))
        save(root/"outcome.json",result)
        save(root/"state.json",dict(status="finished",products=products(root,result)))
        self.assertTrue(host.start(args)["reused"])
        clip.write_bytes(b"changed")
        self.assertFalse(host.start(args)["reused"])
        self.assertEqual(launch.call_count,2)
