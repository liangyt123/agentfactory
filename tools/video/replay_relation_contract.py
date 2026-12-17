"""Strict, media-free bindings for a candidate, not a skill promotion."""
import datetime
import hashlib
import json
import math
import re
import sqlite3
from contextlib import closing
from decimal import Decimal
from pathlib import Path


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(path):
    with Path(path).open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def parse(raw):
    def unique(items):
        result = {}
        for k, v in items:
            require(k not in result, "duplicate JSON key")
            result[k] = v
        return result
    return json.loads(raw, object_pairs_hook=unique, parse_constant=lambda k: require(False, k))


def keys(obj, expected):
    require(type(obj) is dict and set(obj) == set(expected.split()), f"expected keys: {expected}")


def interval(x, lower, upper):
    return type(x) in (int, float) and math.isfinite(x) and lower <= x <= upper


def validate(payload):
    keys(payload, "schema status condition action evidence")
    require(payload["schema"] == "learn-replay/v1" and payload["status"] == "candidate",
            "candidate research rows only")
    require(isinstance(payload["evidence"], dict) and payload["evidence"], "missing rule evidence")
    condition, a = payload["condition"], payload["action"]
    keys(condition, "relations min_values require_same_unit")
    require(type(condition["relations"]) is list and "part_whole" in condition["relations"]
            and set(condition["relations"]) <= {"part_whole", "comparison"}
            and type(condition["min_values"]) is int and condition["min_values"] == 2
            and condition["require_same_unit"] is True, "inapplicable learned condition")
    keys(a, "op background accent foreground box duration_sec entry_sec reveal_sec "
            "zoom_sec paper_box dark paper zoom_box")
    require(a["op"] == "compare_full", "unknown operator")
    for k in ("background", "accent", "foreground", "dark", "paper"):
        require(type(a[k]) is str and re.fullmatch("#[a-fA-F0-9]{6}", a[k]), "expected hex RGB")
    for k in ("box", "paper_box", "zoom_box"):
        box = a[k]
        require(type(box) is list and len(box) == 4 and all(interval(x, 0, 1) for x in box),
                "expected normalized box")
        x, y, w, h = box
        require(x + w <= 1.001 and y + h <= 1.001 and w >= .5 and h >= .38, "unsafe extent")
    phases = [a[k] for k in ("entry_sec", "reveal_sec", "zoom_sec", "duration_sec")]
    require(all(interval(x, .01, 60) for x in phases)
            and all(a < b for a, b in zip(phases, phases[1:])), "unordered motion phases")


def read_recipe(path, row_id):
    require(row_id == "compare_full", "unknown recipe")
    return read_candidate(path, row_id, validate)


def read_candidate(path, row_id, validator):
    path = Path(path).resolve(strict=True)
    require(not any(Path(str(path)+s).exists() for s in ("-wal", "-journal")), "snapshot SQLite first")
    with closing(sqlite3.connect(path.as_uri()+"?mode=ro&immutable=1", uri=True)) as db:
        db.execute("PRAGMA trusted_schema=OFF")
        db.execute("PRAGMA query_only=ON")
        require(db.execute("SELECT type FROM sqlite_schema WHERE name='learned_recipe'").fetchall()
                == [("table",)], "expected learned_recipe table")
        rows = db.execute("SELECT payload,sha256 FROM learned_recipe WHERE id=? LIMIT 2",
                          (row_id,)).fetchall()
    require(len(rows) == 1, "missing or ambiguous recipe")
    raw, digest = rows[0]
    require(type(raw) is str and len(raw) <= 131072
            and hashlib.sha256(raw.encode()).hexdigest() == digest, "recipe checksum mismatch")
    payload = parse(raw)
    validator(payload)
    require(payload["action"]["op"] == row_id, "recipe operator mismatch")
    return payload, digest


DIGITS = str.maketrans("零〇一二两三四五六七八九点", "001223456789.")
AMOUNT = re.compile(r"[0-9零〇一二两三四五六七八九十]+(?:[.点][零〇一二两三四五六七八九0-9]+)?")


def decimal_amount(text):
    numeric = text.translate(DIGITS)
    if "十" in numeric:
        whole, sep, fraction = numeric.partition(".")
        tens, ones = whole.split("十")
        require(len(tens) <= 1 and len(ones) <= 1, "unsupported tens group")
        numeric = str(10 * int(tens or 1) + int(ones or 0)) + sep + fraction
    return Decimal(numeric)


