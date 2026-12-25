import unittest
from portrait_speech_review import compare,semantic,original_samples
import subprocess
import tempfile
import json
from pathlib import Path
from release_verified import checksum
from template_direction import digest


class SpeechReview(unittest.TestCase):
    def test_aac_prefix_has_exact_sample_count_and_short_input_blocks(self):
        with tempfile.TemporaryDirectory() as folder:
            audio=Path(folder)/"a.m4a"
            subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i",
                            "sine=sample_rate=48000:duration=1.2",str(audio)],check=True)
            self.assertEqual(len(original_samples(audio,30)),64000)
            with self.assertRaisesRegex(ValueError,"incomplete"):
                original_samples(audio,60)

    def test_decimal_is_not_punctuation(self):
        row=compare([[0,1200,"2.6倍"]],[],[[0,1000,"26倍"]],[])[0]
        self.assertFalse(row["matched"])
        self.assertEqual(row["numeric"],[["2.6倍"],["26倍"]])

    def test_bounded_correction_and_replay(self):
        with tempfile.TemporaryDirectory() as folder:
            p=Path(folder)/"fixture"
            p.write_bytes(b"fixture")
            cues=[[0,1000,"30亿美元"]]
            r=dict(rows=compare(cues,[],[],[]),aligned_audio=checksum(p),words=checksum(p),
                   caption_digest=digest(cues))
            out=p.parent/(digest(r)+".review.json")
            out.write_text(json.dumps(r))
            cfg=dict(private=folder,captions=cues,audio=str(p),diagnostic_words=str(p))
            def host(q):
                v=json.loads(q["task"]["instruction"].split("示例：")[1])
                v.pop("id")
                v["nonce"]=q["nonce"]
                v["result"][0]["reason"]="金额需要复听"
                if not q["retry_reason"]:
                    v["result"][0].update(action="suggest",suggestion="3亿美元")
                return v
            answer=semantic(cfg,out,host)
            self.assertEqual(answer[0]["action"],"listen")
            self.assertEqual(semantic(cfg,out,None),answer)
            p.write_bytes(b"changed")
            with self.assertRaises(ValueError):
                semantic(cfg,out,None)

    def test_missing_numbers_and_names_never_approve(self):
        cues=[[0,500,"甲公司"],[500,1000,"30亿美元"],[1000,1500,"随后"]]
        rows=compare(cues,[[1010,1200,"随",.3]],[[0,450,"甲公司"],[450,600,"3亿美元"]],["甲公司"])
        self.assertEqual(len(rows),3)
        self.assertTrue(rows[0]["matched"])
        self.assertFalse(rows[0]["flagged"])
        self.assertEqual(rows[1]["numeric"],[["30亿美元"],["3亿美元"]])
        self.assertFalse(rows[2]["matched"])
        self.assertEqual({r["status"] for r in rows},{"unverified"})
