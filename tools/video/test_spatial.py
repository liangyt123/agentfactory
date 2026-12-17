import unittest,copy
import cv2,numpy as np
from spatial_layers import composite,card,collage,reveal,sample,BACK,FRONT
from verify_spatial import inspect
class TestSpatial(unittest.TestCase):
    def test_z_order(self):
        c=np.zeros((100,100,3),np.uint8);a=np.full((60,60,4),[0,0,200,255],np.uint8);b=np.full((40,40,4),[0,200,0,255],np.uint8)
        composite(c,a,(50,50,1,0,1));composite(c,b,(60,60,1,0,1))
        self.assertEqual(c[30,30].tolist(),[0,0,200]);self.assertEqual(c[60,60].tolist(),[0,200,0]);self.assertEqual(c[0,0].tolist(),[0,0,0])
    def test_alpha(self):
        c=np.full((50,50,3),100,np.uint8);a=np.full((20,20,4),[200,0,100,128],np.uint8);composite(c,a,(25,25,1,0,1));np.testing.assert_allclose(c[25,25],[150,50,100],atol=1)
    def test_clipping(self):
        c=np.zeros((50,50,3),np.uint8);a=np.full((40,40,4),255,np.uint8);composite(c,a,(-100,25,1,0,1));self.assertFalse(c.any());composite(c,a,(0,0,1,20,1));self.assertTrue(c.any())
    def test_keyframes(self):
        self.assertEqual(sample(FRONT,0),FRONT[0][1:]);self.assertEqual(sample(FRONT,1),FRONT[-1][1:]);self.assertEqual(sample(BACK,.5),BACK[0][1:]);self.assertRaises(ValueError,sample,[(0,1,2,-1,0,1),(1,1,2,1,0,1)],.5)
    def test_transition(self):
        a=np.zeros((100,60,3),np.uint8);b=np.full_like(a,255);vals=[reveal(a,b,t).mean() for t in np.linspace(0,1,17)];self.assertEqual(vals[0],0);self.assertEqual(vals[-1],255);self.assertTrue(all(x<=y for x,y in zip(vals,vals[1:])))
    def test_decoded_geometry(self):
        rng=np.random.default_rng(51);a=rng.integers(0,255,(216,324,3),dtype=np.uint8);b=rng.integers(0,255,(216,324,3),dtype=np.uint8)
        frames=[collage(np.zeros((960,540,3),np.uint8),card(a),card(b),t) for t in (.12,.30,.47,.85)]
        passed,m=inspect(frames,a,b);self.assertTrue(passed,m);self.assertFalse(inspect([frames[-1]]*4,a,b)[0])

class TestSpatialContracts(unittest.TestCase):
    def test_secondary_asset_cache_dependency(self):
        from director_cache import keys
        p=dict(frames=900,shots=[dict(start=0,end=450,mode='a',collage=['a','b'],transition='cut'),dict(start=450,end=900,mode='person',transition='wipe')],assets={'a':{'sha256':'a'*64},'b':{'sha256':'b'*64}})
        first=keys(p,'f'*64);p['assets']['b']['sha256']='c'*64;second=keys(p,'f'*64);self.assertTrue(all(first[k]!=second[k] for k in first))
    def test_semantic_binding(self):
        import spatial_plan
        assets={k:{'kind':'generated'} for k in spatial_plan.CONCEPTS}
        s=dict(start=0,end=90,mode='ai-chip',transition='wipe',source_excerpt='储存芯片与晶圆代工',collage=['ai-chip','ai-wafer'])
        self.assertTrue(spatial_plan.valid(s,assets));s['collage']=['ai-chip','ai-server'];self.assertFalse(spatial_plan.valid(s,assets))
    def test_no_fallback_on_failed_collage(self):
        from director_runtime import safe_repair
        p={'shots':[dict(mode='ai-chip',collage=['ai-chip','ai-wafer'])]};q,changed=safe_repair(p,[{'kind':'shots','id':1}]);self.assertFalse(changed);self.assertEqual(q,p)
