import unittest
from portrait_similarity import compare,markdown
from template_direction import digest

class Comparison(unittest.TestCase):
    def test_clock_and_missing_data(self):
        p=dict(pin="sample",layouts={"host":{"pct":50},"dark":{"pct":50}})
        plan=dict(pin="sample",profile=digest(p),shots=[dict(layout="dark",start=0,end=1000,return_to_host=250)])
        d=compare(p,plan,{})
        self.assertEqual(d["overlap_pct"],75)
        self.assertIsNone(d["reference_seconds"])
        self.assertIn("未核验",markdown(d))
        p["pin"]="other"
        with self.assertRaises(ValueError):
            compare(p,plan,{})
