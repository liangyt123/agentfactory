import unittest
import numpy as np
from voice_patch import blend, validate, check_text


class VoicePatchTest(unittest.TestCase):
    def test_requires_matching_source_and_authorization(self):
        plan = dict(source="src", authorized=True, target_ms=[5000,6900],
                    reference_ms=[0,4100], crop_ms=0, reference_text="原声",
                    spoken="目标", expected="目标", context="目标")
        validate(plan,"src",9000)
        for changes in (dict(source="wrong"),dict(authorized=False),
                        dict(reference_ms=[0,5100]),dict(target_ms=[5000,9999]),
                        dict(context="目标目标")):
            with self.assertRaises(ValueError):
                validate({**plan,**changes},"src",9000)

    def test_rejects_digit_and_word_drift(self):
        lex = dict(益="yi4",溢="yi4",利="li4",力="li4",元="yuan2")
        check_text("溢利5%","益力5%",lex)
        for actual in ("益力6%","溢利5","溢5%","溢利5元"):
            with self.assertRaises(ValueError):
                check_text("溢利5%",actual,lex)

    def test_immutable_timing_and_active_boundary(self):
        x = np.zeros(48000,dtype="f")
        x[2000:37000] = .08
        y = x[:40000].copy()
        z = blend(x,0,40000,y*.5)
        np.testing.assert_allclose(z,y)
        with self.assertRaises(ValueError):
            blend(x,0,40000,y[:-1])
        y[:500] = .04
        with self.assertRaises(ValueError):
            blend(x,0,40000,y)

    def test_lossless_staging_leaves_original_intact(self):
        import subprocess
        import tempfile
        from pathlib import Path
        from voice_patch import pcm
        with tempfile.TemporaryDirectory() as folder:
            original = Path(folder)/"source.mp4"
            copy = Path(folder)/"copy.mp4"
            subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=s=64x64:r=30:d=2",
                "-f","lavfi","-i","sine=sample_rate=48000:duration=2","-c:a","alac",str(original)],check=True)
            x = pcm(original)
            y = x.copy()
            y[12000:36000] *= .8
            subprocess.run(["ffmpeg","-v","error","-i",str(original),"-f","f32le","-ar","48000",
                "-ac","1","-i","-","-map","0:v:0","-map","1:a:0","-c:v","copy","-c:a","alac",
                str(copy)],input=y.tobytes(),check=True)
            np.testing.assert_array_equal(pcm(original),x)
            np.testing.assert_allclose(pcm(copy),y,atol=2e-6)

    def test_case_discovery_never_promotes_or_crosses_sources(self):
        import hashlib
        import json
        import sqlite3
        import tempfile
        from pathlib import Path
        from voice_patch import discover_cases, find_take
        def pin(b):
            return hashlib.sha256(b).hexdigest()
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder)/"cases.sqlite"
            clip = np.zeros(48000,dtype="<f4").tobytes()
            review = json.dumps(dict(source="a",plan=pin(b"{}"),target_ms=[5,1005],
                                     clip=pin(clip),comparison=pin(b"wav"),accepted_review=None))
            with sqlite3.connect(path) as db:
                db.execute("CREATE TABLE speech_cases(clip_sha,source_sha,start_ms,end_ms,review_json,plan_json,comparison_wav,pickup_f32,feedback,lesson)")
                db.execute("INSERT INTO speech_cases VALUES (?,?,?,?,?,?,?,?,?,?)",
                           (pin(clip),"a",5,1005,review,"{}",b"wav",clip,"good","sentence"))
            self.assertEqual(discover_cases(path,"b"),[])
            decision = discover_cases(path,"a")[0]["review"]
            for src,plan,approval in [("b",pin(b"{}"),decision),("a","stale",decision),
                                       ("a",pin(b"{}"),None),("a",pin(b"{}"),"bad")]:
                with self.assertRaises(ValueError):
                    find_take(path,src,plan,approval)
            self.assertEqual(find_take(path,"a",pin(b"{}"),decision)[1].tobytes(),clip)
            with db:
                db.execute("UPDATE speech_cases SET pickup_f32=x'00'")
            with self.assertRaises(ValueError):
                find_take(path,"a",pin(b"{}"),decision)
            db.close()

class AutoPickupTest(unittest.TestCase):
    def test_all_intervals_are_protected(self):
        import auto
        old = dict(target_ms=[5,505])
        self.assertEqual(auto.voice_ranges(old),[[5,505]])
        self.assertEqual(auto.voice_ranges(dict(items=[old,dict(target_ms=[900,1500])])),[[5,505],[900,1500]])

    def test_reject_ambiguous_plans_before_generation(self):
        from voice_patch import auto_batch
        p = dict(source="x", authorized=True, target_ms=[5000,6900],
                 reference_ms=[0,4100], crop_ms=0, reference_text="原声",
                 spoken="目标", expected="目标", context="目标")
        for items in ([],[p,p],[dict(p,expected="其他")],[dict(p,authorized=False)]):
            with self.assertRaises(ValueError):
                auto_batch(None,None,None,dict(items=items),"x","pin",np.zeros(480000),None)