def matched(cues, actual, unit):
    hits = []
    for i, cue in enumerate(cues):
        text = cue["text"]
        for match in AMOUNT.finditer(text):
            # Never reinterpret the tail of an unsupported token as its own
            # positive measurement (e.g. 一百二十, 1,020, −20, or 1.2.20).
            prefix = text[:match.start()].rstrip()
            if re.search(r"(?:[-−负百千万亿兆点.]|[0-9][,，]|百分之)$", prefix):
                continue
            # Allow a repeated unit to omit the currency, not its scale.
            tail = text[match.end():]
            suffix = next((unit[:n] for n in range(len(unit), 0, -1)
                           if tail.startswith(unit[:n]) and (n == len(unit) or
                              (n >= 2 and tail[n:n+1] in "，。；！？、"))), None)
            if not suffix:
                continue
            spoken = decimal_amount(match.group())
            if actual.quantize(Decimal(1).scaleb(spoken.as_tuple().exponent)) == spoken:
                hits.append((i, format(spoken, "f"), match.group()+suffix))
    # A rounded introductory hook may repeat the later, more precise observation.
    if hits:
        digits = min(Decimal(h[1]).as_tuple().exponent for h in hits)
        hits = [h for h in hits if Decimal(h[1]).as_tuple().exponent == digits]
    require(len(hits) == 1, "amount not uniquely grounded in the narration")
    return hits[0]


def short_text(text, max_length):
    require(type(text) is str and 1 <= len(text) <= max_length and text.isprintable(),
            "bad fact label or narration")


USD_UNITS = (("万亿美元",10**12),("亿美元",10**8),("万美元",10**4),("美元",1))
RMB_UNITS = (("万亿元",10**12),("亿元",10**8),("万元",10**4),("元",1))

# This is a narrow negative control, not a catch-all "no chart" policy.
# Require one explicit, verified currency amount, no relation signal, no
# independent second amount (including one using an abbreviated unit).
QUANTITY = re.compile(
    r"[0-9零〇一二两三四五六七八九十百千万亿兆点.]+"
    r"(?:美元|美金|人民币|欧元|港元|英镑|元|[%％]|[万亿兆](?=[，。！？；、\s]|$))")
RELATES = re.compile(
    r"其中|分为|包括|一部分|另外|另一|其余|剩下|余下|分别|各占|对比|相比|合计|增长|下降|高于|低于|同比|环比")


def nonmonetary(voice):
    """Only a document query can use this; never rescue failed monetary grounding."""
    return bool(voice["utterances"]) and not any(
        QUANTITY.search(c["text"]) or
        re.search(r"[%％$¥￥]|百分之|[0-9]+\s*(?:USD|RMB|CNY)|[0-9零一二三四五六七八九十][万亿兆]",
                  c["text"], re.I)
        for c in voice["utterances"])


def isolated_observation(voice, evidence):
    cues = voice["utterances"]
    mentions = [(i, m.group()) for i, cue in enumerate(cues)
                for m in QUANTITY.finditer(cue["text"])]
    if len(mentions) != 1 or any(RELATES.search(x["text"]) for x in cues):
        return None
    ordinal, quote = mentions[0]
    types = evidence["meta"]["dataTypes"]
    formats = evidence["meta"].get("dataFormats", {})
    rows = evidence["data"]
    dates = [k for k, t in types.items() if t == "DATE"]
    if len(rows) != 1 or len(dates) != 1:
        return None
    day = datetime.date.fromisoformat(rows[0][dates[0]]).isoformat()
    hits = []
    for name, kind in types.items():
        if kind != "CURRENCY" or name not in rows[0]:
            continue
        value = Decimal(str(rows[0][name]))
        if not value.is_finite() or not 0 < value < 10**21:
            continue
        fmt = str(formats.get(name, ""))
        units = USD_UNITS if fmt.startswith("$") else (
            RMB_UNITS if fmt.startswith(("¥", "￥")) else ())
        for unit, scale in units:
            if not quote.endswith(unit):
                continue
            try:
                cue, spoken, span = matched(cues, value/scale, unit)
            except ValueError:
                continue
            if cue == ordinal and span == quote:
                hits.append(dict(field=name, cue=cue, quote=span, as_of=day,
                                 spoken=spoken, unit=unit, scale=scale))
    return hits[0] if len(hits) == 1 else None


def amount_is_corroborated(voice, ordinal, spoken):
    if voice.get("schema") != "agentfactory.dual-asr-observed-narration/v1":
        return True
    vals=voice.get("numeric_consensus")
    if not isinstance(vals,list) or len(vals)!=len(voice["utterances"]) or not isinstance(vals[ordinal],list):
        return False
    try:
        return any(Decimal(value)==Decimal(spoken) for value in vals[ordinal])
    except (TypeError, ValueError, ArithmeticError):
        return False


