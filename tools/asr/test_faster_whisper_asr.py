import unittest
from types import SimpleNamespace
from faster_whisper_asr import normalize_segments, to_srt


class ASRContractTest(unittest.TestCase):
    def test_matching_transcript_and_srt(self):
        word = SimpleNamespace(start=0.1, end=0.6, word="兔子", probability=0.9)
        segment = SimpleNamespace(start=0.1, end=0.8, text="兔子 念经", words=[word])
        result = normalize_segments([segment], 1000)
        self.assertEqual(result[0]["words"][0]["probability"], 0.9)
        self.assertIn("00:00:00,100 --> 00:00:00,800", to_srt(result))
        self.assertIn("兔子 念经", to_srt(result))

    def test_reject_overlap(self):
        a = SimpleNamespace(start=0.1, end=0.8, text="one", words=[])
        b = SimpleNamespace(start=0.5, end=0.9, text="two", words=[])
        with self.assertRaises(ValueError):
            normalize_segments([a, b], 1000)


if __name__ == "__main__":
    unittest.main()
