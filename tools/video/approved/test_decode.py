import json
import hashlib
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import sys
import numpy as np
from review import histogram_contrast, main


class TestFused(unittest.TestCase):
    def test_percentiles(self):
        rng=np.random.default_rng(42)
        for size in (2,25,100,500,50096):
            for _ in range(25):
                roi=rng.integers(0,256,size,dtype=np.uint8)
                got=histogram_contrast(np.bincount(roi,minlength=256), size)
                self.assertAlmostEqual(got,np.percentile(roi,99.8)-np.percentile(roi,10),places=10)

    def test_proof(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp)
            (root/"project.json").write_text("{}")
            pin=hashlib.sha256(b"{}").hexdigest()
            movie=root/"candidate.mp4"
            movie.write_bytes(b"test")
            receipt=dict(project=pin,sha256=hashlib.sha256(b"test").hexdigest(),frames=7)
            (root/"verification.json").write_text(json.dumps(receipt))
            report=dict(decoded=7,sampled=2,failures=[])
            proof=root/"decode-proof.json"
            proof.write_text(json.dumps(dict(verification=receipt,report=report)))
            with patch.object(sys,"argv",["test","decoded",tmp,pin,hashlib.sha256(proof.read_bytes()).hexdigest()]):
                main()
                self.assertEqual(json.loads((root/"decoded.json").read_bytes()),report)
                movie.write_bytes(b"edited")
                with self.assertRaises(ValueError):
                    main()
                proof.write_text("{}")
                with self.assertRaises(ValueError):
                    main()
                proof.unlink()
                with self.assertRaises(ValueError):
                    main()


class RetimedCache(unittest.TestCase):
    def test_project_deletions_across_keys(self):
        from render import retained_gops
        old = list(range(60))
        new = [i for i in old if not 17 <= i < 22]
        offsets, changed = retained_gops([0,20,40],old,new,old,new)
        self.assertEqual(offsets, {0:0,20:17,40:35})
        self.assertEqual(changed, {0:(0,17),20:(17,35)})
        with self.assertRaises(ValueError):
            retained_gops([0,20,40],new,old,new,old)
        with self.assertRaises(ValueError):
            retained_gops([0,20,40],old,old[20:],old,old[20:])

    def test_redraw_without_retiming(self):
        from render import retained_gops
        old = list(range(30))
        new = old.copy()
        new[18] = -1
        self.assertEqual(retained_gops([0,10,20],old,old,old,new)[1],{10:(10,20)})
