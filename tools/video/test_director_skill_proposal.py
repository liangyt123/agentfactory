import unittest
import numpy as np
from director_skill_cycle import proposed_profile,validate_suite
from spatial_layers import curve_profile,valid_profile,reveal,progress
from director_cache import keys

class SkillProposalTest(unittest.TestCase):
    def suite(self):
        return dict(development=[dict(seed=1,pace='linear'),dict(seed=2,pace='linear')],holdout=[dict(seed=3,pace='linear'),dict(seed=4,pace='linear')],proposal=dict(schema='agentfactory.transition-proposal/v1',baseline='smooth-v1',hypothesis='compensate diagonal coverage',basis_sha256='a'*64,control_points=[320,500,680]))
    def test_new_profile(self):
        s=self.suite();self.assertEqual(validate_suite(s,False,[]),[1,2,3,4]);p=proposed_profile(s,'smooth-v1',False);self.assertEqual(p,'curve-v1-320-500-680');self.assertTrue(valid_profile(p))
        self.assertAlmostEqual(progress(.25,p),.32);self.assertAlmostEqual(progress(.75,p),.68)
        a=np.zeros((60,100,3),np.uint8);b=np.full_like(a,255);v=[reveal(a,b,t,p).mean() for t in np.linspace(0,1,41)]
        self.assertEqual(v[0],0);self.assertEqual(v[-1],255);self.assertTrue(all(x<=y for x,y in zip(v,v[1:])))
    def test_bad_proposal(self):
        for points in ([0,500,680],[320,300,680],[320,500,1000],[True,500,680],[320.,500,680],[320,500], '320 500 680'):
            with self.subTest(points=points):
                s=self.suite();s['proposal']['control_points']=points
                with self.assertRaises(ValueError):proposed_profile(s,'smooth-v1',False)
        for profile in ('curve-v1-0320-500-680','curve-v1-000-500-680','curve-v1-320-320-680','arbitrary.py',None):self.assertFalse(valid_profile(profile))
        s=self.suite();s['proposal']['command']='python evil.py'
        with self.assertRaises(ValueError):proposed_profile(s,'smooth-v1',False)
        s=self.suite()
        with self.assertRaises(ValueError):proposed_profile(s,'linear-v1',False)
        with self.assertRaises(ValueError):validate_suite(s,True,[])
        with self.assertRaises(ValueError):validate_suite(s,False,[3])
    def test_profile_cache(self):
        p=dict(frames=60,shots=[dict(start=0,end=60,mode='person',transition='cut')],assets={})
        a=keys(p,'a'*64);p['wipe_profile']=curve_profile([320,500,680]);self.assertNotEqual(a,keys(p,'a'*64))
if __name__=='__main__':unittest.main()
