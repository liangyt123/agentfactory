import base64
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
import unittest

from PIL import Image

from hook_scene_return import ASSET_SCHEMA, Cue, Illustration, OP, TOPIC, make_plan, verified_illustrations
from render_hook_scene_return import avatar_overlay

SRC = hashlib.sha256(b"simulated bare input bytes for CLI binding test").hexdigest()
PIC = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8"
                       "/x8AAwMCAO+aX6sAAAAASUVORK5CYII=")
SHA = hashlib.sha256(PIC).hexdigest()
ILLUSTRATION = Illustration(
    "operator-unit-test", SHA, "example.png", "https://example.invalid/illustration",
    "owned-original", "Synthetic unit test illustration receipt (no release rights claim)",
)
POSITIVE = [
    Cue(0, 104, "四十万亿美元的美债，等于金融危机要来了吗？"),
    Cue(111, 204, "看到这么大的数字，很容易只盯着债务总额。"),
    Cue(213, 320, "但总额有多大，和究竟是谁在持有，是两回事。"),
    Cue(335, 432, "先别急着下结论，翻开同一张美债账本。"),
]
# Taken from the independently observed two contrasts, in order. These time
# ranges are deliberately normalized, not frame coordinates in the template.
LATER_AMOUNT = [
    Cue(0, 76, "美国这40万亿的问题。"),
    Cue(79, 160, "其实一直都不在欠了多少这几个字上。"),
    Cue(165, 256, "真正在变的是另一件事。"),
    Cue(260, 340, "而且很少有人讲清楚。"),
]
ORDINARY_LIST = [
    Cue(0, 78, "有外汇管制，有额度。"),
    Cue(81, 149, "开不了美国的银行账户。"),
    Cue(152, 226, "去黑市换现钞。"),
    Cue(230, 312, "还得担心收到的假的。"),
]


def cue_json(rows):
    # Choice of milliseconds folded into a sample receipt is fixture metadata,
    # unrelated to any template timeline.
    return dict(source_sha256=SRC, sample_rate=48000,
                utterances=[dict(voice_start_sample=c.start*1600, voice_end_sample=c.end*1600,
                                 text=c.text) for c in rows])


def manifest():
    return dict(schema=ASSET_SCHEMA, illustrations=[dict(
        id=ILLUSTRATION.id, sha256=SHA, filename=ILLUSTRATION.filename,
        source_url=ILLUSTRATION.source_url, license=ILLUSTRATION.license,
        attribution=ILLUSTRATION.attribution, topic=TOPIC, review="approved",
        role="non_evidentiary_illustration")])


