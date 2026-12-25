import json
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import patch

import portrait_versions as versions
from portrait_versions import sha
from portrait_skillopt import DEFECTS,baseline
from portrait_similarity import special_coverage
from portrait_dimensions import CHECKS,repair_hints


class Versions(TestCase):
    def setUp(self):
        tmp=TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base=baseline()
        self.pin=sha("master")
        self.path=Path(tmp.name)/"reviewed.json"
        handle=patch.object(versions,"CATALOG",self.path)
        handle.start()
        self.addCleanup(handle.stop)
        cases={k:dict(input=sha(k),receipt=sha(k+" receipt"),baseline_ok=k!="failure",
                      candidate_ok=True,regressions=[],elapsed_ms=10,tokens=None)
               for k in ("failure","good","nontrigger","holdout")}
        cases["holdout"].update(movie=sha("movie"),acceptance=sha("review"))
        self.new=self.base+"\n\nReview layout."
        self.row=dict(version=sha(self.new),parent=sha(self.base),candidate=sha(self.new+"\n"),registry=versions.STAMP,
                      reference=self.pin,reviewer="fixture",job=sha("job"),axis="layer_layout",
                      evidence=cases,addition="Review layout.")

    def save(self,active):
        self.path.write_text(json.dumps(dict(schema=1,versions=[self.row],active=active)))

    def test_selection_and_rollback(self):
        self.assertEqual(set(versions.ROUTES),set(DEFECTS))
        self.save({})
        self.assertEqual(baseline(self.pin),self.base)
        self.save({self.pin:sha(self.new)})
        self.assertEqual(baseline(self.pin),self.new)
        self.assertEqual(baseline(sha("other")),self.base)
        self.save({self.pin:self.row["parent"]})
        self.assertEqual(baseline(self.pin),self.base)
        self.save({sha("other"):sha(self.new)})
        with self.assertRaises(ValueError):
            baseline(self.pin)

    def test_blocks(self):
        from copy import deepcopy
        initial=self.row
        for mutate in [lambda r:r.update(addition="tampered"),
                       lambda r:r.update(axis="layer_bgm"),lambda r:r.update(registry={}),
                       lambda r:r["evidence"].pop("good"),
                       lambda r:r["evidence"]["holdout"].update(input=sha("failure")),
                       lambda r:r["evidence"]["nontrigger"].update(candidate_ok=False),
                       lambda r:r["evidence"]["good"].update(regressions=["one"])]:
            self.row=deepcopy(initial)
            mutate(self.row)
            self.save({self.pin:sha(self.new)})
            with self.assertRaises(ValueError):
                baseline(self.pin)

    def test_special_units(self):
        self.assertEqual(set(repair_hints([dict(axis=a) for a in CHECKS])),set(CHECKS))
        plan=dict(shots=[dict(layout="host",start=0,end=1000,example=dict(start=0,end=1000))],
                  inputs=dict(cuts=[[0,10],[11,31]]))
        r=special_coverage(plan,{})
        self.assertEqual({v["status"] for v in r.values()},{"incomplete"})
        answer=dict(motion=[dict(shot=0,ms=1,motion="speaker",observed="speaker raises arm")],
                    join_review=[dict(ms=333,observed="word cut mid vowel",ok=False)],
                    director_axes=dict(music_ducking=dict(ms=1,reference_ms=1,ok=True,
                                                          shot=0,observed="music recedes here")))
        result=special_coverage(plan,answer)
        self.assertEqual(result["motion"]["status"],"passed")
        self.assertEqual(result["music_ducking"]["status"],"passed")
        self.assertEqual(result["visual_semantics"]["status"],"incomplete")
        self.assertEqual(result["speech_join"]["status"],"rejected")
