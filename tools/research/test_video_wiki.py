"""Contract test against real upstream WikiRegistry, WikiAdapter and BM25."""
import json
import os
from pathlib import Path
import tempfile
import unittest

from resource2skill import load_upstream

load_upstream(Path(os.environ["RESOURCE2SKILL_CHECKOUT"]))
from video_wiki_adapter import VideoWikiAdapter, seed_registry, DIRECTOR


class VideoWikiTest(unittest.TestCase):
    def test_real_registry_discovery_and_safe_dispatch(self):
        with tempfile.TemporaryDirectory() as tmp:
            adapter = VideoWikiAdapter(Path(tmp)/"wiki")
            self.assertEqual(len(seed_registry(adapter._registry)), 12)
            self.assertEqual(len(seed_registry(adapter._registry)), 12)
            self.assertEqual(adapter.search_skills("director render")[0]["skill_id"], DIRECTOR)
            self.assertEqual(adapter.search_skills("retake", category_path="roughcut")[0]["skill_id"], "roughcut_reference")
            self.assertEqual(adapter.list_skills(verified_only=True), [])
            hits = adapter.search_skills("perspective plate keyframes", category_path="experience", k=6)
            self.assertIn("experience_depth_and_stack", [e["skill_id"] for e in hits])
            self.assertFalse(adapter.apply_skill(DIRECTOR,"local")["success"])
            self.assertFalse(adapter.apply_skill("roughcut_reference","local")["success"])
            self.assertFalse(adapter.apply_skill("unknown","local")["success"])
            self.assertEqual(adapter.get_skill_code(DIRECTOR), "")
            self.assertTrue((Path(tmp)/"wiki"/"index.json").exists())

    def test_bound_dispatch_only(self):
        class Fixture:
            def __init__(self):
                self.calls = 0
            def render(self):
                self.calls += 1
                return {"status":"fixture_candidate", "promotion_allowed":False}
        with tempfile.TemporaryDirectory() as tmp:
            target = Fixture()
            adapter = VideoWikiAdapter(Path(tmp)/"wiki",target)
            seed_registry(adapter._registry)
            self.assertFalse(adapter.apply_skill(DIRECTOR,"other")["success"])
            self.assertFalse(adapter.apply_skill(DIRECTOR,"local",json.dumps({"command":"forbidden"}))["success"])
            self.assertEqual(target.calls,0)
            self.assertTrue(adapter.apply_skill(DIRECTOR,"local")["success"])
            self.assertEqual(target.calls,1)
            forged = dict(adapter._registry.get(DIRECTOR), applicability="changed")
            adapter._registry.put(forged,allow_replace=True)
            self.assertFalse(adapter.apply_skill(DIRECTOR,"local")["success"])
            self.assertEqual(target.calls,1)
            with self.assertRaises(ValueError):
                seed_registry(adapter._registry)


if __name__ == "__main__":
    unittest.main()
