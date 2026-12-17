import unittest

import numpy as np
from PIL import Image

from learn_replay_inset_presenter import CROP, HEIGHT, WIDTH, Motif, host_box, bracketed_cuts
from learn_replay_inset import region_diff


class PresenterTests(unittest.TestCase):
    def test_multiscale_motif_reports_bounded_exact_placement(self):
        rng=np.random.default_rng(90)
        source=rng.integers(10,245,(HEIGHT,WIDTH,3),dtype=np.uint8)
        x0,y0,x1,y1=CROP
        w=23
        h=round(w*(y1-y0)/(x1-x0))
        expected=np.asarray(Image.fromarray(source[y0:y1,x0:x1]).resize((w,h),Image.Resampling.BOX))
        canvas=np.full_like(source,218)
        canvas[82:82+h,54:54+w]=expected
        q,x,y,actual_w,actual_h=Motif(source).match(canvas)
        self.assertAlmostEqual(q,1)
        self.assertEqual((x,y,actual_w,actual_h),(54,82,w,h))
        self.assertLess(Motif(source).match(np.full_like(source,214))[0],.05)

    def test_rectangular_shell_requires_stable_rails(self):
        frames=np.full((22,HEIGHT,WIDTH,3),212,dtype=np.uint8)
        frames[:,8:68,36:73]=59
        points=[dict(sample=i,xywh=[42,15,26,35]) for i in (0,4,8,12,16,20)]
        self.assertEqual(host_box(frames,points)["pixels"],[36,8,73,68])
        xx,yy=np.meshgrid(np.arange(WIDTH),np.arange(HEIGHT))
        oval=(xx-54)**2/19**2+(yy-38)**2/30**2<=1
        frames[:]=212
        frames[:,oval]=59
        self.assertIsNone(host_box(frames,points))

    def test_visual_cut_is_bracketed_by_same_foreground(self):
        frames=np.full((34,HEIGHT,WIDTH,3),213,dtype=np.uint8)
        frames[:,8:68,36:73]=42
        frames[:,98:156]=[177,137,117]
        frames[17:,98:156]=[11,83,150]
        points=[dict(sample=i,q=.88) for i in (1,5,9,13,18,22,26,30)]
        edges,noise=region_diff(frames)
        got=bracketed_cuts(frames,points,edges,noise,{"pixels":[36,8,73,68]})
        self.assertEqual(len(got),1)
        self.assertEqual(got[0]["side"],"lower")
        self.assertLess(abs(got[0]["sample"]-17),2)
        self.assertFalse(bracketed_cuts(frames,points[:4],edges,noise,{"pixels":[36,8,73,68]}))


if __name__=="__main__":
    unittest.main()
