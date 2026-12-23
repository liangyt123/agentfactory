import unittest
import numpy as np
from auto import retry_speech
from render import condition_voice


class SpeechRetry(unittest.TestCase):
    def setUp(self):
        self.voice = np.full(96000,.04,dtype=np.float32)
        self.voice[43200:52800] = 0
        self.voice[52800:] = .12

    def test_restore_and_balance_once(self):
        repairs,cuts = retry_speech([1000,1001],[[1,2],[28,32]],[["join",1067]],self.voice)
        self.assertEqual(cuts,[[1,2]])
        self.assertEqual(repairs,[["level_down",1100]])
        out = condition_voice(self.voice,cuts,repairs)
        np.testing.assert_array_equal(out[:52800],self.voice[:52800])
        np.testing.assert_array_equal(out[61440:],self.voice[61440:])
        self.assertTrue(.09 < out[52800] < .11)

    def test_protected_and_no_gap(self):
        self.assertEqual(retry_speech([1000],[[28,32]],[],self.voice,(950,1200)),([],[[28,32]]))
        self.assertEqual(retry_speech([1000],[],[],abs(self.voice)+.04),([],[]))

    def test_peak_guard(self):
        self.voice *= -1
        self.voice[52800:] = -.02
        self.voice[60300] = -.95
        cues,_ = retry_speech([1000],[],[],self.voice)
        self.assertEqual(cues,[["level_up",1100]])
        self.assertLessEqual(np.max(abs(condition_voice(self.voice,[],cues))),.960001)
