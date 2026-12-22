import unittest
from pathlib import Path
import tempfile
import numpy as np
from render import make_stem, verify_mix
from unittest.mock import patch


class AudioTests(unittest.TestCase):
    def test_preview_has_full_mix_timing(self):
        cues = [[29, "sweep", -23, 1], [41, "hit", -20, 1.2]]
        full = make_stem(cues, 0, 150)
        part = make_stem(cues, 30, 120)
        np.testing.assert_array_equal(full[48000:], part)
        self.assertGreater(float(np.max(abs(part))), 0.09)

    def test_voice_only_cannot_pass_effect_check(self):
        stem = make_stem([[0, "tick", -30, 1]], 0, 30)
        voice = np.full_like(stem, 0.1)
        with tempfile.TemporaryDirectory() as tmp, patch("render.pcm", return_value=voice):
            root = Path(tmp)
            (voice + stem).tofile(root / "mix.f32")
            with self.assertRaisesRegex(ValueError, "missing effects"):
                verify_mix("movie.mp4", stem, root)

    def test_invalid_level(self):
        with self.assertRaises(ValueError):
            make_stem([[0, "hit", 0, 1]], 0, 30)


if __name__ == "__main__":
    unittest.main()
