import copy
import unittest
from external_agent import apply_response, RESPONSE


class ExternalAgentTest(unittest.TestCase):
    def setUp(self):
        self.h = 'a'*64
        self.plan = dict(shots=[dict(start=0,end=100,cue=1,source_excerpt='one',shot_id='shot-001',
                                    mode='image_pip',label='label',number='',transition='cut'),
                               dict(start=100,end=200,cue=2,source_excerpt='two',shot_id='shot-002',
                                    mode='person',label='next',number='',transition='cut')])
        self.request = dict(shots=[dict(shot=1,frame=50,image_sha256='b'*64,pixel_status='matched'),
                                   dict(shot=2,frame=150,image_sha256='c'*64,pixel_status='matched')],pixel_gate=dict(failures=[]))
        self.response = dict(schema=RESPONSE,request_sha256=self.h,reviewer='external',
            items=[dict(shot=s['shot'],frame=s['frame'],image_sha256=s['image_sha256'],decision='accept_sample',action='none',reason='visible') for s in self.request['shots']])

    def apply(self):
        return apply_response(self.plan,self.request,self.h,self.response)

    def test_accept_never_promotes(self):
        new, receipt=self.apply()
        self.assertEqual(new,self.plan)
        self.assertEqual(receipt['status'],'sampled_agent_review_passed_not_release')
        self.assertFalse(receipt['promotion_allowed'])

    def test_repair_retains_timing_and_source(self):
        self.response['items'][0].update(decision='repair',action='presenter')
        self.response['items'][1].update(decision='repair',action='clear_overlay')
        old=copy.deepcopy(self.plan)
        new,receipt=self.apply()
        self.assertEqual(self.plan,old)
        self.assertEqual(receipt['changed_shots'],[1,2])
        self.assertEqual(receipt['status'],'review_or_rerender_required')
        for a,b in zip(old['shots'],new['shots']):
            for k in ('start','end','cue','source_excerpt','shot_id'):
                self.assertEqual(a[k],b[k])
            self.assertEqual(b['label'],'')
            self.assertEqual(b['mode'],'person')

    def test_unknown_blocks(self):
        self.response['items'][1]['decision']='uncertain'
        _,receipt=self.apply()
        self.assertEqual(receipt['uncertain_shots'],[2])
        self.assertEqual(receipt['status'],'review_or_rerender_required')

    def test_failed_pixel_cannot_be_overridden(self):
        self.request['shots'][0]['pixel_status']='review_required'
        self.request['pixel_gate']['failures']=[dict(kind='shots',id=1)]
        with self.assertRaises(ValueError):self.apply()

    def test_identity_schema_and_missing_rejected(self):
        for edit in (lambda r:r.update(request_sha256='0'*64),lambda r:r['items'].pop(),
                     lambda r:r['items'].__setitem__(1,copy.deepcopy(r['items'][0])),
                     lambda r:r['items'][0].update(frame=51),lambda r:r['items'][0].update(image_sha256='0'*64),
                     lambda r:r['items'][0].update(start=3),lambda r:r['items'][0].update(decision='repair',action='replace_audio'),
                     lambda r:r['items'][0].update(decision='uncertain',action='presenter'),
                     lambda r:r['items'][1].update(decision='repair',action='presenter')):
            old=copy.deepcopy(self.response)
            edit(self.response)
            with self.assertRaises(ValueError):self.apply()
            self.response=old


if __name__=='__main__':unittest.main()
