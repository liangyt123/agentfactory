"""Offline cache contracts. No subprocess, model, renderer or network required."""
from pathlib import Path
from contextlib import closing
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

from portrait_cache import Cache,job_key,template_digest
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
        key=self.cache.decision("narration_align",task)
        self.cache.put(key,"narration_align",[1])
        self.assertEqual(key,self.cache.decision("narration_align",dict(task,source="renamed")))
        self.assertNotEqual(key,self.cache.decision("narration_align",dict(task,manuscript="new")))
        self.assertIsNone(self.cache.decision("video_precheck",task))
        self.assertIsNone(self.cache.decision("template_learning_verify",task))
        other=self.base/"other"
        other.mkdir()
        self.assertIsNone(Cache(other).get(key))
        with self.cache.db() as db:
            db.execute("update nodes set data=?",(b"[2]",))
        self.assertIsNone(self.cache.get(key))

    def test_verified_blob_repair(self):
        dst=self.base/"layer"
        writes=[]
        def render():
            writes.append(1)
            dst.write_bytes(b"fresh")
        self.cache.artifact("layer",[1],dst,render)
        self.cache.artifact("layer",[1],dst,render)
        self.assertEqual(len(writes),1)
        pin=self.cache.get(self.cache.key("layer",[1]))
        (self.cache.root/pin).write_bytes(b"damaged")
        self.cache.artifact("layer",[1],dst,render)
        self.assertEqual(len(writes),2)
        self.assertEqual(dst.read_bytes(),b"fresh")
        self.cache.artifact("layer",[2],dst,render)
        self.assertEqual(len(writes),3)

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
