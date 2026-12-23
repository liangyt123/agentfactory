import unittest
import numpy as np
from narrative import short_losses, voice_events
from render import guard_splices


class SpeechContinuity(unittest.TestCase):
    def test_silence_between_phrases_is_not_missing_audio(self):
        x = np.ones(12000) * .06
        x[3000:6600] = 0
        events = voice_events(x)
        self.assertEqual([e["kind"] for e in events], ["check_tail", "check_onset"])

    def test_inherited_gap_even_if_mix_matches(self):
        x = np.ones(12000) * .06
        x[3000:3600] = 0
        self.assertIn(dict(ms=250, duration_ms=50, kind="digital_gap"), voice_events(x))
        self.assertEqual(short_losses(x, x), [])

    def test_music_masks_short_loss(self):
        x = np.random.default_rng(42).normal(0, .1, 12000)
        y = x + np.sin(np.arange(len(x))) * .01
        self.assertFalse(short_losses(x, y))
        y[4800:5400] -= x[4800:5400]
        self.assertGreater(np.corrcoef(x, y)[0, 1], .95)
        self.assertEqual(short_losses(x, y), [[400, 450]])

    def test_retained_sides_only(self):
        x = np.zeros(48000)
        x[16000:32000] = .08
        guard_splices(x, [(10, 20)])
        for i in (15520, 32000):
            y = x.copy()
            y[i:i+480] = .04
            with self.assertRaisesRegex(ValueError, "unsafe retained speech"):
                guard_splices(y, [(10, 20)])
