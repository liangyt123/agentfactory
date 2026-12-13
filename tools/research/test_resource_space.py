import sys, unittest
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parents[1]/'video'))
import director_resource_space as r

class ResourceSpaceTest(unittest.TestCase):
    def setUp(self):
        self.experiences=[{'id':x} for x in ('persistent_anchor_layers','depth_and_stack','motion_metric_regression')]
    def test_evidence_changes_space(self):
        self.assertEqual(r.distill(587,438,self.experiences)[1]['id'],1350)
        self.assertNotEqual(r.distill(587,438,self.experiences),r.distill(600,500,self.experiences))
    def test_bounded_and_no_unknown_code(self):
        self.assertEqual(r.distill(5000,0,self.experiences)[1]['id'],1800)
        for x in (1000,1351,1801,20000,False):
            with self.assertRaises(ValueError):r.decode(x)
        self.assertEqual(r.decode(11350),(1,1350))
    def test_retrieval_controls_candidates(self):
        geometry=r.distill(587,438,[x for x in self.experiences if x["id"]!="persistent_anchor_layers"])
        self.assertEqual([x["id"] for x in geometry],[11000])
        particle=r.distill(587,438,[x for x in self.experiences if x["id"]!="depth_and_stack"])
        self.assertEqual([x["id"] for x in particle],[1350])
        with self.assertRaises(ValueError):r.distill(587,438,[{"id":"motion_metric_regression"}])
    def test_missing_experience_fails(self):
        with self.assertRaises(ValueError):r.distill(587,438,[])

if __name__=='__main__':unittest.main()
