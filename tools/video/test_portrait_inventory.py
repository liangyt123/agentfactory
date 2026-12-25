import json
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch
from portrait_inventory import shortlist
from release_verified import checksum


class Inventory(TestCase):
    def test_local_only_bounded_untrusted_candidates(self):
        with TemporaryDirectory() as folder:
            path=Path(folder)/"data.json"
            titles=["memory response to flash","organic flash memory","SSD review","NAND device","SSD catalog"]
            path.write_text(json.dumps(dict(items=[dict(title=t,sha1=str(i),url="private-url")
                                                   for i,t in enumerate(titles)])))
            cfg=dict(private=folder,asset_inventory=dict(path=str(path),sha256=checksum(path)))
            gap=dict(action="source_motion",shot_topics=[dict(topic="flash",terms=["flash memory"])])
            with patch("motion_source.fetch",side_effect=AssertionError):
                shortlist(cfg,[gap])
            leads=gap["unverified_leads"]
            self.assertEqual(len(leads["titles"]),3)
            self.assertNotIn(titles[0],leads["titles"])
            self.assertNotIn("private-url",str(leads))
            path.write_text("{}")
            with self.assertRaises(ValueError):
                shortlist(cfg,[gap])

    def test_public_collection_reuses_index(self):
        with TemporaryDirectory() as folder:
            def search(spec,log,inventory):
                self.assertNotIn("private",spec["query"])
                inventory.append(dict(title="GPU server",sha1="1"))
                return []
            gap=dict(action="source_motion",speech=["private"],shot_topics=[dict(topic="compute",terms=[])])
            with patch("motion_source.search",side_effect=search) as provider:
                shortlist(dict(private=folder),[gap])
                provider.assert_not_called()
                for _ in range(2):
                    shortlist(dict(private=folder,allow_public_search=True),[dict(gap)])
                self.assertEqual(provider.call_count,3)
