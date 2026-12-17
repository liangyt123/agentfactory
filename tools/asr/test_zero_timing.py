import unittest
from types import SimpleNamespace
from faster_whisper_asr import normalize_segments


def w(a, b, text, probability=.9):
    return SimpleNamespace(start=a, end=b, word=text, probability=probability)


def seg(words):
    return SimpleNamespace(start=0, end=1, text=''.join(x.word for x in words), words=words)


class ZeroTimingTest(unittest.TestCase):
    def test_merge_previous_boundary(self):
        words = [w(.1, .3, '甲'), w(.3, .3, '乙', .4), w(.3, .5, '丙')]
        result = normalize_segments([seg(words)], 1000)[0]['words']
        self.assertEqual(result, [{'start': .1, 'end': .3, 'text': '甲乙', 'probability': .4}, {'start': .3, 'end': .5, 'text': '丙', 'probability': .9}])

    def test_merge_following_boundary(self):
        words = [w(.1, .2, '甲'), w(.3, .3, '乙'), w(.3, .3, '丙', .2), w(.3, .5, '丁')]
        result = normalize_segments([seg(words)], 1000)[0]['words']
        self.assertEqual(result[1], {'start': .3, 'end': .5, 'text': '乙丙丁', 'probability': .2})

    def test_leading_zero(self):
        result = normalize_segments([seg([w(0, 0, '甲'), w(0, .2, '乙')])], 1000)[0]['words']
        self.assertEqual(result[0]['text'], '甲乙')
        self.assertEqual(result[0]['start'], 0)
        self.assertEqual(result[0]['end'], .2)

    def test_reject_unanchored_and_invalid(self):
        for words in [[w(.2, .1, '甲')], [w(.1, .2, '甲'), w(.2, .2, '乙', 1.1)]]:
            with self.subTest(words=words), self.assertRaises(ValueError):
                normalize_segments([seg(words)], 1000)

    def test_unanchored_zero_word_falls_back_to_measured_segment(self):
        segment = seg([w(.1, .2, '甲'), w(.46, .46, 'S.'), w(.56, .64, '案')])
        result = normalize_segments([segment], 1000)[0]
        self.assertEqual((result['start'], result['end'], result['text']), (0, 1, '甲S.案'))
        self.assertEqual(result['words'], [])
        self.assertTrue(result['word_timing_fallback'])

    def test_zero_duration_only_word_uses_segment_timing(self):
        result = normalize_segments([seg([w(.3, .3, '甲')])], 1000)[0]
        self.assertEqual(result['words'], [])
        self.assertTrue(result['word_timing_fallback'])


if __name__ == '__main__':
    unittest.main()
