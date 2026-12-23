"""Timed editorial decisions. Inputs are current ASR, authorized script, catalog and frozen rules."""

import difflib, hashlib, json, os, re, subprocess, unicodedata
from pathlib import Path
import cv2 as cv
import numpy as np


def load_policy(root):
    data = (root / "narrative.yaml").read_text()
    if data != os.environ["AF_NARRATIVE_POLICY"]:
        raise ValueError("editorial policy changed")
    return json.loads(data)


def make_master(src, root, bound, n):
    if os.getenv("AF_VIDEO_RESOLUTION", "1080p") == "proxy":
        return None
    target = root / "hd.mp4"
    cache = os.getenv("AF_HD_CACHE")
    if cache:
        folder = Path(cache)
        pin = folder / "hd.sha"
        if sha(pin) != os.environ["AF_HD_PIN"]:
            raise ValueError("unbound HD cache")
        srcpin, hdpin = [x.split()[0] for x in pin.read_text().splitlines()]
        if srcpin != bound or sha(folder / "hd.mp4") != hdpin:
            raise ValueError("HD source changed")
        os.link(folder / "hd.mp4", target)
    else:
        subprocess.run(
            [
                "ffmpeg",
                "-v",
                "error",
                "-nostdin",
                "-n",
                "-i",
                str(src),
                "-an",
                "-vf",
                "fps=30,scale=1080:1920:force_original_aspect_ratio=decrease,pad=1080:1920:(ow-iw)/2:(oh-ih)/2,setsar=1",
                "-threads",
                "4",
                "-c:v",
                "libx264",
                "-preset",
                "ultrafast",
                "-crf",
                "18",
                str(target),
            ],
            check=True,
        )
    stream = cv.VideoCapture(str(target))
    if [stream.get(k) for k in (3, 4, 5, 7)] != [1080, 1920, 30, n] or sha(
        src
    ) != bound:
        raise ValueError("unmatched master")
    stream.release()
    return sha(target)


def plain_chars(s):
    return re.sub(r"[^a-zA-Z0-9一-鿿%]", "", unicodedata.normalize("NFKC", s))


def anchors(s):
    s = re.sub(r"(?<=\d)[,，](?=\d{3}(?!\d))", "", unicodedata.normalize("NFKC", s))
    return re.findall(
        r"\d+(?:\.\d+)?(?:%|万亿|亿元|万元|亿|万|元|年|月|号|天|倍|平方米|克|吨|GB|TB|MB|kg|GHz|MHz)?|[零〇一二两三四五六七八九十百千万亿]+(?:亿元|万元|元|倍|克|吨|年|月|台|层|家|次|公斤)",
        s,
    )


