import contextlib
import hashlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import portrait_setup
from portrait_director import shot_topics, shot_query
from portrait_input import bind_motion_terms
from portrait_inventory import collect


class Apparel(unittest.TestCase):
    def test_scoped_fallback(self):
        cues = [[0, 900, "私有句缝纫机"], [900, 1600, "智能吊挂系统"],
                [1600, 2300, "没有素材提示的私有句"]]
        plan = dict(public_queries={}, topics={})
        bind_motion_terms(plan, cues)
        bind_motion_terms(plan, cues)
        self.assertEqual(len(plan["public_queries"]), 2)
        self.assertNotIn("私有", str(plan["public_queries"]))
        spec = plan["public_queries"]["sewing"]
        self.assertEqual(shot_query(spec, cues[:1], shot_topics(cues[:1]), [])["query"], "sewing machine")
        self.assertIsNone(shot_query(spec, cues[1:], shot_topics(cues[1:]), []))
        self.assertEqual(len(plan["topics"]["sewing"]), 1)

    def test_director_wins(self):
        tag = dict(query="robot logistics", by_cue={"0": "robot logistics"})
        plan = dict(public_queries={"x": tag}, topics={"x": ["AGV搬运车"]})
        bind_motion_terms(plan, [[0, 900, "AGV搬运车"]])
        self.assertEqual(plan["public_queries"], {"x": tag})
        self.assertEqual(tag["by_cue"]["0"], "robot logistics")

    def test_inventory_only_uses_registered_terms(self):
        gap = dict(shot_topics=[dict(topic="sewing",terms=["private"])],speech=["private"])
        with tempfile.TemporaryDirectory() as folder, patch("motion_source.search", return_value=[]) as search:
            collect(dict(private=folder),[gap])
            self.assertGreater(search.call_count, 0)
            self.assertNotIn("private",str(search.call_args_list))

    def test_config_opt_in(self):
        for flag in ("0","1"):
            cfg = {"portrait": {}}
            with tempfile.TemporaryDirectory() as folder, contextlib.redirect_stdout(io.StringIO()), \
                    patch.dict(portrait_setup.ENV, {"AF_ALLOW_PUBLIC_SEARCH":flag}):
                portrait_setup.emit_server(Path(folder),cfg,{},"/bin")
                saved = json.loads(next(Path(folder).glob("*/host.json")).read_bytes())
                self.assertEqual(saved["portrait"].get("allow_public_search",False),flag=="1")

    def test_provider_pin(self):
        folder = Path(__file__).parent / "stepharbor_vendor"
        pin = hashlib.sha256((folder/"stepharbor_sources.py").read_text().encode()).hexdigest()
        self.assertIn("SHA256 "+pin,(folder/"README.md").read_text())
