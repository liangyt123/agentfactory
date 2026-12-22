import unittest
import numpy as np
from auto import face_box, safe_trims, captions, focus, check_coverage


class Tests(unittest.TestCase):
    def test_missing_opening(self):
        speech = np.full(4 * 16000, 0.1)
        with self.assertRaises(ValueError):
            check_coverage([dict(start=3, end=4)], speech)
        check_coverage([dict(start=0, end=4)], speech)
        check_coverage([dict(start=3, end=4)], np.zeros_like(speech))

    def test_center(self):
        left, top, size = face_box([(270, 460, 220), (271, 458, 220), (400, 512, 168)])
        self.assertAlmostEqual((460 - top) / size, 0.47, delta=0.01)
        self.assertGreaterEqual(left, 0)
        self.assertLessEqual(left + size, 544)

    def test_silence(self):
        samples = np.zeros(120 * 1600)
        samples[: 30 * 1600] = 0.1
        samples[60 * 1600 :] = 0.1
        self.assertEqual(safe_trims([], 120, samples), [[34, 55]])
        self.assertEqual(safe_trims([dict(start=1, end=2)], 120, samples), [])

    def test_text(self):
        cues = captions(
            [
                dict(text="產能", start=0, end=0.5),
                dict(text="逼近94%", start=0.5, end=1),
            ],
            30,
        )
        self.assertEqual(cues, [[0, 30, "产能逼近94%"]])
        self.assertEqual(focus("增长12.3%"), "增长12.3%")


if __name__ == "__main__":
    unittest.main()
