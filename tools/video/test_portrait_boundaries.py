from pathlib import Path
import subprocess
from tempfile import TemporaryDirectory
from unittest import TestCase

import numpy as np
import portrait_boundaries as b


class Boundaries(TestCase):
    def test_short_insert_caption_and_missed_cut(self):
        frames=np.full((50,160,90,3),40,dtype="uint8")
        frames[3:]=110
        frames[8]=225
        frames[14:18,120:130]=240
        frames[30:]=120
        with TemporaryDirectory() as root:
            ref=Path(root)/"test.mkv"
            subprocess.run(["ffmpeg","-v","error","-f","rawvideo","-s","90x160","-pix_fmt","rgb24",
                            "-r","30","-i","-","-c:v","ffv1",str(ref)],input=frames.tobytes(),check=True)
            scan=b.detect(ref)
        self.assertEqual(scan["cuts"],[3,8,9])
        edits=[dict(action="split",target=29,kind="hard"),dict(action="merge",frame=14),
               dict(action="move",frame=4,target=3,kind="hard")]
        self.assertEqual(b.apply([4,8,9,14],edits,scan["scores"],[0,50]),[3,8,9,30])

    def test_dense_review_preserves_flash_and_recomputes_hints(self):
        cuts=[3,8,9,15,16]
        self.assertEqual(b.dense_groups(cuts),[dict(first=3,last=9,count=3)])
        seen=[]
        def review(purpose,t):
            seen.append((purpose,t.get("dense_groups"),t["cuts"]))
            if purpose==b.REVIEW:
                return dict(ok=len(seen)>1,observed="check motion")
            if purpose==b.REPAIR:
                return dict(edits=[dict(action="merge",frame=3)],observed="continuous motion")
            return t
        task,error=b.review_window(dict(scores=[[0,0]]*40,cuts=cuts),0,review,"")
        self.assertIsNone(error)
        self.assertEqual(seen[0][1],seen[1][1])
        self.assertIsNone(seen[2][1])
        self.assertEqual(task["cuts"],[8,9,15,16])
        self.assertEqual(cuts,[3,8,9,15,16])

    def test_selective_recheck(self):
        seen=[]
        def host(k,t):
            result=dict(observed="test fixture")
            if k==b.REVIEW:
                seen.append(t["cuts"])
                result.update(ok=t["cuts"]!=[4],checked=t["cuts"])
            elif k==b.REPAIR:
                result.update(edits=[dict(action="move",frame=4,target=6,kind="gradual",reason="test dissolve")])
            elif k==b.TRANSITION:
                result.update(boundaries=[dict(frame=i,kind="dissolve",start=i-2,end=i+3,observed="test fade")
                                          for i in t["cuts"]],tracks={k:[] for k in b.TRACKS})
            else:
                ok=len(seen)>3
                result.update(ok=ok,reviewed=t["windows"],digest=t["digest"],revisit=[] if ok else [0])
            b.validate(k,result,t)
            return result
        with TemporaryDirectory() as root:
            result,error=b.review(dict(scores=[[0,0]]*400,cuts=[4]),host,"",Path(root))
        self.assertIsNone(error)
        self.assertEqual(seen,[[4],[6],[],[6]])
        self.assertEqual(result["rows"][1]["start_ms"],200)

    def test_block(self):
        t=dict(window=[0,40],cuts=[1])
        with self.assertRaises(ValueError):
            b.validate(b.REVIEW,dict(observed="test case",ok=True,checked=[True]),t)
        with self.assertRaises(ValueError):
            b.validate(b.TRANSITION,dict(observed="test case",boundaries=[],tracks={}),t)
        with self.assertRaises(ValueError):
            b.validate(b.REPAIR,dict(observed="test case",edits=[
                dict(action="split",target=40,kind="hard",reason="test cut")]),t)
        def fail(k,t):
            return dict(ok=False,observed="unresolved",edits=[dict(action="move",frame=t["cuts"][0],
                                                                    target=t["cuts"][0]+1,kind="gradual")])
        self.assertEqual(b.review_window(dict(scores=[[0,0]]*40,cuts=[4]),0,fail,""),(None,"unresolved"))
