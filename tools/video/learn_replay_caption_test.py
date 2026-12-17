"""Checks both complete full-context editing and conservative risk guards."""
import json
import unittest
from unittest.mock import patch

from learn_replay_caption import (
    VOICE, RESPONSE, amounts, apply, digest, encode, frozen,
    guard_numbers, guard_polarity, live, make_request,
)


def sample():
    a=["这不能证明金融位积。","在看信法国债，收益率是多少？","例如2026年9月约三点五纳米。"]
    b=["这不能证明金融慰机。","在看信法国债，收益率是多少？","例如二零二六年九月约3.5纳米。"]
    return encode(dict(schema=VOICE,source_sha256="a"*64,raw_asr_sha256="b"*64,
                       sample_rate=16000,asr_readings=list(map(list,zip(a,b))),
                       numeric_consensus=[[],[],["2026","9","3.5"]],
                       utterances=[dict(text=t,voice_start_sample=i*16000,voice_end_sample=(i+1)*16000)
                                   for i,t in enumerate(a)]))


def response(q):
    return dict(schema=RESPONSE,request_sha256=digest(q),result=[
        dict(cue_id=f"q{i:04d}",text=t,confidence="medium",reason="两轨同音错误，须听核")
        for i,t in enumerate(["这不能证明金融危机。","再看新发国债，收益率是多少？",
                             "例如2026年9月约3.5纳米。"])])


class CaptionLLMTest(unittest.TestCase):
    def setUp(self):
        self.v=sample()
        self.request=make_request(self.v)
        self.q=encode(self.request)

    def test_corrects_shared_homophone_and_keeps_exact_clock(self):
        n,a=apply(self.q,encode(response(self.q)),self.v,"offline")
        self.assertEqual(self.request["cues"][1]["first"],self.request["cues"][1]["second"])
        self.assertIn("新发国债",n["utterances"][1]["text"])
        self.assertEqual([x["voice_start_sample"] for x in n["utterances"]],[0,16000,32000])
        self.assertEqual(a["uncertain"],3)
        self.assertFalse(a["publishable"])
        self.assertEqual(n["asr_readings"][1],[self.request["cues"][1]["first"]]*2)

    def test_duplicate_missing_unbound_and_extra_timing(self):
        for mutation in ("duplicate","missing","stale","extra_clock"):
            r=response(self.q)
            if mutation=="duplicate":r["result"][1]["cue_id"]="q0000"
            if mutation=="missing":r["result"].pop()
            if mutation=="stale":r["request_sha256"]="f"*64
            if mutation=="extra_clock":r["result"][0]["start"]=0
            with self.assertRaises(ValueError,msg=mutation):
                apply(self.q,encode(r),self.v,"offline")

    def test_punctuation_only_is_not_full_coverage(self):
        r=response(self.q)
        r["result"][1]["text"]="。"
        with self.assertRaisesRegex(ValueError,"cue content"):
            apply(self.q,encode(r),self.v,"offline")

    def test_numeric_units_negation_and_qualifier(self):
        for src,bad in (
            ("约三点五纳米","约5纳米"),("3.5纳米","3.5微米"),
            ("减去负20美元","减去20美元"),("约3.5纳米","约3.5纳米，下降5%"),
            ("2026年9月末","2026年"),("至少两个","至少3个"),("两个芯片新闻","三个芯片新闻")):
            with self.assertRaises(ValueError,msg=bad):
                guard_numbers([src,src],bad)
        for src,bad in (
            ("这不是下降","这是下降"),("这在增长","这不能增长"),
            ("不能单独证明","不能证明"),("计划不能通过，但核算可以","计划通过，但核算不能")):
            with self.assertRaises(ValueError,msg=bad):
                guard_polarity([src,src],bad)
        self.assertEqual(amounts("二零二六年九月三点五纳米"),amounts("2026年9月3.5纳米"))
        guard_numbers(["32.4万亿油公众持有","32.4万溢由公众持有"],"32.4万亿，由公众持有")

    def test_predeclared_dual_read_scope_subject_equivalence_and_uncertainty(self):
        # Separate from the eight-case offline corpus; descriptive cases,
        # not independent topic/audio holdout results.
        cases=(
            (("发布前，审核小组不同意更改计费规则。","发布前审核小组不同意改动计费规则。"),
             "发布前，审批小组不同意更改计费规则。","changed the dual-read negation subject"),
            (("临时展览并非仓储用地。","临时展览并非仓储用地。"),
             "临时展览不是仓储用地。",None),
            (("试验现象不是石油。","试验现象不是糖浆。"),
             "试验现象不是清水。","negated object not corroborated by either reading"),
        )
        for readings,proposal,reason in cases:
            with self.subTest(reason=reason):
                if reason is None:
                    guard_polarity(readings,proposal)
                else:
                    with self.assertRaisesRegex(ValueError,reason):
                        guard_polarity(readings,proposal)

    def test_disputed_object_or_grafted_extra_object_not_accepted_on_a_token_match(self):
        with self.assertRaisesRegex(ValueError,"negated object not corroborated"):
            guard_polarity(("试验现象不是石油。","试验现象不是糖浆。"),"试验现象不是石油。")
        with self.assertRaisesRegex(ValueError,"changed the dual-read negated object"):
            guard_polarity(("设计稿并非最终版。",)*2,"设计稿不是最终版和底稿。")

    def test_frozen_provenance_is_not_automatic(self):
        raw=encode([dict(cue_ordinal=i,proposed_display_text=e["text"],
                         evidence_or_uncertainty=dict(confidence=e["confidence"],note=e["reason"]))
                    for i,e in enumerate(response(self.q)["result"])])
        _,a=apply(self.q,frozen(raw,digest(self.q)),self.v,"offline_frozen_model_result")
        self.assertEqual(a["route"],"offline_frozen_model_result")
        self.assertFalse(a["audio_verified"])

    def test_no_remote_or_redirect(self):
        for endpoint in ("https://example.com/v1/chat/completions","http://localhost:1234/v1/chat/completions",
                         "http://127.0.0.1@private.example:1234/v1/chat/completions"):
            with self.assertRaisesRegex(ValueError,"127.0.0.1"):
                live(self.q,endpoint,"offline")
        with patch("learn_replay_caption.http.client.HTTPConnection") as http:
            http.return_value.getresponse.return_value.status=302
            with self.assertRaisesRegex(ValueError,"HTTP 302"):
                live(self.q,"http://127.0.0.1:12001/v1/chat/completions","offline")
            sent=http.return_value.request.call_args.args[2].decode()
            self.assertIn("在看信法国债",sent)
            self.assertIn("这不能证明金融慰机",sent)
            schema=json.loads(sent)["response_format"]["json_schema"]["schema"]
            self.assertFalse(schema["additionalProperties"])
            self.assertEqual(schema["properties"]["request_sha256"]["const"],digest(self.q))
            self.assertEqual(schema["properties"]["result"]["minItems"],3)


if __name__=="__main__":
    unittest.main()
