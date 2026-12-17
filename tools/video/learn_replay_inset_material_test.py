import unittest

import numpy as np

from learn_replay_inset_material import WIDTH, HEIGHT, SCAN_H, area_bottom, edge_line, stable_grain


class MaterialMeasureTests(unittest.TestCase):
    def test_corner_curvature_and_mixed_overlay_outliers_do_not_erase_edge(self):
        delta=np.zeros((HEIGHT,WIDTH))
        for x in range(WIDTH):
            y=round(94+.267*x)
            delta[y:,x]=50
        delta[73:103,12:29]=42
        found=edge_line(delta,100)
        self.assertAlmostEqual(found["left"], 94/HEIGHT, delta=.025)
        self.assertAlmostEqual(found["right"], (94+.267*WIDTH)/HEIGHT, delta=.025)
        self.assertGreater(found["matching_positions"],10)

    def test_only_central_subtitle_is_not_evidence_after_clip_boundary(self):
        delta=np.zeros((HEIGHT,WIDTH))
        delta[:,WIDTH//4:3*WIDTH//4]=90
        self.assertEqual(area_bottom(delta),SCAN_H/HEIGHT)
        delta[SCAN_H:SCAN_H+18]=35
        self.assertEqual(area_bottom(delta),round((SCAN_H+18)/HEIGHT,4))

    def test_flat_backdrop_and_grain_are_not_the_same(self):
        frame=np.full((32,60,3),211)
        stable=np.ones(frame.shape[:2],bool)
        self.assertEqual(stable_grain(frame,stable)["horizontal"],[0.,0.])
        frame[:,::2]=207
        self.assertEqual(stable_grain(frame,stable)["horizontal"],[4.,4.])
        stable[:,10:50]=False
        frame[:,10:50]=15
        self.assertEqual(stable_grain(frame,stable)["horizontal"],[4.,4.])


if __name__=="__main__":
    unittest.main()
