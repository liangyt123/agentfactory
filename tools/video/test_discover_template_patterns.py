import hashlib
import json
from pathlib import Path
import shutil
import sqlite3
import tempfile
import unittest
from subprocess import run
from sys import executable

import numpy as np

from discover_template_patterns import (
    HEIGHT, WIDTH, discover, events_from, persist,
)


def edge(block, sample, changed, stable):
    return dict(block=block, sample=sample, seconds=sample/6, changed=changed, stable=stable,
                score=[30, 0, 0], cue_relation="inside_cue")


class DiscoveryTest(unittest.TestCase):
    def test_local_change_distinguished_from_global_change(self):
        frames = np.full((29,HEIGHT,WIDTH,3), 40, dtype=np.uint8)
        frames[8:,:54] = 190
        frames[19:] = 90
        events, _ = events_from(frames, [(0., 5., "same-cue")])
        self.assertTrue(any(e["changed"] == ["upper"] and e["stable"] == ["middle","lower"]
                            and e["cue_relation"] == "inside_cue" for e in events))
        self.assertTrue(any(e["changed"] == ["upper","middle","lower"] and not e["stable"]
                            for e in events))

    def test_subtitle_lane_does_not_count_as_visual_edge(self):
        frames = np.full((29,HEIGHT,WIDTH,3), 40, dtype=np.uint8)
        frames[12:,162:] = 230
        events, _ = events_from(frames, [])
        self.assertEqual(events, [])

    def test_only_training_recurrence_learns_a_candidate(self):
        group = [edge(b,240*b+30,["upper"],["lower"]) for b in (0,1,2)]
        holdout_only = [edge(b,240*b+60,["lower"],["upper"]) for b in (2,5)]
        one_block_repeat = [edge(0,40+j,["middle"],["upper"]) for j in (1,2,3)]
        controls = [edge(2,510,[],["upper","middle","lower"])]
        found = discover(group+holdout_only+one_block_repeat,controls)
        self.assertEqual(len(found),1)
        a=found[0]
        self.assertEqual((a["training_blocks"],a["holdout_blocks"]),(2,1))
        self.assertEqual(a["quiet_controls_at_same_cue_relation"],controls)
        self.assertEqual(a["trigger"],"unknown")

    def test_persistence_is_repeatable_and_has_no_production_table(self):
        with tempfile.TemporaryDirectory() as tmp:
            path=Path(tmp)/"research.sqlite"
            r=dict(source_sha256="a"*64, candidates=[dict(id="one")])
            self.assertEqual(persist(path,r),persist(path,r))
            with sqlite3.connect(path) as c:
                self.assertEqual(c.execute("select name from sqlite_master where type='table' order by name").fetchall(),
                    [("discovered_pattern",),("discovery_run",)])
                self.assertEqual(c.execute("SELECT COUNT(*) FROM discovered_pattern").fetchone(),(1,))
                c.execute("UPDATE discovered_pattern SET payload=?", ('{"tampered":1}',))
            with self.assertRaisesRegex(ValueError, "inconsistent"):
                persist(path,r)

    @unittest.skipUnless(shutil.which("ffmpeg"),"ffmpeg missing")
    def test_cli_on_decoded_video_and_immutable_source(self):
        with tempfile.TemporaryDirectory() as tmp:
            tmp=Path(tmp); source=tmp/"test.mp4"
            run(["ffmpeg","-v","error","-f","lavfi","-i","color=blue:s=108x192:r=12:d=3",
                 "-vf","drawbox=x=0:y=0:w=108:h=54:color=red:t=fill:enable='gte(t,1)'",
                 "-c:v","mpeg4",str(source)],check=True)
            h=hashlib.sha256(source.read_bytes()).hexdigest()
            out=tmp/"result.json"
            call=[executable, str(Path(__file__).with_name("discover_template_patterns.py")),
                  "--video",str(source),"--out",str(out),"--db",str(tmp/"result.sqlite")]
            proc=run(call,capture_output=True,text=True)
            self.assertEqual(proc.returncode,0,proc.stderr)
            r=json.loads(out.read_text())
            self.assertEqual(r["source_sha256"],h)
            self.assertEqual(r["changed_events"],1)
            self.assertEqual(r["candidates"],[]) # one edge doesn't yet make a rule
            self.assertEqual(hashlib.sha256(source.read_bytes()).hexdigest(),h)


if __name__=="__main__":
    unittest.main()