class HookContract(unittest.TestCase):
    def test_positive_move_is_named_and_grounded(self):
        plan = make_plan(POSITIVE, SRC, 450, [ILLUSTRATION])
        self.assertEqual(OP, plan["decision"])
        self.assertFalse(plan["promotion_allowed"])
        shots = plan["shots"]
        self.assertEqual([
            (0, 111, "keep_host"), (111, 213, "illustrative_backdrop"),
            (213, 335, "live_host_over_same_backdrop"), (335, 450, "keep_host"),
        ], [(s["start"], s["end"], s["op"]) for s in shots])
        self.assertEqual(shots[1]["asset"], shots[2]["asset"])
        self.assertEqual(SRC, shots[2]["overlay"]["media_sha256"])
        self.assertEqual("same_source_frame", shots[2]["overlay"]["sample"])
        self.assertEqual("circle", shots[2]["overlay"]["shape"])

    def test_real_repeated_amount_and_list_do_not_trigger_at_start_or_in_body(self):
        for negative in (LATER_AMOUNT, ORDINARY_LIST):
            for shift in (0, 350):
                with self.subTest(negative=negative[0].text, shift=shift):
                    rows = [Cue(c.start+shift, c.end+shift, c.text) for c in negative]
                    run = make_plan(rows, SRC, 800, [ILLUSTRATION])
                    self.assertEqual([dict(start=0, end=800, op="keep_host")], run["shots"])

    def test_same_words_in_an_explicit_reading_list_do_not_trigger(self):
        cues = POSITIVE[:1] + [
            Cue(111, 204, "我只读目录：只盯着债务总额。"),
        ] + POSITIVE[2:]
        self.assertEqual("declared_reading_list_or_no_analysis",
                         make_plan(cues, SRC, 450, [ILLUSTRATION])["reason"])

    def test_no_verified_asset_ambiguous_assets_and_single_rhetorical_question_hold(self):
        self.assertEqual("missing_or_ambiguous_verified_topic_asset",
                         make_plan(POSITIVE, SRC, 450, [])["reason"])
        self.assertEqual("missing_or_ambiguous_verified_topic_asset",
                         make_plan(POSITIVE, SRC, 450, [ILLUSTRATION]*2)["reason"])
        self.assertEqual("incomplete_opening_unit",
                         make_plan(POSITIVE[:1], SRC, 450, [ILLUSTRATION])["reason"])

    def test_bad_cue_order_does_not_result_in_inverted_states(self):
        cues = POSITIVE[:1] + [Cue(90, 204, POSITIVE[1].text)] + POSITIVE[2:]
        self.assertEqual("discontinuous_opening_unit", make_plan(cues, SRC, 450, [ILLUSTRATION])["reason"])

    def test_cli_input_bindings_and_fresh_output(self):
        entry = Path(__file__).with_name("hook_scene_return.py")
        with TemporaryDirectory() as td:
            d = Path(td)
            (d/"bare.mp4").write_bytes(b"simulated bare input bytes for CLI binding test")
            (d/"example.png").write_bytes(PIC)
            (d/"voice.json").write_text(json.dumps(cue_json(POSITIVE)), encoding="utf-8")
            (d/"assets.json").write_text(json.dumps(manifest()), encoding="utf-8")
            args = [sys.executable, "-B", str(entry), "--source", "bare.mp4", "--duration-frames", "450",
                    "--narration", "voice.json", "--assets", "assets.json", "--asset-dir", ".", "--out", "plan.json"]
            run = subprocess.run(args, cwd=d, text=True, capture_output=True)
            self.assertEqual(0, run.returncode, run.stderr)
            p = d/"plan.json"
            frozen = p.read_bytes()
            self.assertEqual(OP, json.loads(frozen)["decision"])
            run = subprocess.run(args, cwd=d, text=True, capture_output=True)
            self.assertNotEqual(0, run.returncode)
            self.assertEqual(frozen, p.read_bytes())

    def test_untrusted_asset_fails_closed(self):
        with TemporaryDirectory() as td:
            d = Path(td)
            p = d/"example.png"
            p.write_bytes(PIC)
            with self.assertRaisesRegex(ValueError, "explicitly denied"):
                verified_illustrations(manifest(), d, {SHA})
            wrong_role = manifest()
            wrong_role["illustrations"][0]["role"] = "factual_exhibit"
            self.assertEqual([], verified_illustrations(wrong_role, d, set()))
            p.write_bytes(b"tampered content")
            with self.assertRaisesRegex(ValueError, "did not verify"):
                verified_illustrations(manifest(), d, set())
            outside = d/"other.png"
            outside.write_bytes(PIC)
            p.unlink()
            p.symlink_to(outside)
            with self.assertRaisesRegex(ValueError, "unsafe"):
                verified_illustrations(manifest(), d, set())

    def test_procedural_asset_requires_its_exact_origin(self):
        with TemporaryDirectory() as td:
            d = Path(td)
            (d/"example.png").write_bytes(PIC)
            origin = d/"illustration-origin.py"
            origin.write_bytes(b"# original procedural unit fixture\n")
            local = manifest()
            local["illustrations"][0]["source_url"] = (
                "local-procedural:sha256:"+hashlib.sha256(origin.read_bytes()).hexdigest()
            )
            self.assertEqual(1, len(verified_illustrations(local, d, set())))
            origin.write_bytes(b"# substituted source\n")
            with self.assertRaisesRegex(ValueError, "matching procedural source"):
                verified_illustrations(local, d, set())

    def test_avatar_motion_only_replaces_circle_and_uses_current_host(self):
        overlay = make_plan(POSITIVE, SRC, 450, [ILLUSTRATION])["shots"][2]["overlay"]
        plate = Image.new("RGB", (576, 1024), "#122b30")
        a, b, seam = plate.copy(), plate.copy(), plate.copy()
        avatar_overlay(a, Image.new("RGB", plate.size, "#f2daab"), overlay, 30)
        avatar_overlay(b, Image.new("RGB", plate.size, "#70bfce"), overlay, 31)
        avatar_overlay(seam, Image.new("RGB", plate.size, "#f2daab"), overlay, 0)
        outside = (45, 50)
        self.assertEqual(plate.getpixel(outside), a.getpixel(outside))
        self.assertEqual(a.getpixel(outside), b.getpixel(outside))
        self.assertEqual((242,218,171), a.getpixel((288,394)))
        self.assertEqual((112,191,206), b.getpixel((288,394)))
        self.assertNotEqual(a.tobytes(), seam.tobytes())


if __name__ == "__main__":
    unittest.main()
