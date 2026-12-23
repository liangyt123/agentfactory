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

    def test_subframe_join_requires_quiet_valley_and_preserves_sync(self):
        from render import condition_voice
        x = np.zeros(48000, dtype='f')
        x[32000:] = .07
        cuts = [(10,20)]
        cue = [["join",667]]
        with self.assertRaisesRegex(ValueError, "no safe"):
            condition_voice(x,cuts,cue)
        x[32250:32400] = 0
        y = condition_voice(x,cuts,cue)
        guard_splices(y,cuts)
        self.assertEqual(len(y),len(x))
        np.testing.assert_array_equal(x[32960:],y[32960:])
        self.assertGreater(x[32000],.05)

    def test_reject_stale_onset(self):
        from render import condition_voice
        with self.assertRaisesRegex(ValueError, "unconfirmed"):
            condition_voice(np.ones(48000)*.05, [], [["onset",500]])

    def test_feedback_requires_matching_recording_and_quiet_audio(self):
        import auto, os, json, tempfile
        from pathlib import Path
        from unittest.mock import patch
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp)/"plan.json"
            path.write_text(json.dumps(dict(source="one",reason="pause",
                repairs=[["onset",200]],quiet_trims=[[8,10]])))
            info = dict(source="one",frames=30)
            events = [dict(kind="check_onset",ms=200)]
            with patch.dict(os.environ,AF_SPEECH_PLAN=str(path),AF_SPEECH_PIN=auto.sha(path)):
                self.assertEqual(auto.speech_plan(info,events,[],[],np.zeros(48000))[1],[[8,10]])
                with self.assertRaises(ValueError):
                    auto.speech_plan(info,events,[],[],np.ones(48000))
                with self.assertRaises(ValueError):
                    auto.speech_plan(dict(source="two"),events,[],[],np.zeros(48000))
                with self.assertRaises(ValueError):
                    auto.speech_plan(info,[],[],[],np.zeros(48000))

    def test_auto_taper_isolated_only(self):
        from auto import edge_plan
        from render import condition_voice
        a = np.zeros(48000,dtype='f')
        a[24000:30000] = .08
        events = [dict(kind="check_onset",ms=500)]
        cues = edge_plan(events,[],a)
        self.assertEqual(cues,[["onset",500]])
        changed = condition_voice(a,[],cues)
        self.assertTrue(0 < changed[24000] < a[24000])
        np.testing.assert_array_equal(changed[25200:],a[25200:])
        self.assertFalse(edge_plan(events,[(14,15)],a))
        self.assertFalse(edge_plan(events,[],a,[490,520]))
        self.assertFalse(edge_plan(events+[dict(kind="check_tail",ms=525)],[],a))
