import unittest
import numpy as np
from discover_template_patterns import HEIGHT, WIDTH
from measure_template_style import AUDIO_RATE, cue_coverage, mix_window, report_for, visual_window


class StyleMeasureTest(unittest.TestCase):
    def test_coarse_color_not_reduced_to_gray(self):
        red=np.zeros((3,HEIGHT,WIDTH,3),dtype=np.uint8);red[...,0]=255
        blue=np.zeros_like(red);blue[...,2]=255
        self.assertEqual(visual_window(red)["red_minus_blue_percentiles"],[1,1,1])
        self.assertEqual(visual_window(blue)["red_minus_blue_percentiles"],[-1,-1,-1])

    def test_overlapping_cues_not_double_counted(self):
        c=cue_coverage([(0,3,"x"),(1,4,"y"),(8,9,"z")],0,5)
        self.assertEqual(c,dict(overlapping_asr_cues=2,cue_fraction=.8))

    def test_no_audio_distinct_from_digital_silence(self):
        self.assertIsNone(mix_window(None))
        self.assertEqual(mix_window(np.zeros(AUDIO_RATE))["near_quiet_20ms_windows"],50)
        self.assertEqual(mix_window(np.ones(AUDIO_RATE)*.1)["near_quiet_20ms_windows"],0)

    def test_final_window_remains_in_report_with_unknown_audio(self):
        frames=np.zeros((15,HEIGHT,WIDTH,3),dtype=np.uint8)
        rows=report_for(frames,np.zeros(AUDIO_RATE),0,[(0,2,"x")],2)
        self.assertEqual([r["samples"] for r in rows],[12,3])
        self.assertEqual(rows[-1]["end_s"],2.5)
        self.assertIsNone(rows[-1]["audio"])


if __name__=="__main__":
    unittest.main()
