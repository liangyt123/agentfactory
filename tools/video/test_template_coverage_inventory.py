import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from template_coverage_inventory import SCHEMAS, build_report


SOURCE = "a" * 64
ASR = "b" * 64


class CoverageInventoryTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.discovery = dict(schema=SCHEMAS["discovery"], source_sha256=SOURCE,
                              analysis_rate=6, analyzed_samples=12, discovery_seconds=40,
                              changed_events=3, quiet_controls=2, asr_sha256=ASR,
                              candidates=[dict(trigger="unknown", recipe_status="not_executable",
                                               train_examples=[dict(cue_relation="inside_cue")])])

    def write(self, name, doc):
        path = self.root / f"{name}.json"
        path.write_text(json.dumps(doc), encoding="utf-8")
        return path

    @staticmethod
    def style():
        quant = [0.1, 0.2, 0.3]
        visual = dict(luma_percentiles=quant, saturation_range_percentiles=quant,
                      red_minus_blue_percentiles=quant, sampled_luma_span_percentiles=quant,
                      adjacent_rgb_delta_each_height_quartile=[quant] * 4)
        mix = dict(rms_dbfs_percentiles=[-38, -18, -10], peak_dbfs=-5)
        return dict(schema=SCHEMAS["style"], source_sha256=SOURCE, asr_sha256=ASR,
                    visual_sample_hz=6, sample_seconds=2.0,
                    windows=[dict(start_s=0, end_s=2, samples=12, visual=visual, audio=mix,
                                  asr=dict(overlapping_asr_cues=2, cue_fraction=0.6))])

    def test_discovery_digest_and_unknowns_are_not_inferred(self):
        source = self.write("discovery", self.discovery)
        r = build_report(source)
        self.assertEqual(r["scope"], "research_only")
        self.assertEqual(r["inputs"]["discovery"]["json_sha256"], hashlib.sha256(source.read_bytes()).hexdigest())
        axes = r["axes"]
        self.assertEqual(set(axes), {"semantic", "spatial", "color", "captions", "audio", "rhythm"})
        self.assertEqual(axes["color"]["status"], "unknown")
        self.assertEqual(axes["semantic"]["status"], "unknown")
        self.assertEqual(axes["audio"]["status"], "unknown")
        self.assertEqual(axes["spatial"]["items"]["regional_rgb_change"]["status"], "measured")
        cue = axes["captions"]["items"]["cue_context"]
        self.assertEqual(cue["status"], "partial")
        self.assertEqual(cue["evidence"][-1]["pointer"], "/candidates/0/train_examples/0/cue_relation")
        self.assertNotIn(str(source), json.dumps(r))

    def test_selected_notes_and_anchor_data_have_partial_scope(self):
        middle = dict(schema=SCHEMAS["middle"], source={"reference_sha256": SOURCE},
                      coverage={"target_seconds": [0, 2]}, observations=[
                          {"visual_identity": "private role note", "semantic_before": "hypothesis", "motion": [1]}])
        audio = dict(schema=SCHEMAS["audio"], source_sha256=SOURCE, audio={
            "decoded_duration_seconds": 2, "decoded_stereo_s16le_sha256": "d" * 64,
            "codec_packet_count": 20, "codec_presentation_discontinuities": [],
        }, anchors=[{"levels": [{"before_rms_dbfs": -13, "after_rms_dbfs": -12}]}])
        r = build_report(self.write("discovery", self.discovery), middle=self.write("middle", middle),
                         audio=self.write("audio", audio))
        semantic = r["axes"]["semantic"]["items"]
        self.assertEqual(semantic["triggers"]["status"], "partial")
        self.assertEqual(semantic["source_rights"]["status"], "unknown")
        self.assertNotIn("private role note", json.dumps(r))
        self.assertEqual(r["axes"]["audio"]["items"]["mix"]["status"], "partial")
        self.assertEqual(r["observations"]["audio"]["presentation_discontinuities"], 0)

    def test_style_coverage_does_not_certify_assets_music_or_captions(self):
        r = build_report(self.write("discovery", self.discovery), style=self.write("style", self.style()))
        self.assertEqual(r["observations"]["style"], {"windows": 1, "audio_windows": 1, "asr_windows": 1})
        self.assertEqual(r["axes"]["color"]["items"]["palette"]["status"], "partial")
        self.assertEqual(r["axes"]["color"]["items"]["contrast"]["status"], "partial")
        for item in ("carrier", "music", "sound_effects"):
            self.assertEqual(r["axes"]["audio"]["items"][item]["status"], "unknown")
        self.assertEqual(r["axes"]["captions"]["items"]["on_screen"]["status"], "unknown")

    def test_style_without_audio_or_asr_keeps_those_unknown(self):
        self.discovery["asr_sha256"] = None
        s = self.style()
        s["asr_sha256"] = None
        s["windows"][0]["asr"] = s["windows"][0]["audio"] = None
        r = build_report(self.write("discovery", self.discovery), style=self.write("style", s))
        self.assertEqual(r["axes"]["captions"]["status"], "unknown")
        self.assertEqual(r["axes"]["audio"]["status"], "unknown")

    def test_rejects_mismatched_provenance_and_incomplete_clock(self):
        source = self.write("discovery", self.discovery)
        for overrides, error in [({"source_sha256": "e" * 64}, "source digest mismatch"),
                                 ({"asr_sha256": "e" * 64}, "ASR input digest mismatch"),
                                 ({"sample_seconds": 3}, "sample clock"),
                                 ({"schema": "unregistered"}, "unsupported observation schema")]:
            with self.subTest(overrides=overrides), self.assertRaisesRegex(ValueError, error):
                build_report(source, style=self.write("style", dict(self.style(), **overrides)))
        s = self.style()
        s["windows"][0].update(samples=6, end_s=1)
        with self.assertRaisesRegex(ValueError, "do not cover sample span"):
            build_report(source, style=self.write("style", s))

    def test_rejects_claim_of_executable_rule(self):
        self.discovery["candidates"][0]["recipe_status"] = "ready"
        with self.assertRaisesRegex(ValueError, "research-only pattern candidates"):
            build_report(self.write("discovery", self.discovery))

    def test_cli_emits_json_without_mutating_inputs(self):
        source = self.write("discovery", self.discovery)
        before = source.read_bytes()
        p = subprocess.run([sys.executable, "-B", str(Path(__file__).with_name("template_coverage_inventory.py")),
                            "--discovery", str(source)], check=True, capture_output=True, text=True)
        self.assertEqual(json.loads(p.stdout)["observations"]["candidate_patterns"], 1)
        self.assertEqual(source.read_bytes(), before)
        self.assertEqual(list(self.root.iterdir()), [source])


if __name__ == "__main__":
    unittest.main()
