import unittest
import cv2
import numpy as np
from director_experiment import classify, measure

class DiagnosticsTest(unittest.TestCase):
    def test_low_features_do_not_claim_semantic_mismatch(self):
        plain=np.full((540,540,3),120,np.uint8)
        r=measure(plain,np.full((960,540,3),120,np.uint8))
        self.assertEqual(r['category'],'source_feature_limit')
        self.assertEqual(r['target_keypoints'],0)
        self.assertFalse(r['candidate_allowed'])
        self.assertFalse(r['promotion_allowed'])

    def test_real_crop_ablation(self):
        # Feature-rich patch exists only below the audited region. Use actual
        # image matching rather than supplying the anticipated feature counts.
        rng=np.random.default_rng(61)
        target=rng.integers(0,256,(200,480,3),dtype=np.uint8)
        actual=np.zeros((960,540,3),np.uint8)
        actual[750:950,30:510]=target
        r=measure(target,actual)
        self.assertGreaterEqual(r['positive_control']['inliers'],8)
        self.assertEqual(r['audit_crop']['inliers'],0)
        self.assertGreaterEqual(r['full_frame']['inliers'],8)
        self.assertEqual(r['category'],'crop_sensitive_measurement')
        self.assertFalse(r['candidate_allowed'])

    def test_inconclusive_control_never_supports_cause(self):
        self.assertEqual(classify(100,0,0,25)[0],'control_inconclusive')
        self.assertEqual(classify(100,20,0,0)[0],'unresolved')

if __name__=='__main__':unittest.main()