def restore_clock(words, packet, transcript):
    from opencc import OpenCC

    conv = OpenCC("t2s")
    raw = packet["speech"]
    if conv.convert("".join(w["text"].strip() for w in words)) != raw:
        raise ValueError("speech mismatch")
    for delta in packet.get("differences", []):
        spoken = anchors(delta["asr"])
        written = anchors(delta["script"])
        if spoken and written and spoken != written:
            raise ValueError("conflicting script quantities")
    if anchors(raw) != anchors(transcript):
        raise ValueError("corrected amounts or units differ from speech")
    original = [w for w in words for _ in w["text"].strip()]
    if len(original) != len(raw):
        raise ValueError("inconsistent clock")
    src = [i for i, x in enumerate(raw) if x.isalnum() or x == "%"]
    body = plain_chars(transcript)
    text = "".join(raw[i] for i in src)
    seq = difflib.SequenceMatcher(None, text, body, autojunk=False)
    if seq.ratio() < 0.76:
        raise ValueError("rewritten speech")
    marks = {}
    pos = 0
    for ch in transcript:
        if ch.isalnum() or ch == "%":
            pos += 1
        elif (
            pos
            and ch in "，。、？！；：,.?!/"
            and (ch not in ",." or pos < len(body) and body[pos].isdigit())
        ):
            marks[pos] = ch
    audit = []
    clocks = []
    for op, a, b, c, d in seq.get_opcodes():
        if op != "equal":
            if max(b - a, d - c) > 16 or abs((b - a) - (d - c)) > 3:
                raise ValueError("changed spoken passage")
            audit.append(
                dict(
                    offset=a,
                    original=text[a:b],
                    replacement=body[c:d],
                    reason="source-bound transcript",
                )
            )
        if c == d:
            continue
        for k in range(c, d):
            left = original[src[min(len(src) - 1, a + (k - c) * (b - a) // (d - c))]]
            clocks.append(dict(left, text=body[k] + marks.get(k + 1, "")))
    if not clocks:
        raise ValueError("empty transcript")
    return clocks, audit


def retakes(words, script, policy, video):
    if not script:
        return []
    ref = plain_chars(script)
    tokens = [(ch, w) for w in words for ch in plain_chars(w["text"])]
    text = "".join(ch for ch, w in tokens)
    candidates = []
    # Require two adjacent copies and manuscript support for one. Preserve rhetorical repetition.
    m = policy["min_repeat_chars"]
    for i in range(len(text) - 2 * m + 1):
        for size in range(min(32, (len(text) - i) // 2), m - 1, -1):
            t = text[i : i + size]
            if text.startswith(t, i + size) and t in ref and t + t not in ref:
                candidates.append((i + size, i + size * 2, size))
                break
    edge = policy["restart_shared_edges"]
    for i in range(len(text) - 9):
        for j in range(i + edge * 2 + 1, min(i + 14, len(text) - 4)):
            if text[i : i + edge] != text[j : j + edge]:
                continue
            for k in range(j + edge * 2 + 1, min(len(text), j + 15)):
                old, new = text[i:j], text[j:k]
                if old[-edge:] != new[-edge:] or old in ref or new not in ref:
                    continue
                if any(c.isdigit() for c in old + new):
                    continue
                if (
                    difflib.SequenceMatcher(None, old, new).ratio()
                    >= policy["restart_similarity"]
                ):
                    candidates.append((i, j, len(new)))
    if not candidates:
        return []
    audio = np.frombuffer(
        subprocess.check_output(
            [
                "ffmpeg",
                "-v",
                "error",
                "-i",
                str(video),
                "-ar",
                "16000",
                "-ac",
                "1",
                "-f",
                "f32le",
                "-",
            ]
        ),
        "<f4",
    )
    rms = np.sqrt(
        np.mean(audio[: len(audio) // 160 * 160].reshape(-1, 160) ** 2, axis=1)
    )

    def cut(t):
        center = round(t * 100)
        width = policy["search_quiet_ms"] // 10
        i = min(
            range(max(0, center - width), min(len(rms), center + width + 1)),
            key=lambda i: float(rms[i]) + 0.0002 * abs(i - center),
        )
        return round(i * 0.3)

    result = []
    for i, j, size in sorted(candidates, key=lambda x: -x[2]):
        if not i or j >= len(tokens):
            continue
        a, b = [cut(tokens[q][1]["start"]) for q in (i, j)]
        if 9 <= b - a <= 120 and all(a >= r or b <= l for l, r in result):
            result.append([a, b])
    return sorted(result)


def measure_portrait(video, n, detector, policy):
    stream = cv.VideoCapture(str(video))
    points = []
    for idx in np.linspace(0, n - 1, policy["face_samples"]).astype(int):
        stream.set(1, int(idx))
        ok, im = stream.read()
        if not ok:
            continue
        boxes = detector.detectMultiScale(
            cv.cvtColor(im, cv.COLOR_BGR2GRAY), 1.1, 5, minSize=(100, 100)
        )
        if len(boxes) == 1:
            x, y, w, h = boxes[0]
            points.append([x + w / 2, y + h / 2, float(w)])
    stream.release()
    if len(points) < 2:
        raise ValueError("single presenter not found")
    x, y, w = np.median(points, axis=0)
    side = int(min(530, max(330, w * 1.94)))
    box = [
        int(np.clip(x - side * 0.5, 0, 544 - side)),
        int(np.clip(y - side * 0.46, 0, 960 - side)),
        side,
    ]
    bottom = np.percentile([y + 0.46 * w for x, y, w in points], 85)
    top = np.percentile([y - 0.84 * w for x, y, w in points], 10)
    zoom = float(
        max(
            1,
            min(
                policy["max_zoom"],
                (960 - policy["face_bottom"]) / max(1, 960 - bottom),
                930 / max(1, 960 - top),
            ),
        )
    )
    return zoom, dict(box=box, cy=float((y - box[1]) / side), samples=points, zoom=zoom)


def closing_thesis(closure):
    # A frequent topic word alone is never evidence for a concluding claim.
    thesis = re.search(
        r"(?:这个|这种|那个|那种)([一-鿿A-Za-z]{2,9})的(?:思路|办法|模式|方法|经验|做法|策略)",
        closure,
    )
    return thesis[1] if thesis and os.getenv("AF_TRIM_FRAGMENT") != "1" else ""


def semantic_cues(caps, facts):
    # The host describes meaning only. Bind to a unique spoken span, never a supplied time.
    text = ""
    index = []
    for i, (_, _, t) in enumerate(caps):
        part = plain_chars(t)
        index.extend([i] * len(part))
        text += part
    result = []
    for row in facts:
        if set(row) != {"quote", "kind", "left", "right"} or row["kind"] not in (
            "contrast",
            "focus",
            "flow",
            "balance",
            "amplify",
            "feedback",
        ):
            raise ValueError("invalid semantic fact")
        q, l, r = [plain_chars(row[k]) for k in ("quote", "left", "right")]
        if not (
            4 <= len(q) <= 65
            and text.count(q) == 1
            and 2 <= len(l) <= 10
            and l in q
            and (
                not r
                if row["kind"] == "focus"
                else 2 <= len(r) <= 10 and r in q and r != l
            )
        ):
            raise ValueError("unsupported or ambiguous spoken evidence: " + q)
        pos = text.index(q)
        a = index[pos + q.index(l)]
        b = index[pos + q.index(r)] if r else a
        result.append(
            dict(
                kind=row["kind"],
                left=l,
                right=r,
                first=min(a, b),
                last=max(a, b),
                quote=q,
            )
        )
    return result


def audit_plan(scenes, facts, policy, n):
    from collections import Counter

    counts = Counter(s["role"] for s in scenes)
    if not scenes:
        raise ValueError("empty direction")
    checks = policy["quality"]
    defects = []
    if (
        n >= checks["long_frames"]
        and counts["push"] / len(scenes) > checks["max_push_share"]
    ):
        defects.append("too many presenter pushes")
    for kind in set(f["kind"] for f in facts):
        expected = {f["quote"] for f in facts if f["kind"] == kind}
        shown = {s["evidence"] for s in scenes if s.get("intent") == kind}
        if len(expected & shown) < len(expected) * (
            checks["coverage"] if kind in ("focus", "contrast") else 1
        ):
            defects.append("missing " + kind + " coverage")
    for s in scenes:
        if s.get("intent") and s["end"] - s["start"] < 30:
            defects.append("short semantic cue")
    if defects:
        raise ValueError("replan required: " + str(defects))
    return dict(
        counts=dict(counts), facts=facts, push_share=counts["push"] / len(scenes)
    )


def screen_assets(assets, policy):
    accepted = []
    seen = []
    rejections = []
    for item in assets:
        file, pin, tags, credit = item
        if Path(file).name != file:
            raise ValueError("unsafe media path")
        path = Path(os.environ["AF_VIDEO_CATALOG"]).resolve().parent / file
        if path.is_symlink() or hashlib.sha256(path.read_bytes()).hexdigest() != pin:
            raise ValueError("catalog bytes changed")
        im = cv.imread(str(path), 0)
        if (
            im is None
            or min(im.shape) < policy["quality"]["min_side"]
            or im.std() < 12
            or not credit.strip()
        ):
            rejections.append([file, "insufficient detail or provenance"])
            continue
        thumb = cv.resize(im, (32, 32), interpolation=cv.INTER_AREA)
        if any(cv.absdiff(thumb, t).mean() < 5 for t in seen):
            rejections.append([file, "duplicate visual"])
            continue
        seen.append(thumb)
        accepted.append(item)
    return accepted, rejections


def protected_focus(fact, policy):
    """Expand only a supported fragment of a locked phrase in the spoken quote."""
    clean = lambda text: re.sub(r"[^\w%]", "", text)
    key = clean(fact["left"])
    evidence = clean(fact["quote"])
    for phrase in sorted(policy.get("protected_phrases", []), key=len, reverse=True):
        full = clean(phrase)
        if key and key != full and key in full and full in evidence and len(phrase) <= 10:
            return phrase
    return fact["left"]


def bind_metric_changes(chosen, pool):
    """Minimum shot spacing must never extend one named measure into another."""
    candidates = sorted((s for _,s in pool if s["role"] == "metric"),key=lambda s:s["start"])
    for shot in chosen:
        if shot["role"] != "metric":
            continue
        for other in candidates:
            if shot["start"] < other["start"] < shot["end"]:
                if other["text"] != shot["text"]:
                    shot["end"] = other["start"]
                    break
                if other["label"] != shot["label"]:
                    shot.setdefault("label_changes", []).append([other["start"], other["label"]])


def compose_story(caps, base, cuts, assets, portrait, policy, n, rule, facts=()):
    """Prioritize timed evidence over decorative titles, then reconcile neighbors."""

    clean = lambda t: t.strip(" ，。！？、；：,.?!")
    chapter = re.compile(policy["chapter_pattern"])
    catalog = {f: tags.split("|") for f, _, tags, _ in assets}
    pool = []

    def offer(priority, a, b, role, text, **more):
        text = clean(text)
        if not text or a < 0 or a >= n:
            return
        pool.append(
            (priority, dict(start=a, end=min(n, b), role=role, text=text, **more))
        )

    def label(t):
        for phrase in sorted(policy.get("protected_phrases", []), key=len, reverse=True):
            if phrase in t and 2 <= len(phrase) <= 10:
                return phrase
        result = focus(clean(t))
        return result if len(result) > 1 else ""

    def summary(t):
        return clean(
            re.sub(
                r"^(那[么个]?|大家|这个|它的|我们|比如说|就是|所以|其实|叫做|叫|是|把|让)+",
                "",
                t,
            )
        )

    def card(a, b, lines, role="sequence", **kw):
        offer(
            15,
            a,
            b,
            role,
            lines[0],
            lines=lines,
            delays=[0.07]
            + [(j + 1) * min(1.45, (b - a) / 90) for j in range(len(lines) - 1)],
            box=portrait["box"],
            **kw
        )

    def next_end(i, count):
        return min(
            caps[min(len(caps) - 1, i + count - 1)][1],
            caps[i][0] + policy["max_card_frames"],
        )

    # An acknowledged pickup must never leave a caption fragment at an edit.
    for l, r in cuts:
        for cap in caps:
            a, b, t = cap
            if l <= (a + b) / 2 < r:
                cap[0], cap[1] = max(a, l), min(b, r)
            elif a < l < b:
                cap[1] = l
            elif a < r < b:
                cap[0] = r
    for i, (a, b, raw) in enumerate(caps):
        t = clean(raw)
        near = "".join(clean(x[2]) for x in caps[i : i + 4])
        longtext = "".join(x[2] for x in caps[i : i + 5])
        if not t:
            continue
        match = chapter.search(t)
        if match:
            name = re.split(
                "[，。！？、；：]|(?:AI|把|从|让|用)",
                longtext[match.end() :].lstrip("，。是：、"),
            )[0]
            if 1 < len(name) <= 10:
                lines = ["拆解  ·  " + match.group(), "聚焦  ·  " + name]
                card(a, next_end(i, 3), lines, role="chapter")
        for file, tags in catalog.items():
            term = max(
                (key for key in tags if len(key) > 1 and key in t), key=len, default=""
            )
            if not term:
                continue
            if (
                len(term) == 2
                and re.search("设计|生产|服务|库存", term)
                and not re.search(
                    "款式|工艺|潮流|卖|设计师|仓库|成品|积压|批量|打折|清仓|服装|版型",
                    near,
                )
            ):
                continue
            title = term
            if len(tags) > 1 and len(tags[0]) >= 3:
                title = tags[0]
            if i <= 2:
                opening = re.search(r"(?:19|20)\d{2}年", caps[0][2])
                if opening:
                    title = opening[0] + "  ·  " + title
            first = 0 if i <= 2 else a
            if not any(t["start"] == first and t.get("asset") == file for _, t in pool):
                offer(
                    13,
                    first,
                    next_end(i, 2),
                    "illustration",
                    title,
                    asset=file,
                    box=portrait["box"],
                )
        if any(m in near for m in policy["flow_markers"]) and re.search(
            "效应|波动.{0,6}放大|放大.{0,6}波动", t
        ):
            title = re.search(r"[一-鿿]{2,3}效应", t)
            card(
                a,
                next_end(i, 4),
                [
                    title[0].lstrip("的是") if title else "波动传导",
                    "需求变化",
                    "波动放大",
                ],
                motion="wave",
            )
        if "、" in raw and not (i and "、" in caps[i - 1][2]):
            segment = re.split("[。；？！]", longtext)[0]
            items = [
                summary(x).removeprefix("到")
                for x in segment.split("，")[0].split("、")
            ]
            items = [x for x in items if 2 <= len(x) <= 4]
            if len(items) >= 3:
                head = label(caps[i - 1][2]) if i else ""
                if len(items) < 4 and len(items) == len(
                    segment.split("，")[0].split("、")
                ):
                    head = "三个关键点"
                card(
                    a,
                    next_end(i, 3),
                    [head or "关键环节", "  ·  ".join(items[:3])],
                    stages=items[:4],
                )
        for mark in policy["contrast_markers"]:
            if mark in t:
                left, right = t.split(mark, 1)
                left = summary(left.split("把")[-1]) or (
                    summary(caps[i - 1][2]) if i else ""
                )
                if mark != "而是":
                    left = left.split("从")[-1]
                right = summary(right.lstrip("了")) or (
                    summary(caps[i + 1][2]) if i + 1 < len(caps) else ""
                )
                if (
                    2 <= len(left) <= 10
                    and 2 <= len(right) <= 11
                    and not right.startswith(("的", "了", "是"))
                ):
                    offer(9, a, next_end(i, 2), "contrast", right, prefix=left)
        m = re.search(
            r"\d[\d,]*(?:\.\d+)?(?:亿元|亿|万元|万|元|%|倍|平方米|年|台|家|强|GB|TB)", t
        )
        if m and not re.search("号|月|财年", t):
            desc = summary(t[: m.start()]).rstrip("是约近达为有了")
            if m[0].endswith("年"):
                if "连续" in t:
                    offer(11, a, next_end(i, 2), "metric", m[0], label="连续保持")
                    continue
                if re.match(r"[12]\d{3}年", m[0]):
                    continue
                desc = label(t[m.end() :]) or desc
            if m[0].endswith("%"):
                desc = next(
                    (
                        x
                        for x in (
                            "同比上涨",
                            "同比上升",
                            "同比下降",
                            "同比增长",
                            "环比增长",
                            "环比下降",
                            "增长",
                            "下降",
                            "占比",
                        )
                        if x in t
                    ),
                    "",
                )
            if m[0].endswith("平方米"):
                desc = "建筑面积" if "盖" in near or "盖" in caps[i - 1][2] else "面积"
            if 2 <= len(desc) <= 9 and not re.search(r"\d", desc):
                offer(
                    11 if not m[0].endswith("%") else 8,
                    a,
                    next_end(i, 2),
                    "metric",
                    m[0],
                    label=desc,
                )
        if (
            raw.endswith(("？", "?"))
            and 4 <= len(t) <= 12
            and not t.endswith(("如何", "什么叫"))
        ):
            offer(7, a, next_end(i, 2), "question", t.rstrip("呢") + "？")
        if re.search(r"误区|个错误|致命错误", t) and "叫" in near:
            term = summary(near.split("叫", 1)[1].removeprefix("做"))
            phrase = re.split(r"就是|这种|然后|花个|再来|比如", term)[0]
            if 3 <= len(phrase) <= 10:
                offer(10, a, next_end(i, 2), "index", phrase)
    # Pair amounts with the metric spoken immediately before them, not the next percentage.
    for i, (a, b, t) in enumerate(caps[:-3]):
        parts = [clean(row[2]) for row in caps[i : i + 4]]
        if all(
            re.search(r"\d+(?:\.\d+)?(?:亿元|亿|万元|万|元)", parts[j])
            and "%" in parts[j + 1]
            for j in (0, 2)
        ):
            rows = [re.sub(r"(?<=\D)是(?=\d)", " ", parts[j]) for j in (0, 2)]
            if max(map(len, rows)) <= 12:
                offer(
                    18,
                    a,
                    caps[i + 3][1],
                    "sequence",
                    "业绩一览",
                    lines=["业绩一览", *rows],
                    delays=[0, 0.3, (caps[i + 2][0] - a) / 30],
                    box=portrait["box"],
                )
    for s in base:
        a, b, t = s["start"], s["end"], s["text"]
        if s["role"] in ("metric", "number", "illustration", "contrast", "question"):
            continue
        if s["role"] == "push":
            offer(2, a, b, "push", t)
        elif 2 <= len(t) <= 9:
            offer(5, a, b, s["role"], t)
    for l, r in cuts:
        # Keep a continuous full graphic across the edit; use terms from retained neighbors.
        lines = [
            summary(t).removeprefix("说").removeprefix("这是")
            for a, b, t in caps
            if b <= l and b >= l - 210
        ]
        lines = [x for x in lines if 2 <= len(x) <= 9]
        rhs = [
            summary(t)
            for a, b, t in caps
            if a >= r and a < r + 100 and 2 <= len(summary(t)) <= 9
        ]
        labels = list(dict.fromkeys((lines[-1:] + [x for x in rhs if x][:1])))
        if len(labels) == 2 and any(w in labels[1] for w in ("什么", "怎么")):
            labels = labels[:1]
        if not labels:
            raise ValueError("uncovered retake")
        if len(labels) == 1:
            labels.insert(0, "关键问题")
        offer(
            30,
            max(0, l - 60),
            min(n, r + 60),
            "sequence",
            labels[0],
            lines=labels,
            delays=[0.05, 0.72, 1.8],
            box=portrait["box"],
        )
    closure = "".join(c[2] for c in caps[-6:])
    final = closing_thesis(closure)
    if n >= 900 and final and len(final) <= 10:
        offer(
            16,
            max(caps[-4][0], n - 138),
            n,
            "sequence",
            final,
            lines=["核心观点", final],
            delays=[0.06, 0.55],
            box=portrait["box"],
        )
    meanings = semantic_cues(caps, facts)
    # Reserve the actual sentence for the relation, instead of using an unrelated zoom.
    for f in meanings:
        i, j = f["first"], f["last"]
        a = caps[i][0]
        if (
            f["kind"] == "contrast"
            and i
            and chapter.search(caps[i - 1][2])
            and a - caps[i - 1][0] < 65
        ):
            a = min(a + 29, caps[i - 1][0] + 66)
        b = min(n, a + 165, max(a + 76, caps[j][1] + 12))
        kind = f["kind"]
        common = dict(intent=kind, evidence=f["quote"])
        if kind == "contrast":
            offer(19, a, b, "contrast", f["right"], prefix=f["left"], **common)
        elif kind == "focus":
            offer(14, a, b, "emphasis", protected_focus(f, policy), **common)
        else:
            offer(
                23,
                a,
                min(n, max(a + 130, b)),
                "sequence",
                f["left"],
                lines=[f["left"], f["right"]],
                delays=[0.06, 0.65],
                motion=kind,
                box=portrait["box"],
                **common
            )
    chosen = []
    graphic = {"chapter", "sequence", "illustration", "number"}
    used = {}
    for priority, s in sorted(pool, key=lambda p: (-p[0], p[1]["start"])):
        a = s["start"]
        key = s.get("asset", s["text"])
        prev = used.get(key, [])
        if (
            prev
            and s.get("asset")
            and (
                len(prev) >= policy["max_asset_uses"]
                or min(abs(a - x) for x in prev) < policy["reuse_gap"]
            )
        ):
            continue
        gap = (
            policy["min_title_gap"]
            if priority >= 7
            else max(policy["min_title_gap"], int(rule["median_shot_frames"] * 0.86))
        )
        if any(
            abs(a - t["start"]) < gap
            or t["role"] in ("chapter", "sequence")
            and t["start"] <= a < t["end"]
            or any(
                t["start"] < r
                and l < t["end"]
                and a + gap > t["start"]
                and a < t["end"]
                for l, r in cuts
            )
            for t in chosen
        ):
            continue
        if any(a < r and s["end"] > l for l, r in cuts) and priority != 30:
            continue
        if s["role"] in graphic:
            s["end"] = max(s["end"], min(n, a + policy["min_card_frames"]))
        chosen.append(s)
        used.setdefault(key, []).append(a)
    for a, b, t in caps:
        if b - a < 26:
            continue
        if any(
            s["start"] < b + 30 and s["end"] > a - policy["max_presenter_hold"] // 2
            for s in chosen
        ):
            continue
        title = label(t)
        role = (
            "emphasis" if title and title != clean(t) and title not in used else "push"
        )
        chosen.append(dict(start=a, end=b, text=title or clean(t), role=role))
        used[title] = [a]
    bind_metric_changes(chosen, pool)
    chosen.sort(key=lambda s: s["start"])
    for s, t in zip(chosen, chosen[1:]):
        s["end"] = min(s["end"], t["start"])
        if (
            s["role"] in graphic
            and t["role"] in graphic
            and t["start"] - s["end"] < policy["min_panel_gap"]
        ):
            s["end"] = t["start"]
            s["carry_out"] = t["carry_in"] = True
    for s in chosen:
        if s["role"] == "illustration":
            s["box"] = portrait["box"]
        if s["role"] in ("sequence", "chapter"):
            s["delays"] = [min(x, (s["end"] - s["start"]) / 48) for x in s["delays"]]
        if s["role"] == "question" and any(
            clean(s["text"]) == clean(t)
            for a, b, t in caps
            if a < s["end"] and b > s["start"]
        ):
            s["role"] = "push"
        if s.get("intent") == "focus" and any(
            clean(s["text"]) == clean(t)
            for a, b, t in caps
            if a < s["end"] and b > s["start"]
        ):
            s["text"] = "聚焦 · " + s["text"]
        if s["role"] == "emphasis" and (
            len(s["text"]) < 2 or re.search(r"\d+[年月日号]$", s["text"])
        ):
            s["role"] = "push"
        if s["role"] == "emphasis" and clean(s["text"]) in [
            clean(t) for a, b, t in caps if a < s["end"] and b > s["start"]
        ]:
            s["role"] = "push"
    for l, r in cuts:
        if not any(
            s["start"] < l and s["end"] > r and s["role"] in graphic for s in chosen
        ):
            raise ValueError("retake not covered")
    if not chosen:
        raise ValueError("no supported scenes")
    for cap in caps:
        cap[2] = cap[2].strip("，。；、：,") or cap[2]
    for s in chosen:
        if s["role"] == "illustration" and any(
            clean(s["text"]) == clean(t)
            for a, b, t in caps
            if a < s["end"] and b > s["start"]
        ):
            s["text"] = "聚焦  ·  " + s["text"]
        if s["role"] in ("sequence", "chapter"):
            # Avoid a one-frame vanishing label when captions repeat a heading.
            lines = s["lines"]
            for j, line in enumerate(lines):
                if not any(
                    plain_chars(line) == plain_chars(t)
                    for a, b, t in caps
                    if a < s["end"] and b > s["start"]
                ):
                    continue
                if s["role"] == "chapter":
                    lines[j] = ("拆解  ·  " if not j else "聚焦  ·  ") + line
                elif re.search(r"\d", line):
                    lines[j] = (
                        "数据  ·  " + line
                        if "近" not in line
                        else line.replace("近", "接近")
                    )
                elif any(w in line for w in ("谁", "什么", "哪", "怎么")):
                    lines[j] = str(j + 1).zfill(2) + "   " + line + "？"
                elif line.count("·") >= 1:
                    lines[j] = "要点  ·  " + line
                else:
                    lines[j] = "聚焦  ·  " + line
    # Never fill a weak or redundant cue with repeated camera movement.
    filtered = []
    for s in chosen:
        if s["role"] == "emphasis" and not s.get("intent") and len(s["text"]) < 3:
            continue
        if s["role"] == "push" and n >= policy["quality"]["long_frames"]:
            if (
                not filtered
                or s["start"] - filtered[-1]["end"] < 120
                or filtered[-1]["role"] == "push"
            ):
                continue
        filtered.append(s)
    chosen = filtered
    quality = audit_plan(chosen, meanings, policy, n)
    return (
        caps,
        chosen,
        dict(
            quality=quality,
            proposals=len(pool),
            selected=len(chosen),
            catalog_hits=sum("asset" in s for s in chosen),
            median=rule["median_shot_frames"],
        ),
    )


def voice_events(x):
    # 5 ms at 12 kHz. Only digital loss is a hard stop. Abrupt onsets
    # include legitimate consonants and require contextual listening.
    if len(x) < 1200 or not np.isfinite(x).all():
        raise ValueError("invalid speech samples")
    rms = np.sqrt(np.mean(x[:len(x)//60*60].reshape(-1,60)**2,axis=1))
    events = []
    runs = np.flatnonzero(np.diff(np.r_[False,rms < 1e-6,False].astype(int))).reshape(-1,2)
    for a,b in runs:
        if 4 <= b-a <= 40 and a >= 2 and b+2 <= len(rms) and min(rms[a-2:a].mean(),rms[b:b+2].mean()) > .015:
            events.append(dict(ms=int(a*5),duration_ms=int((b-a)*5),kind="digital_gap"))
    for level, kind in [(rms, "check_onset"), (rms[::-1], "check_tail")]:
        prior = np.maximum.reduce([level[j:len(level)-4+j] for j in range(4)])
        for i in np.flatnonzero((level[4:] > .025) & (prior < .004)) + 4:
            if i + 3 <= len(level) and level[i:i+3].mean() > .024:
                at = i if kind == "check_onset" else len(level) - i
                events.append(dict(ms=int(at * 5), kind=kind))
    return sorted(events,key=lambda e:e["ms"])


def inspect_source_voice(video, original):
    x = np.frombuffer(subprocess.check_output(["ffmpeg","-v","error","-i",str(video),
        "-map","0:a:0","-ar","12000","-ac","1","-f","f32le","-"]),"<f4")
    events = voice_events(x)
    path = video.parent / "source-voice.json"
    path.write_text(json.dumps(dict(original=original,events=events,clock="source_ms")))
    if any(e["kind"]=="digital_gap" for e in events):
        raise ValueError("suspected source dropout: review source-voice.json before rendering")
    return sha(path)


def short_losses(x,y):
    # Retain the one-second correlation test. Also detect short missing
    # syllables even when background music fills the gap.
    n = min(len(x),len(y))//120*120
    if n < 360 or not np.isfinite(y).all():
        raise ValueError("invalid mix samples")
    a,b = (z[:n].reshape(-1,120) for z in (x,y))
    power = np.mean(a*a,axis=1)
    gain = np.mean(a*b,axis=1)/(power+1e-12)
    live = power > .015**2
    expected = np.median(gain[live]) if live.any() else 1
    lost = live & (gain < max(.02,expected*.15))
    runs = np.flatnonzero(np.diff(np.r_[False,lost,False].astype(int))).reshape(-1,2)
    return [[int(i*10),int(j*10)] for i,j in runs if j-i >= 3]


def verify_seconds(video, movie, receipt):
    """Check all one-second speech windows after projecting removals."""

    def audio(path):
        return np.frombuffer(
            subprocess.check_output(
                [
                    "ffmpeg",
                    "-v",
                    "error",
                    "-i",
                    str(path),
                    "-vn",
                    "-ar",
                    "12000",
                    "-ac",
                    "1",
                    "-f",
                    "f32le",
                    "-",
                ]
            ),
            "<f4",
        )

    x = audio(video)
    for a, b in reversed(receipt["cuts"]):
        x = np.concatenate([x[: 400 * a], x[400 * b :]])
    y = audio(movie)
    if abs(len(y) - len(x)) > 800:
        raise ValueError("master clock mismatch")
    rows = []
    for i in range(0, min(len(x), len(y)), 12000):
        a, b = x[i : i + 12000], y[i : i + 12000]
        m = min(len(a), len(b))
        a, b = a[:m], b[:m]
        rms = lambda w: float(np.sqrt(np.mean(w * w)))
        similarity = float(
            np.dot(a, b) / (np.linalg.norm(a) * np.linalg.norm(b) + 1e-10)
        )
        rows.append([i // 12000, rms(a), rms(b), similarity])
    failures = [
        t for t, src, dst, c in rows if src > 0.012 and (c < 0.58 or dst < 0.002)
    ]
    (movie.parent / "audio-seconds.json").write_text(json.dumps(rows))
    losses = short_losses(x,y)
    joins = []
    removed = 0
    for a,b in receipt["cuts"]:
        joins.append(round((a-removed)*1000/30))
        removed += b-a
    proof = movie.parent / "speech-continuity.json"
    proof.write_text(json.dumps(dict(missing_ms=losses, joins_ms=joins,
        clock="output_ms", listening="required")))
    if failures or losses:
        raise ValueError("speech mismatch in seconds " + str(failures[:20]) + " lost ms " + str(losses[:20]))
    return dict(
        digest=sha(movie.parent / "audio-seconds.json"),
        continuity=sha(proof),
        windows=len(rows),
        speech=sum(x[1] > 0.012 for x in rows),
        failed=failures,
    )
