import copy,tempfile,unittest
from pathlib import Path
from unittest.mock import patch
from director_skill_cycle import (suite_context,validate_suite,seed_route,route,run,pin_profile,put,head,publish,check_routed_plan,ROUTED_SCOPE)
from director_cache import keys
from director_runtime import atomic

class ContextTest(unittest.TestCase):
    def suite(self,ctx='linear',rollback=False,seed=1):
        return dict(context=ctx,development=[] if rollback else [dict(seed=seed+i,pace=ctx) for i in range(2)],holdout=[dict(seed=seed+i,pace=ctx) for i in range(2,4)])
    def test_reuse_and_scope(self):
        s=self.suite();self.assertEqual(validate_suite(s,False,[]),[1,2,3,4])
        with self.assertRaises(ValueError):validate_suite(self.suite('slow_ease'),False,[1])
        s['holdout'][0]['pace']='slow_ease'
        with self.assertRaises(ValueError):validate_suite(s,False,[])
    def test_plan_pin(self):
        pin={'profiles':{'shot-002':'linear-v1'}}
        plan=dict(frames=60,shots=[dict(shot_id='shot-001',start=0,end=30,mode='person',transition='cut'),dict(shot_id='shot-002',start=30,end=60,mode='person',transition='wipe')],assets={},wipe_profiles=pin['profiles'])
        check_routed_plan(plan,pin,True);a=keys(plan,'a'*64)
        bad=copy.deepcopy(plan);bad['wipe_profiles']['shot-002']='smooth-v1';self.assertNotEqual(a,keys(bad,'a'*64))
        with self.assertRaises(ValueError):check_routed_plan(bad,pin)
        with self.assertRaises(ValueError):check_routed_plan(plan,{'profiles':{}},True)
    @patch('director_skill_cycle.identity',return_value='a'*64)
    def test_scoped_publish_and_historical_pin(self,_):
        # Policy outcomes are injected only for this isolation unit test, not real qualification.
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp);cat=root/'cat';cat.mkdir();(cat/'objects').mkdir()
            r={k:seed_route() for k in ('linear','eased','slow_ease')}
            for ctx in ('linear','slow_ease'):
                ev=put(cat,dict(scope=ROUTED_SCOPE,context=ctx,runtime='a'*64,decision='promote',candidate='linear-v1'))
                r[ctx].update(active=1,versions=[dict(profile='smooth-v1',parent=-1),dict(profile='linear-v1',parent=0,evidence=ev)],qualified=True,qualification_evidence=ev)
            c=dict(scope=ROUTED_SCOPE,runtime='a'*64,used=[],pending=None,last_run=None,last_action='seed',routes=r)
            old=publish(cat,None,c)
            state=dict(technical_skill_catalog=str(cat),technical_skill_contexts={'shot-002':'linear','shot-003':'slow_ease'})
            pin=pin_profile(state);self.assertEqual(pin['catalog_sha256'],old)
            s=self.suite('linear',True,10);suite=root/'suite.json';atomic(suite,s);out=root/'out';out.mkdir()
            rs=dict(catalog=str(cat),suite=str(suite),output=str(out),provider_sha256='b'*64,rollback=True,resume=False,promotion_allowed=False)
            rs=run('skill-reserve',rs);rs.update(replayed=True,decision='rollback',development=[],holdout=[])
            # Simulate already trusted policy output, exercising catalog transaction only.
            result=run('skill-publish',rs);self.assertEqual(result['active'],'smooth-v1')
            fresh=pin_profile(state);self.assertEqual(fresh['profiles'],{'shot-002':'smooth-v1','shot-003':'linear-v1'})
            self.assertEqual(pin_profile(dict(state,technical_skill_pin=pin)),pin)
            with self.assertRaises(ValueError):pin_profile(dict(state,technical_skill_contexts={'shot-002':'eased'}))
            with self.assertRaises(ValueError):pin_profile(dict(state,technical_skill_pin=pin,technical_skill_contexts={'shot-002':'slow_ease'}))
if __name__=='__main__':unittest.main()