def source_cues(voice, facts, hashes, duration):
    keys(voice, "schema source_sha256 raw_asr_sha256 sample_rate utterances" +
         (" numeric_consensus asr_readings" if voice.get("schema") == "agentfactory.dual-asr-observed-narration/v1" else ""))
    require(voice["schema"] in ("agentfactory.approved-synthetic-narration/v1", "agentfactory.dual-asr-observed-narration/v1") and
            voice["source_sha256"] == hashes["source"], "unsupported or unbound narration")
    for field in ("source", "narration", "evidence"):
        require(hashes[field] == facts[field+"_sha256"], f"unbound {field}")
    rate = voice["sample_rate"]
    require(type(rate) is int and 8000 <= rate <= 192000, "bad sample rate")
    cues = []
    reading_rows=voice.get("asr_readings")
    if reading_rows is not None:
        require(type(reading_rows) is list and len(reading_rows)==len(voice["utterances"]) and all(
            type(x) is list and len(x)==2 and all(type(t) is str and 0<len(t)<=256 for t in x)
            for x in reading_rows),"malformed independent ASR readings")
    for i,r in enumerate(voice["utterances"]):
        keys(r, "text voice_start_sample voice_end_sample")
        short_text(r["text"], 52)
        a, b = r["voice_start_sample"], r["voice_end_sample"]
        require(type(a) is int and type(b) is int and
                (cues[-1]["end"] if cues else 0) <= a/rate < b/rate <= duration,
                "invalid source interval")
        cue={"text": r["text"], "start": a/rate, "end": b/rate}
        if reading_rows is not None:
            cue["asr_readings"]=reading_rows[i]
        cues.append(cue)
    return cues


def bind(voice, facts, evidence, hashes, duration):
    cues = source_cues(voice, facts, hashes, duration)
    if facts.get("schema") == "relation-document-scope/v1":
        keys(facts, "schema source_sha256 narration_sha256 evidence_sha256 relation")
        require(facts["relation"] == "none" and nonmonetary(voice),
                "monetary relation cannot bypass grounding")
        return cues, []
    if facts.get("schema") == "relation-keep-host/v1":
        keys(facts, "schema source_sha256 narration_sha256 evidence_sha256 relation observed")
        hit = isolated_observation(voice, evidence)
        require(facts["relation"] == "none" and hit and hit == facts["observed"],
                "unsubstantiated abstention")
        return cues, []
    keys(facts, "schema source_sha256 narration_sha256 evidence_sha256 publisher dataset date_field "
                "as_of relation scale unit total parts")
    require(facts["schema"] == "relation-facts/v1" and facts["relation"] == "part_whole"
            and type(facts["parts"]) is list and len(facts["parts"]) == 2,
            "only two-part typed relations are supported")
    for k in ("publisher", "dataset", "unit"):
        short_text(facts[k], 32)
    scale = facts["scale"]
    require(type(scale) is int and 1 <= scale <= 10**18 and
            re.fullmatch("10*", str(scale)), "invalid scale")
    date = datetime.date.fromisoformat(facts["as_of"]).isoformat()
    rows = [r for r in evidence["data"] if r[facts["date_field"]] == date]
    require(len(rows) == 1, "no single same-date source row")
    fields = [facts["total"], *facts["parts"]]
    for item in fields:
        keys(item, "field label")
        short_text(item["label"], 14)
    names = [k["field"] for k in fields]
    require(len(set(names)) == len(names) and
            len({evidence["meta"]["dataTypes"][k] for k in names}) == 1, "inconsistent source fields")
    actual = [Decimal(rows[0][k]) for k in names]
    require(all(x.is_finite() and 0 < x < 10**21 for x in actual)
            and sum(actual[1:]) == actual[0], "not an exact partition")
    values = []
    for item, raw in zip(fields, actual):
        i, spoken, quote = matched(cues, raw/scale, facts["unit"])
        require(amount_is_corroborated(voice, i, spoken),"amount not corroborated by both ASR outputs")
        values.append(dict(**item, raw=str(raw), ratio=float(raw/actual[0]),
                           spoken=spoken, quote=quote, cue=i))
    values[1:] = sorted(values[1:], key=lambda item: item["cue"])
    first = values[0]["cue"]
    require([x["cue"] for x in values] == list(range(first, first+3)) and
            first >= 1 and first+3 < len(cues), "expected a contiguous grounded relation and host handles")
    return cues, values
