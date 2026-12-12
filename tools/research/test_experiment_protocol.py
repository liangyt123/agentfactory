import copy
import unittest
from experiment_protocol import compare, transfer_gate, compose


class ExperimentProtocolTest(unittest.TestCase):
    def setUp(self):
        self.obs=[[0.0],[1.0],[2.0],[3.0]]
        self.candidates={'baseline':[[0.5],[1.5],[2.5],[3.5]],'better':copy.deepcopy(self.obs)}
        self.ref='a'*64;self.tool='b'*64
        self.cases=[dict(input_sha256='c'*64,output_sha256='d'*64,tool_sha256=self.tool,frames=60,decoded_frames=60,max_error=2.0),
                    dict(input_sha256='e'*64,output_sha256='f'*64,tool_sha256=self.tool,frames=60,decoded_frames=60,max_error=3.0)]

    def comparison(self):
        return compare(self.obs,[0,2],[1,3],self.candidates,'baseline',.1,.2)

    def test_selection_uses_train_only(self):
        self.candidates['better'][1]=[20.0]
        r=self.comparison()
        self.assertEqual(r['selected'],'better')
        self.assertEqual(r['status'],'research_required')
        self.assertFalse(r['promotion_allowed'])

    def test_reject_split_overlap_and_nan(self):
        with self.assertRaises(ValueError):compare(self.obs,[0,2],[2,3],self.candidates,'baseline',.1,.2)
        self.candidates['better'][1]=[float('nan')]
        with self.assertRaises(ValueError):self.comparison()

    def test_reject_budget(self):
        self.candidates['extra']=self.obs
        with self.assertRaises(ValueError):compare(self.obs,[0,2],[1,3],self.candidates,'baseline',.1,.2,budget=2)

    def test_transfer_candidate_only(self):
        g=transfer_gate(self.comparison(),self.ref,self.tool,self.cases,8)
        self.assertEqual(g['status'],'experimental_skill_candidate')
        self.assertFalse(g['promotion_allowed'])
        self.cases[0]['decoded_frames']=59
        self.assertEqual(transfer_gate(self.comparison(),self.ref,self.tool,self.cases,8)['status'],'research_required')

    def test_reject_replayed_or_wrong_tool(self):
        with self.assertRaises(ValueError):transfer_gate(self.comparison(),self.ref,self.tool,[self.cases[0]]*2,8)
        self.cases[1]['tool_sha256']='0'*64
        with self.assertRaises(ValueError):transfer_gate(self.comparison(),self.ref,self.tool,self.cases,8)

    def test_composition(self):
        s=[dict(start=0,end=60,skill_sha256='a'*64),dict(start=60,end=120,skill_sha256='b'*64)]
        self.assertEqual(len(compose(s,120)),64)
        s[1]['start']=59
        with self.assertRaises(ValueError):compose(s,120)
        s[1]['start']=61
        with self.assertRaises(ValueError):compose(s,120)


if __name__=='__main__':unittest.main()
