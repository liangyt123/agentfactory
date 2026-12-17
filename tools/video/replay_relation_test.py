"""Offline synthetic contracts. No real footage or approved style is embedded."""
import hashlib
import json
from pathlib import Path
import sqlite3
import tempfile
import unittest

from replay_relation_contract import bind, matched, parse, read_recipe
from replay_relation import CAPTION_TOP, Scene, phase_plan, scoped_plan, decision_trace
from PIL import Image


def fixture(path):
    action = dict(op="compare_full", background="#091828", foreground="#f2f2ff",
                  accent="#d69641", dark="#07090a", paper="#fafafa",
                  box=[.1, .1, .8, .76], paper_box=[.05, .05, .9, .9],
                  zoom_box=[0, 0, 1, 1], entry_sec=.2, reveal_sec=.5,
                  zoom_sec=3, duration_sec=8)
    data = dict(schema="learn-replay/v1", status="candidate", action=action,
                condition=dict(relations=["part_whole"], min_values=2, require_same_unit=True),
                evidence=dict(synthetic_fixture=True))
    save(path, data)
    return data


def save(path, payload):
    raw = json.dumps(payload)
    db = sqlite3.connect(path)
    try:
        db.execute("CREATE TABLE IF NOT EXISTS learned_recipe(id TEXT PRIMARY KEY, payload TEXT, sha256 TEXT)")
        db.execute("INSERT OR REPLACE INTO learned_recipe VALUES(?,?,?)",
                   ("compare_full", raw, hashlib.sha256(raw.encode()).hexdigest()))
        db.commit()
    finally:
        db.close()


def typed():
    hashes = dict(source="a"*64, narration="b"*64, evidence="c"*64)
    fields = [dict(field=k, label=k) for k in ("sum", "second", "first")]
    facts = dict(schema="relation-facts/v1", source_sha256=hashes["source"],
                 narration_sha256=hashes["narration"], evidence_sha256=hashes["evidence"],
                 publisher="test", dataset="fruit", as_of="2020-01-01", relation="part_whole",
                 date_field="day", scale=1, unit="箱", total=fields[0], parts=fields[1:])
    evidence = dict(meta=dict(dataTypes=dict.fromkeys(("sum", "second", "first"), "COUNT")),
                    data=[dict(day=facts["as_of"], sum="50", first="15", second="35")])
    lines = ["先看总数。", "一起分类。", "共五十箱。", "青苹果十五箱。", "红苹果三十五箱。", "再看价格。"]
    voice = dict(schema="agentfactory.approved-synthetic-narration/v1",
                 source_sha256=hashes["source"], raw_asr_sha256="d"*64, sample_rate=8000,
                 utterances=[dict(text=text, voice_start_sample=24000*i+800,
                                  voice_end_sample=24000*i+23400) for i, text in enumerate(lines)])
    return voice, facts, evidence, hashes, 18


class ContractTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.path = Path(tmp.name)/"synthetic.sqlite"
        self.payload = fixture(self.path)

    def test_fixture_round_trip_is_not_an_admission(self):
        payload, _ = read_recipe(self.path, "compare_full")
        self.assertTrue(payload["evidence"]["synthetic_fixture"])
        self.assertEqual(payload["status"], "candidate")
        with self.assertRaises(ValueError):
            read_recipe(self.path, "unknown")
        with self.assertRaises(FileNotFoundError):
            read_recipe(self.path.parent/"missing.sqlite", "compare_full")

    def test_missing_recipe_bad_payload_and_unknown_operator(self):
        with sqlite3.connect(self.path) as db:
            db.execute("UPDATE learned_recipe SET payload='{}'")
        with self.assertRaisesRegex(ValueError, "checksum"):
            read_recipe(self.path, "compare_full")
        with sqlite3.connect(self.path) as db:
            db.execute("DELETE FROM learned_recipe")
        with self.assertRaisesRegex(ValueError, "missing"):
            read_recipe(self.path, "compare_full")
        self.payload["action"]["op"] = "unsupported"
        save(self.path, self.payload)
        with self.assertRaisesRegex(ValueError, "operator"):
            read_recipe(self.path, "compare_full")

    def test_fail_closed_action_and_duplicate_json_keys(self):
        with self.assertRaises(ValueError):
            parse('{"op":1, "op":2}')
        for field, value in (("other", 1), ("box", [0, 1, 1, 1]), ("reveal_sec", .02),
                             ("dark", "url(blob)"), ("entry_sec", True)):
            with self.subTest(field=field):
                payload = fixture(self.path)
                payload["action"][field] = value
                save(self.path, payload)
                with self.assertRaises(ValueError):
                    read_recipe(self.path, "compare_full")

    def test_match_precision_and_ambiguity(self):
        from decimal import Decimal
        cues = [{"text": "约六十箱。"}, {"text": "六十点三箱。"}]
        self.assertEqual(matched(cues, Decimal("60.32"), "箱")[0], 1)
        with self.assertRaises(ValueError):
            matched(cues+[cues[1]], Decimal("60.32"), "箱")

    def test_unsupported_token_cannot_match_a_numeric_suffix(self):
        from decimal import Decimal
        for term in ("一百二十", "一千零二十", "负二十", "1,020", "−20", "1.2.20", "百分之二十"):
            with self.subTest(term=term), self.assertRaises(ValueError):
                matched([{"text": "合计"+term+"箱。"}], Decimal(20), "箱")

    def test_math_dates_digest_units_and_voice_grounding(self):
        for key in ("not_equal", "missing_part", "wrong_day", "wrong_sha", "unit",
                    "unspoken", "plan", "overlap"):
            with self.subTest(key=key):
                voice, facts, evidence, hashes, duration = typed()
                if key == "not_equal":
                    evidence["data"][0]["first"] = "16"
                elif key == "missing_part":
                    del facts["parts"][0]
                elif key == "wrong_day":
                    facts["as_of"] = "2019-12-31"
                elif key == "wrong_sha":
                    hashes["source"] = "e"*64
                elif key == "unit":
                    evidence["meta"]["dataTypes"]["first"] = "WEIGHT"
                elif key == "unspoken":
                    voice["utterances"][3]["text"] = "青苹果。"
                elif key == "plan":
                    facts["timeline"] = [0, 1]
                else:
                    voice["utterances"][3]["voice_start_sample"] = 0
                with self.assertRaises(ValueError):
                    bind(voice, facts, evidence, hashes, duration)

    def test_timing_is_content_bound_not_to_an_index(self):
        voice, facts, evidence, hashes, duration = typed()
        cues, values = bind(voice, facts, evidence, hashes, duration)
        self.assertEqual([v["field"] for v in values], ["sum", "first", "second"])
        self.assertEqual([v["ratio"] for v in values], [1., .3, .7])
        a = self.payload["action"]
        plan = phase_plan(cues, values, a, False)
        self.assertEqual(plan["first"], 3)
        self.assertEqual(plan["foreground_onsets"], [9.1, 12.1])
        for cue in voice["utterances"]:
            cue["voice_start_sample"] += 16000
            cue["voice_end_sample"] += 16000
        voice["utterances"].insert(0, dict(text="前言。", voice_start_sample=0, voice_end_sample=8000))
        shifted = bind(voice, facts, evidence, hashes, duration+2)
        new = phase_plan(*shifted, a, False)
        self.assertEqual(new["foreground_onsets"], [11.1, 14.1])
        self.assertEqual(new["first"]-plan["first"], 60)

    def test_review_bounds_do_not_change_scene_decisions(self):
        cues, values = bind(*typed())
        a = self.payload["action"]
        full, mode = scoped_plan(cues, values, a, 540, full=True)
        self.assertEqual((mode, full["first"], full["stop"]), ("full", 0, 540))
        crop, mode = scoped_plan(cues, values, a, 540, review="0:120")
        self.assertEqual((mode, crop["first"], crop["stop"]), ("review_window", 0, 120))
        for key in ("enter", "leave", "phases", "foreground_onsets"):
            self.assertEqual(full[key], crop[key])
        trace = decision_trace(cues, values, crop, "compare_full")
        self.assertEqual(sum(row["op"] == "compare_full" for row in trace), 3)
        self.assertFalse(any(row["op"] == "compare_full" and row["rendered_frames"] for row in trace))
        for invalid in ("-1:10", "120:20", "0:541", "0:0"):
            with self.assertRaises(ValueError):
                scoped_plan(cues, values, a, 540, review=invalid)
        with self.assertRaises(ValueError):
            scoped_plan(cues, values, a, 540, pilot=True, full=True)

    def test_known_single_observation_can_keep_host_but_unverified_data_cannot(self):
        from infer_replay_relation import find_relation
        voice, _, evidence, hashes, duration = typed()
        evidence["data"][0]["day"] = "2020-01-01"
        types = evidence["meta"]["dataTypes"]
        evidence["meta"]["dataFormats"] = {}
        for name in types:
            types[name] = "CURRENCY"
            evidence["meta"]["dataFormats"][name] = "$10.20"
        types["day"] = "DATE"
        for r in voice["utterances"]:
            r["text"] = "先看整体情况。"
        voice["utterances"][0]["text"] = "这笔钱大概是五十美元。"
        facts, trace = find_relation(voice, evidence, "test", "test", hashes)
        self.assertEqual(trace["decision"], "keep_host")
        cues, values = bind(voice, facts, evidence, hashes, duration)
        self.assertEqual(values, [])
        a = self.payload["action"]
        plan, mode = scoped_plan(cues, values, a, 540, full=True)
        scene = Scene(a, plan, values, facts)
        host = Image.new("RGB", (576, 1024), "red")
        self.assertTrue(all(scene.frame(host, t) is host for t in range(18)))
        self.assertEqual(scene.applied_frames, 0)
        for sentence in ("另外还有许多。", "余下一半怎么办？", "还有十五美元。"):
            voice["utterances"][2]["text"] = sentence
            with self.assertRaises(ValueError):
                find_relation(voice, evidence, "test", "test", hashes)
            with self.assertRaises(ValueError):
                bind(voice, facts, evidence, hashes, duration)

    def test_document_intent_not_just_the_same_topics(self):
        from replay_relation_documents import selected_sequences
        action = {"dwell_sec": 2.5, "swap_sec": .2}
        cues = [dict(start=1., end=3., text="一是旧项目。"), dict(start=3.2, end=6., text="二是新项目。")]
        candidates = [dict(cue=n, status="verified_document_candidate", publisher="publisher",
                           collection="collection", document_sha256=str(n)*64) for n in range(2)]
        for sentence in ("一是旧项目。", "不要查阅旧项目。", "这里只列出资料。"):
            cues[0]["text"] = sentence
            self.assertFalse(selected_sequences(cues, candidates, action, 2))
        cues[0]["text"] = "可以查阅旧项目。"
        self.assertEqual(len(selected_sequences(cues, candidates, action, 2)), 1)
        candidates[1]["status"] = "ambiguous"
        with self.assertRaises(ValueError):
            selected_sequences(cues, candidates, action, 2)

    def test_document_scope_never_salvages_an_unverified_amount(self):
        from infer_replay_relation import find_relation
        from test_infer_replay_relation import EVIDENCE
        voice, _, _, hashes, duration = typed()
        for r in voice["utterances"]:
            r["text"] = "这里举一个例子。"
        facts, trace = find_relation(voice, EVIDENCE, "p", "d", hashes, document_scope=True)
        self.assertEqual(trace["decision"], "evaluate_documents")
        self.assertFalse(bind(voice, facts, EVIDENCE, hashes, duration)[1])
        with self.assertRaises(ValueError):
            find_relation(voice, EVIDENCE, "p", "d", hashes)
        voice["utterances"][1]["text"] = "总计有九十八万美元。"
        with self.assertRaises(ValueError):
            find_relation(voice, EVIDENCE, "p", "d", hashes, document_scope=True)
        with self.assertRaises(ValueError):
            bind(voice, facts, EVIDENCE, hashes, duration)

    def test_document_month_is_exact_not_latest(self):
        from replay_relation_documents import table_observation
        rows = [["Region","2026-04","2026-03"], ["A","12.6","10.5"]]
        value = table_observation(rows, "2026-03-31")
        self.assertEqual((value["name"], value["raw"], value["column"]), ("A", "10.5", 2))
        with self.assertRaises(ValueError):
            table_observation(rows, "2026-02-28")
        with self.assertRaises(ValueError):
            table_observation(rows+rows, "2026-04-30")

    def test_dates_require_same_pdf_row_month_convention_and_valid_interval(self):
        from replay_relation_documents import dated_pair
        from xml.etree.ElementTree import Element
        def word(x,y,s):
            e = Element("word", xMin=str(x-4), xMax=str(x+4), yMin=str(y), yMax=str(y+7))
            e.text = s
            return e
        headers = [[word(50, 10, "From")], [word(100, 10, "To")]]
        cells = [word(50, 32, "09/21/25"), word(100, 32, "01/07/26")]
        parsed = dated_pair(cells, headers, "MM/DD/YY", "2025-10-31")
        self.assertEqual(parsed["values"], ["2025-09-21", "2026-01-07"])
        self.assertNotIn("rate", parsed)
        for sample, fmt, day in ((cells, "DD/MM/YY", "2025-11-13"),
                                 (cells, "MM/DD/YY", "2026-02-01"),
                                 (cells[:1]+[word(100,40,"01/07/26")], "MM/DD/YY","2025-11-13")):
            with self.assertRaises(ValueError):
                dated_pair(sample, headers, fmt, day)

    def test_scope_notes_cannot_add_unsourced_cost_or_numeric_assertions(self):
        from replay_relation_documents import supported_annotations
        good = dict(fact_summary="列出对应日期", scope_note="日期不能说明成本")
        self.assertTrue(supported_annotations(good))
        self.assertFalse(supported_annotations({}))
        for bad in (dict(good, scope_note="成本更低"), dict(good, fact_summary="利率为5.4%"),
                    dict(good, scope_note="费用不能超过3000元"), dict(scope_note="无效")):
            with self.assertRaises(ValueError):
                supported_annotations(bad)

    def test_inset_requires_measured_co_preservation_not_a_mode_flag(self):
        from replay_relation_documents import validate
        payload = dict(schema="learn-replay/v1", status="candidate",
            condition=dict(relations=["evidence_sequence"], min_assets=2, require_same_object=True),
            action=dict(op="evidence_inset_swap", preserve="narrator_inset",
                        preserve_box=[.36,.03,.28,.31], box=[0,.50,1,.47], dwell_sec=2.,
                        swap_sec=.2, background="#cccccc", border="#aaaaaa", border_pct=.01),
            evidence=dict(synthetic_fixture=True))
        with self.assertRaises(ValueError):
            validate(payload)
        payload["evidence"].update(mechanism="measured_rectangular_foreground_co_preservation",
                                   training_tracks=2, matched_lower_swaps=3, host_mode_sha256="a"*64)
        validate(payload)
        payload["action"]["preserve_box"] = [.36,.3,.28,.31]
        with self.assertRaises(ValueError):
            validate(payload)

    def test_live_host_uses_current_frame_during_document_replacements(self):
        from replay_relation_documents import Documents
        # Exercise the mixer with synthetic in-memory plates independently
        # of untrusted documents and source decoding.
        doc = object.__new__(Documents)
        doc.live, doc.count, doc.host_frames = True, 0, 0
        doc.receipt = {"context_px": [20,20,40,70]}
        group = {"changes": [[0.,.1],[2.,2.2]], "leave":[4.,4.2]}
        plates = [Image.new("RGB", (100,200), (0,0,n)) for n in (20, 180)]
        doc.scenes = [(group,plates)]
        for i,t in enumerate((1.9,2.1,2.4)):
            raw = Image.new("RGB", (100,200), (100+i*20,10,0))
            output = doc.frame(raw,t)
            self.assertEqual(output.getpixel((25,30)),raw.getpixel((25,30)))
            self.assertAlmostEqual(output.getpixel((30,130))[2], [20,100,180][i], delta=1)
        self.assertEqual(doc.receipt["presenter_frames"],3)
        self.assertEqual(plates[0].getpixel((25,30)), (0,0,20))
        self.assertIsNone(doc.frame(raw,4.3))

    def test_palette_geometry_and_caption_reserve_are_executed(self):
        voice, facts, evidence, hashes, duration = typed()
        cues, values = bind(voice, facts, evidence, hashes, duration)
        a = read_recipe(self.path, "compare_full")[0]["action"]
        plan = phase_plan(cues, values, a, False)
        scene = Scene(a, plan, values, facts)
        host = Image.new("RGB", (576, 1024), "red")
        self.assertIs(scene.frame(host, 1.), host)
        paper = scene.frame(host, plan["phases"][0])
        self.assertEqual(paper.getpixel((288, 110)), (250, 250, 250))
        self.assertEqual(paper.getpixel((288, CAPTION_TOP)), (7, 9, 10))
        focus = scene.frame(host, plan["foreground_onsets"][1]+1)
        x, y, width, height = scene.measures[0]["strip_px"]
        row = [focus.getpixel((i, y+height//2)) for i in range(x, x+width)]
        self.assertEqual(row.count(scene.palette["accent"]), round(width*.3))
        self.assertEqual(row.count(scene.palette["foreground"]), width-round(width*.3))
        self.assertIs(scene.frame(host, 15.5), host)


if __name__ == "__main__":
    unittest.main()
