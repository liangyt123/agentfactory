"""Generate source-bound alternatives. Only the external host selects them."""

import difflib
import hashlib
import json
import re
import sys
import unicodedata
from pathlib import Path
from opencc import OpenCC


def normalized(text):
    return OpenCC("t2s").convert(unicodedata.normalize("NFC", text))


def index(text):
    return [
        i
        for i, c in enumerate(text)
        if c.isalnum()
        or c in "%％¥￥$€"
        or (
            c in ".,．"
            and 0 < i < len(text) - 1
            and text[i - 1].isdigit()
            and text[i + 1].isdigit()
        )
    ]


def align(words, manuscript):
    plain = "".join(w["text"].strip() for w in words)
    speech = normalized(plain)
    script = normalized(manuscript)
    if len(speech) != len(plain):
        raise ValueError("ambiguous normalized speech clock")
    ids = index(speech)
    ref = index(script)
    if not ids or not ref or len(ref) > 12000 or len(ids) > 4000:
        raise ValueError("invalid script or speech length")
    a = "".join(speech[i] for i in ids)
    b = "".join(script[i] for i in ref)
    matcher = difflib.SequenceMatcher(None, a, b, autojunk=False)
    coverage = sum(x.size for x in matcher.get_matching_blocks()) / len(a)
    if coverage < 0.55:
        raise ValueError("script does not match speech")
    times = [w for w in words for _ in w["text"].strip()]
    changes = []
    spans = []
    for kind, i, j, k, l in matcher.get_opcodes():
        if kind == "equal":
            continue
        if spans and i - spans[-1][2] == 1 and k - spans[-1][4] == 1:
            prev, x, _, y, _ = spans[-1]
            if (
                (prev == kind == "replace" or {prev, kind} == {"insert", "delete"})
                and j - x == l - y
                and j - x <= 8
                and ids[j - 1] - ids[x] == j - x - 1
                and ref[l - 1] - ref[y] == l - y - 1
            ):
                spans[-1] = ("replace", x, j, y, l)
                continue
        spans.append((kind, i, j, k, l))
    for kind, i, j, k, l in spans:
        if kind == "equal":
            continue
        lo = ids[i] if i < len(ids) else len(speech)
        hi = ids[j - 1] + 1 if j > i else lo
        original = speech[lo:hi]
        proposed = script[ref[k] : ref[l - 1] + 1] if l > k else ""
        opts = ["keep"]
        protected = r"[\d零〇一二三四五六七八九十百千万亿兆两%％元倍¥￥$€]"
        if (
            re.search(protected, original + proposed)
            or (
                i > 0
                and re.search(r"[0-9零一二三四五六七八九十百千万亿两]", a[i - 1])
                and re.match(r"[a-zA-Z年月日角分点吨克秒米]", original + proposed)
            )
            or re.search(r"(?i)^(GB|MB|TB|KB|GHz|MHz|USD|CNY|kg|km|ms)$", original)
            or re.search(r"(?i)^(GB|MB|TB|KB|GHz|MHz|USD|CNY|kg|km|ms)$", proposed)
        ):
            # Unspoken paragraphs remain omissions. Quantities cannot be silently changed.
            if kind == "replace" or re.search(r"[\d%％¥￥$€元倍]", original + proposed):
                opts = []
        elif (
            kind == "replace"
            and max(j - i, l - k) <= 12
            and abs(j - i - l + k) <= 3
            and original.isalnum()
            and proposed.isalnum()
            and times[hi - 1]["end"] - times[lo]["start"] <= 3.5
        ):
            opts.append("use_script")
        t = times[min(lo, len(times) - 1)]
        changes.append(
            dict(
                id=len(changes),
                start=lo,
                end=hi,
                seconds=t["start"],
                asr=original,
                script=proposed,
                allowed=opts,
                context=speech[max(0, lo - 10) : hi + 10],
            )
        )
    if len(changes) > 512:
        raise ValueError("too many script differences")
    return dict(
        speech=speech, script=script, coverage=round(coverage, 4), differences=changes
    )


def apply(words, packet, decisions):
    clocks = [w for w in words for _ in w["text"].strip()]
    speech = packet["speech"]
    edits = []
    if len(decisions) != len(packet["differences"]):
        raise ValueError("missing decision")
    for diff, choice in zip(packet["differences"], decisions):
        if diff["id"] != choice["id"] or choice["action"] not in diff["allowed"]:
            raise ValueError("invalid script decision")
        if choice["action"] == "use_script":
            edits.append(diff)
    for d in reversed(edits):
        i, j = d["start"], d["end"]
        new = d["script"]
        if speech[i:j] != d["asr"]:
            raise ValueError("stale span")
        old = clocks[i:j]
        if len(new) != len(old):
            # Preserve the whole spoken interval; no fabricated per-character timings.
            clocks[i:j] = [
                dict(
                    start=old[0]["start"],
                    end=old[-1]["end"],
                    confidence=min(w["confidence"] for w in old),
                )
            ] * len(new)
        speech = speech[:i] + new + speech[j:]
    result = []
    for ch, word in zip(speech, clocks, strict=True):
        if result and result[-1][0] is word:
            result[-1][1]["text"] += ch
        else:
            result.append((word, dict(word, text=ch)))
    return [x[1] for x in result]


def main(folder):
    root = Path(folder)
    raw = (root / "asr.json").read_bytes()
    text = (root / "manuscript.txt").read_bytes()
    asr = json.loads(raw)
    import os

    packet = align(asr["words"], text.decode("utf-8-sig"))
    packet.update(
        asr_sha=hashlib.sha256(raw).hexdigest(),
        script_sha=hashlib.sha256(text).hexdigest(),
        source=asr["source"],
    )
    (root / "alignment.json").write_text(json.dumps(packet, ensure_ascii=False))


if __name__ == "__main__":
    main(sys.argv[1])
