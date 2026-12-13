import unittest
from layer_program import valid,positions,PROGRAM
from verify_layers import check_rows
from director_runtime import safe_repair
class TestLayer(unittest.TestCase):
    def test_semantic_binding(self):
        s=dict(scene_program=PROGRAM,mode='ai-stack',start=0,end=100,source_excerpt='2.5D和3D堆叠')
        self.assertTrue(valid(s)); self.assertFalse(valid(dict(s,source_excerpt='2.5D'))) ; self.assertFalse(valid(dict(s,end=40)))
    def test_anchor(self):
        a,b,_=positions(0,100);x,y,_=positions(99,100);self.assertEqual(a,x);self.assertGreater(y-b,60)
    def test_reject_static(self):
        rows=[{'measurement':{'moving':{'y':280},'anchor':{'y':380}}}]*5;self.assertFalse(check_rows(rows)[0])
    def test_reject_missing(self):self.assertFalse(check_rows([{'measurement':None}])[0])
    def test_reject_global_motion(self):
        rows=[{'measurement':{'moving':{'y':280+i*15},'anchor':{'y':380+i*15}}} for i in range(5)];self.assertFalse(check_rows(rows)[0])
    def test_required_program_not_silently_removed(self):
        p={"shots":[{"mode":"ai-stack","scene_program":PROGRAM}]}
        new,changed=safe_repair(p,[{"kind":"shots","id":1}]);self.assertEqual(new,p);self.assertFalse(changed)
    def test_accept_independent(self):
        rows=[{'measurement':{'moving':{'y':280+i*15},'anchor':{'y':380}}} for i in range(5)];self.assertTrue(check_rows(rows)[0])
if __name__=='__main__':unittest.main()
