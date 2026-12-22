"""Local candidate planner. No prior captions, projects or reference frames."""

import os, sys, json, sqlite3, hashlib, re, subprocess as sp
from pathlib import Path
import numpy as np
import cv2 as cv


def sha(path):
    with open(path, "rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def encode(data):
    return json.dumps(data, ensure_ascii=False, sort_keys=True)


def write(name, data):
    (out / name).write_text(encode(data))


def read(name):
    return json.loads((out / name).read_bytes())


def duration(path):
    cap = cv.VideoCapture(str(path))
    n = int(cap.get(7))
    if cap.get(5) != 30 or not 120 <= n <= 3600:
        raise ValueError("expected 4 to 120 seconds at 30 fps after normalization")
    return n


def prepare():
    with sqlite3.connect(
        Path(profiles).resolve().as_uri() + "?mode=ro", uri=True
    ) as db:
        prefs = resolve(db, user)
        row = db.execute(
            "SELECT mix_lufs,pcm_sha,method FROM template_audio WHERE release=? AND selector=?",
            (release, selector),
        ).fetchone()
    if not row or not -30 <= row[0] <= -12:
        raise ValueError("missing or invalid reference measurement")
    cap = cv.VideoCapture(str(src))
    if (
        not cap.isOpened()
        or cap.get(3) > cap.get(4)
        or not cap.get(5)
        or cap.get(7) / cap.get(5) > 120.01
    ):
        raise ValueError("portrait narration up to 120s required")
    bound = sha(src)
    sp.run(
        [
            "ffmpeg",
            "-v",
            "error",
            "-n",
            "-i",
            str(src),
            "-map",
            "0:v:0",
            "-map",
            "0:a:0",
            "-vf",
            "fps=30,scale=544:960:force_original_aspect_ratio=decrease,pad=544:960:(ow-iw)/2:(oh-ih)/2,setsar=1",
            "-c:v",
            "libx264",
            "-preset",
            "veryfast",
            "-crf",
            "14",
            "-threads",
            "4",
            "-ac",
            "1",
            "-ar",
            "48000",
            "-c:a",
            "alac",
            str(video),
        ],
        check=True,
    )
    if sha(src) != bound:
        raise ValueError("source changed")
    write(
        "input.json",
        dict(
            original=bound,
            source=sha(video),
            frames=duration(video),
            preferences=prefs,
            release=release,
            selector=selector,
            mix_lufs=row[0],
            reference_pcm=row[1],
            method=row[2],
            rule=sha(out / "rule.json"),
        ),
    )


def transcribe():
    from faster_whisper import WhisperModel

    info = read("input.json")
    if info["source"] != sha(video):
        raise ValueError("ASR input changed")

    pcm = sp.check_output(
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
    )
    cache = os.getenv("AF_MATCHED_ASR")
    if cache:
        prior = Path(cache)
        cached = prior / "asr.json"
        if sha(cached) != os.getenv("AF_MATCHED_ASR_SHA256"):
            raise ValueError("unexpected ASR digest")
        data = json.loads(cached.read_bytes())
        old = prior / "normalized.mp4"
        if data["source"] != sha(old) or data["model"] != sha(
            Path(model) / "model.bin"
        ):
            raise ValueError("mismatched ASR cache")
        if (
            sp.check_output(
                [
                    "ffmpeg",
                    "-v",
                    "error",
                    "-i",
                    str(old),
                    "-ar",
                    "16000",
                    "-ac",
                    "1",
                    "-f",
                    "f32le",
                    "-",
                ]
            )
            != pcm
        ):
            raise ValueError("different speech input")
        check_coverage(data["words"], np.frombuffer(pcm, dtype="<f4"))
        data.update(source=info["source"], prior_sha256=sha(cached))
        write("asr.json", data)
        return
    engine = WhisperModel(
        model, device="cpu", compute_type="int8", cpu_threads=4, local_files_only=True
    )
    segments, _ = engine.transcribe(
        np.frombuffer(pcm, dtype="<f4"),
        language="zh",
        word_timestamps=True,
        beam_size=4,
        condition_on_previous_text=False,
    )
    words = [
        dict(text=w.word, start=w.start, end=w.end, confidence=w.probability)
        for seg in segments
        for w in seg.words
    ]
    if not words:
        raise ValueError("no timed speech")
    check_coverage(words, np.frombuffer(pcm, dtype="<f4"))
    write(
        "asr.json",
        dict(source=info["source"], model=sha(Path(model) / "model.bin"), words=words),
    )


def check_coverage(words, audio):
    # A valid file duration alone cannot detect an omitted spoken opening.
    power = np.sqrt(
        (audio[: len(audio) // 1600 * 1600].reshape(-1, 1600) ** 2).mean(axis=1)
    )
    for a, b in zip(
        [0] + [w["end"] for w in words],
        [w["start"] for w in words] + [len(audio) / 16000],
    ):
        if (
            b - a >= 1.25
            and np.count_nonzero(power[round(a * 10) + 1 : round(b * 10) - 1] > 0.009)
            >= 6
        ):
            raise ValueError(f"untranscribed activity {a:.2f}..{b:.2f}s")


def catalog():
    path = os.getenv("AF_VIDEO_CATALOG")
    if not path:
        return [], [], []
    with sqlite3.connect(Path(path).resolve().as_uri() + "?mode=ro", uri=True) as db:
        return (
            db.execute(
                "SELECT alias,term,context FROM corrections ORDER BY length(alias) DESC,alias"
            ).fetchall(),
            db.execute(
                "SELECT file,sha,terms,credit FROM illustrations ORDER BY file"
            ).fetchall(),
            [
                v[0]
                for v in db.execute(
                    "SELECT term FROM highlights ORDER BY length(term) DESC,term"
                )
            ],
        )


def correct(text, confidence, terms):
    audit = []
    used = set()
    for alias, term, context in terms:
        if (
            not alias
            or len(alias) != len(term)
            or not (alias + term).isalpha()
            or not context
        ):
            raise ValueError("unsafe substitution")
        for match in re.finditer(re.escape(alias), text):
            a, b = match.span()
            if not any(
                key and key in text[max(0, a - 100) : b + 100]
                for key in context.split("|")
            ):
                continue
            if min(confidence[a:b]) >= 0.65 or used.intersection(range(a, b)):
                continue
            text = text[:a] + term + text[b:]
            used.update(range(a, b))
            audit.append(
                dict(
                    offset=a,
                    original=alias,
                    replacement=term,
                    reason="context and uncertain ASR",
                )
            )
    return text, audit


def stage_images(scenes, assets):
    images = []
    credits = []
    for file, digest, terms, credit in assets:
        targets = [s for s in scenes if s.get("asset") == file]
        if not targets:
            continue
        if (
            Path(file).name != file
            or not credit.strip()
            or Path(file).suffix.lower() not in (".jpg", ".png")
        ):
            raise ValueError("invalid catalog entry")
        path = Path(os.environ["AF_VIDEO_CATALOG"]).resolve().parent / file
        if path.is_symlink() or sha(path) != digest:
            raise ValueError("changed image")
        with (out / file).open("xb") as dst:
            dst.write(path.read_bytes())
        for s in targets:
            s["image"] = 2 + len(images)
        images.append([file, digest])
        credits.append(credit)
    return images, credits


def asset_match(text, assets):
    candidates = [
        (len(k), k, name)
        for name, _, terms, _ in assets
        for k in terms.split("|")
        if len(k) >= 2 and k in text
    ]
    return max(candidates, default=(0, None, None))[1:]


def captions(words, n, terms=(), audit=None):
    from opencc import OpenCC
    import jieba

    converter = OpenCC("t2s")
    text = ""
    times = []
    for w in words:
        s = w["text"].strip()
        text += s
        times.extend([(round(w["start"] * 30), round(w["end"] * 30))] * len(s))
    converted = converter.convert(text)
    if len(converted) != len(times):
        raise ValueError("normalization changed alignment")
    confidence = (
        [w["confidence"] for w in words for _ in w["text"].strip()] if terms else []
    )
    if terms:
        converted, changes = correct(converted, confidence, terms)
        if audit is not None:
            audit.extend(changes)
    groups = []
    left = 0
    bounds = set()
    for tok, a, b in jieba.tokenize(converted):
        bounds.add(b)
    for word in [row[1] for row in terms]:
        for m in re.finditer(re.escape(word), converted):
            bounds.difference_update(range(m.start() + 1, m.end()))
    for i in range(1, len(times) + 1):
        if i < len(times) and times[i][0] <= times[left][0]:
            continue
        if i < len(times) and times[i][0] - times[i - 1][1] <= 9:
            if re.match(r"[，。！？,.!?%]", converted[i]):
                continue
            if i not in bounds:
                continue
            if (
                i - left < 13
                and not re.search(r"[，。！？,.!?]$", converted[left:i])
                and not (
                    i - left >= 7
                    and converted[i:].startswith(
                        (
                            "因为",
                            "但是",
                            "所以",
                            "为什么",
                            "这就是",
                            "导致",
                            "第一",
                            "而是",
                            "不是",
                            "如果",
                            "作为",
                        )
                    )
                )
            ):
                continue
        end = min(n, times[i - 1][1] + 5, times[i][0] if i < len(times) else n)
        if end > times[left][0]:
            groups.append([times[left][0], end, converted[left:i]])
        left = i
    return groups


def focus(text):
    import jieba.posseg as pos

    number = re.search(
        r"(?:超过|近|约|逼近|反弹了|增长|下跌)?\d+(?:\.\d+)?(?:%|亿|万|倍|年|月|元)",
        text,
    )
    if number:
        return number.group()
    spans = []
    current = ""
    for token, tag in pos.cut(text):
        if tag.startswith("n") or tag == "eng":
            current += token
            if 2 <= len(current) <= 10:
                spans.append(current)
        else:
            current = ""
    return max(spans, key=len, default="")


def face_box(points):
    x, y, size = np.median(points, axis=0)
    side = int(np.clip(size * 1.94, 340, 544))
    return [
        int(np.clip(x - side * 0.5, 0, 544 - side)),
        int(np.clip(y - side * 0.47, 0, 960 - side)),
        side,
    ]


def faces(start, end):
    points = []
    for i in range(start, end, 9):
        cam.set(1, i)
        ok, im = cam.read()
        if not ok:
            raise ValueError("missing face frame")
        boxes = detector.detectMultiScale(
            cv.cvtColor(im, cv.COLOR_BGR2GRAY), 1.1, 5, minSize=(110, 110)
        )
        if len(boxes) != 1:
            continue
        x, y, w, h = boxes[0]
        points.append([x + w / 2, y + h / 2, w])
    if len(points) < 2:
        raise ValueError("unstable presenter detection")
    box = face_box(points)
    centers = [(y - box[1]) / box[2] for x, y, w in points]
    if min(centers) < 0.33 or max(centers) > 0.6:
        raise ValueError("presenter leaves crop")
    return box, round(float(np.median(centers)), 3)


def plan(caps, rule, assets=(), uncertain=(), vocabulary=()):
    cadence = rule["median_shot_frames"]
    candidates = []
    for idx, (a, b, text) in enumerate(caps):
        t = text.strip("，。！？,.!?")
        if b - a < 18 or len(t) < 3:
            continue
        label, file = asset_match(t, assets)
        numeric = re.search(
            r"(?:超过|近|约|逼近|反弹了|增长|下跌)?\d+(?:\.\d+)?(?:%|亿|万|倍|元)", t
        )
        neg = re.search(r"(?:不是|并非|而是|却是)(?:普通的)?([^，。,!?]{2,10})", t)
        if idx == 0:
            role, phrase, priority = "opening", t, 10
        elif label and b - a >= 36:
            role, phrase, priority = "illustration", label, 9
        elif numeric:
            role, phrase, priority = "number", numeric.group(), 8
        elif neg and rule["rhetorical_presentation"]["kind"] == "exclude_then_reveal":
            role, phrase, priority = "contrast", neg.group(), 7
            if len(phrase) <= 2:
                continue
        elif text.endswith(("?", "？")):
            role, phrase, priority = "question", t, 6
        else:
            phrase = (
                next((word for word in vocabulary if word in t), "")
                if vocabulary
                else focus(t)
            )
            if len(phrase) < 3 or phrase == t:
                continue
            role, priority = "emphasis", 4
        if role in ("emphasis", "number", "contrast") and any(
            a <= i < b and word and word in phrase for i, word in uncertain
        ):
            continue
        scene = dict(
            start=a,
            end=min(b, a + rule["sustained_cadence"]["p75_frames"]),
            text=phrase,
            role=role,
        )
        if role == "illustration":
            scene["asset"] = file
        candidates.append((priority, scene))
    selected = []
    for priority, s in sorted(candidates, key=lambda x: (-x[0], x[1]["start"])):
        if any(
            abs(s["start"] - prev["start"])
            < (cadence * 0.7 if priority >= 6 else cadence)
            for prev in selected
        ):
            continue
        if s["role"] in ("number", "illustration") and s["end"] - s["start"] >= 30:
            s["box"], s["center_y"] = faces(s["start"], s["end"])
        selected.append(s)
    if not selected:
        raise ValueError("no supported scenes")
    return sorted(selected, key=lambda s: s["start"])


def draw(i, cap, s, accent, base=2):
    ops = []

    def emit(operation, *args, **kw):
        ops.append([operation, args, kw])

    emit("shade", 0, ["fade", 480, 940, 0.67, 0])
    dst = base
    if s:
        t = (i - s["start"]) / 30
        text = s["text"]
        local = (i - s.get("reveal", s["start"])) / 30
        if s["role"] == "metric":
            emit("cover", base, 1 + 0.05 * min(1, t / 0.7), 0.5, 0.37)
            dst = base + 1
            emit("slide", dst, t, s["label"], 568, 34, "#fff9ed", 46, "l", "serif")
            emit("slide", dst, local, text, 650, 72, "#ffcb73", 42, "l", "serif")
            emit(
                "plate", dst, 45, 708, 446 * min(1, max(0, local) / 0.35), 4, "#ff5935"
            )
        elif s["role"] == "push":
            emit("cover", base, 1 + 0.08 * min(1, t / 0.6), 0.5, 0.36)
            dst = base + 1
        elif s["role"] == "index":
            emit("plate", dst, 48, 560, 448, 132, "#132d3d", 0.85 * min(1, t / 0.2))
            emit("plate", dst, 48, 560, 448 * min(1, t / 0.32), 5, "#ff5935")
            emit(
                "slide",
                dst,
                (t - 0.08) * 1.6,
                text,
                627,
                min(52, 406 // len(text)),
                "#ffcc78",
            )
        elif "image" in s:
            phase = (i - s["start"]) / (s["end"] - s["start"])
            ease = phase**2 if s.get("pace") == "accelerate" else 1 - (1 - phase) ** 2
            emit(
                "cover",
                s["image"],
                1.03 + 0.13 * ease,
                0.43 + 0.09 * ease,
                0.43,
                w=544,
                h=542,
            )
            emit("clone", 1)
            emit("paste", base + 2, base + 1)
            emit("shade", base + 2, ["fade", 270, 545, 0.94, 0])
            dst = base + 3
            emit("circle", dst, 0, t, 410, 382, 94, box=s["box"])
            emit("slide", dst, local, text, 608, 54, "#ffcf83", 42, "l", "serif")
            emit("plate", dst, 45, 665, 360 * min(1, t * 3), 4, "#ff5935")
            emit("mix", base, dst, min(1, t * 6, (s["end"] - i) / 5))
            dst += 1
        elif s["role"] == "contrast":
            prefix = s.get("prefix", text[:2])
            key = text if "prefix" in s else text[2:]
            emit("slide", dst, t, prefix, 565, 30, "#fff9ed", 49, "l")
            emit(
                "slide",
                dst,
                t - 0.1,
                key,
                631,
                min(50, 440 // len(key)),
                "#ffcf83",
                47,
                "l",
                "serif",
            )
            emit(
                "plate",
                dst,
                48,
                677,
                min(442, 49 * len(key)) * min(1, max(0, t - 0.1) * 3),
                5,
                "#ff5935",
            )
        elif s["role"] == "question":
            emit("cover", base, 1 + 0.11 * min(1, t * 4), 0.5, 0.36)
            dst = base + 1
            emit("plate", dst, 42, 577, 6, 72, "#ff5935")
            emit(
                "slide",
                dst,
                t,
                text + "？",
                615,
                min(48, 430 // (len(text) + 1)),
                "#ffcf83",
                66,
                "l",
                "serif",
            )
        elif "box" in s:
            emit("clone", 1)
            dst = base + 1
            if s.get("label"):
                emit("slide", dst, t, s["label"], 515, 29, "#fff9ed")
            emit("plate", dst, 53, 100, 438 * min(1, t / 0.35), 3, "#ffcc78")
            emit("circle", dst, 0, t + 0.12, 272, 301, 136, box=s["box"])
            t = max(0, local) * 1.6
            emit(
                "text",
                dst,
                text,
                587,
                min(77, 455 // len(text)),
                "#ffcf83",
                scale=0.76
                + 0.32 * min(1, t / 0.25)
                - 0.08 * min(1, max(0, t - 0.25) / 0.16),
                op=min(1, t / 0.14),
            )
            emit("plate", dst, 80, 656, 384 * min(1, t * 3), 4, accent)
        elif s["role"] == "opening":
            emit(
                "slide",
                dst,
                t,
                text,
                615,
                min(54, 463 // len(text)),
                "#ffce85",
                kind="serif",
            )
            emit("plate", dst, 64, 678, 416 * min(1, t * 3), 5, accent)
        else:
            emit(
                "strip",
                dst,
                local,
                text,
                627,
                48,
                bool(re.search("而是|却是", text)),
                contrast=not bool(re.search("而是|却是", text)),
            )
            if re.search("不是|并非", text):
                emit(
                    "plate",
                    dst,
                    96,
                    629,
                    352 * min(1, max(0, t - 0.3) * 4),
                    4,
                    "#6b1a22",
                )
    if cap:
        emit(
            "caption",
            dst,
            cap,
            783,
            36,
            "#fff9ed",
            kind="reg",
            stroke=3,
            outline="#13171b",
            limit=478,
        )
    return [ops, dst]


def safe_trims(words, n, samples):
    # Keep phoneme margins and cut only fully quiet, unclaimed audio blocks.
    quiet = np.max(np.abs(samples[: n * 1600].reshape(n, 1600)), axis=1) < 0.01
    for w in words:
        quiet[max(0, int(w["start"] * 30) - 3) : int(w["end"] * 30) + 4] = False
    runs = np.flatnonzero(np.diff(np.r_[False, quiet, False].astype(int))).reshape(
        -1, 2
    )
    return [[int(a + 4), int(b - 5)] for a, b in runs if b - a >= 21]


def source_jumps(path, count):
    stream = cv.VideoCapture(str(path))
    prev = None
    jumps = []
    try:
        for i in range(count):
            ok, img = stream.read()
            if not ok:
                raise ValueError("incomplete source cut scan")
            thumb = cv.resize(img[:600], (136, 150), interpolation=cv.INTER_AREA)
            if prev is not None:
                delta = float(cv.absdiff(prev, thumb).mean())
                if delta >= 12:
                    jumps.append([i, round(delta, 2)])
            prev = thumb
    finally:
        stream.release()
    return jumps


def bridge_plan(jumps, caps, scenes, words, samples, trims):
    bridges = []
    for left, right in zip(caps, caps[1:]):
        a, b = left[1], right[0]
        seams = [i for i, _ in jumps if a - 4 <= i <= b]
        if not seams or b - a < 9 or b - a > 60 or right[1] - b < 30:
            continue
        question = next(
            (s for s in scenes if s["start"] == b and s["role"] == "question"), None
        )
        indicator = re.search(
            r"([一二三四五六七八九两\d]+个)(核心指标|关键指标|关键问题|重要信号)",
            right[2],
        )
        if question:
            title = question["text"].rstrip("？?")
            if not 2 <= len(title) <= 10:
                continue
            label, headline = "?", title + "？"
        elif indicator:
            label, headline = indicator.groups()
        else:
            continue
        # Remove only unclaimed quiet blocks, leaving at least four frames on each side.
        lo, hi = a + 3, b - 4
        if (
            hi > lo
            and not any(l < b and r > a for l, r in trims)
            and not any(
                w["start"] * 30 < hi + 3 and w["end"] * 30 > lo - 3 for w in words
            )
            and np.max(np.abs(samples[lo * 1600 : hi * 1600])) < 0.01
        ):
            trims.append([lo, hi])
            trims.sort()
        start = min(a, seams[0]) - 8
        end = min(right[1], b + 55)
        if start < 0 or bridges and start < bridges[-1]["end"]:
            continue
        bridges.append(
            dict(
                start=start,
                end=end,
                label=label,
                title=headline,
                seams=seams,
                anchor=b,
                question=bool(question),
            )
        )
    return bridges


def bridge_frames(frames, bridges, trims, base):
    for item in bridges:
        start, end = item["start"], item["end"]

        def clock(i):
            return i - start - sum(max(0, min(i, r) - max(start, l)) for l, r in trims)

        for i in range(start, end):
            ops, dst = frames[i]
            captions = [cmd for cmd in ops if cmd[0] == "caption"]
            # Keep the camera stable across the return to the presenter.
            if item["question"] and i >= item["anchor"]:
                ops, dst = ops[:1], base
            else:
                ops = [cmd for cmd in ops if cmd[0] != "caption"]
            buf = base + sum(
                op in ("shade", "mix", "cover", "clone") for op, _, _ in ops
            )
            elapsed = clock(i)
            phase = min(1, elapsed / 8, (end - i) / 10)
            alpha = phase * phase * (3 - 2 * phase)

            def emit(op, *args, **kw):
                ops.append([op, args, kw])

            emit("clone", 1)
            u = min(1, elapsed / 20)
            gold = "#ffcf83"
            emit(
                "text",
                buf,
                item["label"],
                310,
                112 if item["question"] else 78,
                gold,
                kind="serif",
                scale=0.87 + 0.13 * (1 - (1 - u) ** 3),
            )
            emit("plate", buf, 272 - round(162 * u), 420, 2 * round(162 * u), 3, gold)
            emit(
                "slide",
                buf,
                (elapsed - 6) / 30,
                item["title"],
                512,
                min(68, 444 // len(item["title"])),
                "#fff9ed",
                272,
                "c",
                "serif",
            )
            for j in range(3):
                emit(
                    "dot",
                    buf,
                    [244 + 28 * j, 622],
                    round(4 + 3 * max(0, np.cos(elapsed * 0.24 - j))),
                    [255, 207, 131],
                    -1,
                )
            emit("mix", dst, buf, alpha)
            for op, args, kw in captions:
                emit(op, buf + 1, *args[1:], **kw)
            frames[i] = [ops, buf + 1]


def direct():
    global cam, detector
    info = read("input.json")
    rule = read("rule.json")
    asr = read("asr.json")
    if asr["source"] != info["source"] or sha(out / "rule.json") != info["rule"]:
        raise ValueError("stale inputs")
    cam = cv.VideoCapture(str(video))
    detector = cv.CascadeClassifier(
        cv.data.haarcascades + "haarcascade_frontalface_default.xml"
    )
    terms, assets, vocabulary = catalog()
    changes = []
    checked = os.getenv("AF_CHECKED_SCRIPT")
    script_record = None
    if checked:
        packet = read("alignment.json")
        script_record = read("script-review.json")
        if (
            checked != sha(out / "script-review.json")
            or script_record["alignment"] != sha(out / "alignment.json")
            or packet["asr_sha"] != sha(out / "asr.json")
            or packet["script_sha"] != sha(out / "manuscript.txt")
            or script_record["result"]["status"] != "checked"
        ):
            raise ValueError("unbound script review")
        choices = script_record["result"]["choices"]
        asr["words"] = apply(asr["words"], packet, choices)
        changes.extend(
            dict(
                offset=d["start"],
                original=d["asr"],
                replacement=d["script"],
                reason=c["reason"],
            )
            for d, c in zip(packet["differences"], choices)
            if c["action"] == "use_script"
        )
        write("checked-asr.json", asr)
    analysis = {}
    vectors = []
    if os.environ.get("AF_SEMANTIC_MODEL"):
        caps, scenes, analysis, vectors = semantic_plan(
            asr["words"],
            info,
            rule,
            terms,
            assets,
            vocabulary,
            changes,
            faces,
            video,
            checked=bool(checked),
        )
    else:
        caps = captions(asr["words"], info["frames"], () if checked else terms, changes)
        doubtful = [
            (round(w["start"] * 30), w["text"].strip())
            for w in asr["words"]
            if w["confidence"] < 0.55
        ]
        scenes = plan(caps, rule, assets, doubtful, vocabulary)
    images, credits = stage_images(scenes, assets)
    colors = rule["style_package"]["scene_colors"]
    frames = []
    for i in range(info["frames"]):
        scene = next((s for s in scenes if s["start"] <= i < s["end"]), None)
        cap = next((t for a, b, t in caps if a <= i < b), "")
        frames.append(draw(i, cap, scene, colors["reveal_accent"], 2 + len(images)))
    audio = np.frombuffer(
        sp.check_output(
            [
                "ffmpeg",
                "-v",
                "error",
                "-i",
                str(video),
                "-ar",
                "48000",
                "-ac",
                "1",
                "-f",
                "f32le",
                "-",
            ]
        ),
        dtype="<f4",
    )
    need = len(frames) * 1600
    if abs(len(audio) - need) > 3200:
        raise ValueError("audio duration mismatch")
    trims = safe_trims(
        asr["words"], len(frames), np.pad(audio, (0, max(0, need - len(audio))))
    )
    jumps = source_jumps(video, len(frames))
    bridges = bridge_plan(jumps, caps, scenes, asr["words"], audio, trims)
    for bridge in bridges:
        if bridge["question"]:
            for scene in scenes:
                if scene["start"] == bridge["anchor"]:
                    for i in range(bridge["end"], scene["end"]):
                        frames[i] = draw(
                            i,
                            next((t for a, b, t in caps if a <= i < b), ""),
                            None,
                            colors["reveal_accent"],
                            2 + len(images),
                        )
    bridge_frames(frames, bridges, trims, 2 + len(images))
    project = dict(
        source_jumps=jumps,
        bridges=bridges,
        silence_cuts=trims,
        retained_frames=analysis.get("retained_frames", len(frames)),
        version=1,
        source=info["source"],
        images=images,
        credits="Original presenter footage, generated graphics and procedural audio. "
        + " ".join(credits),
        style=dict(
            target_entry_frames=10,
            ink_outline="#F7E3A1",
            left_plate="#E6E7E4",
            right_plate=colors["evidence_main"],
        ),
        frames=frames,
        preferences=info["preferences"],
        audio_mode="auto",
    )
    write("project.json", project)
    director = dict(
        source_jumps=jumps,
        bridges=bridges,
        catalog_sha=(
            sha(os.environ["AF_VIDEO_CATALOG"])
            if os.getenv("AF_VIDEO_CATALOG")
            else None
        ),
        semantic=analysis,
        input=info,
        captions=caps,
        scenes=scenes,
        corrections=changes,
        uncertain_words=[w for w in asr["words"] if w["confidence"] < 0.55],
        asr_sha=sha(out / "asr.json"),
        project_sha=sha(out / "project.json"),
    )
    if checked:
        director["manuscript"] = dict(
            script_sha=packet["script_sha"],
            review_sha=checked,
            checked_asr_sha=sha(out / "checked-asr.json"),
            coverage=packet["coverage"],
        )
    body = encode(director)
    (out / "director.yaml").write_text(body)
    with sqlite3.connect(out / "run.sqlite") as db:
        db.execute(
            "CREATE TABLE sentence_vectors(start_frame INTEGER PRIMARY KEY,model TEXT,embedding BLOB)"
        )
        db.executemany(
            "INSERT INTO sentence_vectors VALUES(?,?,?)",
            [
                (c[0], analysis["model"], v.astype("<f4").tobytes())
                for c, v in zip(caps, vectors)
            ],
        )
        if checked:
            db.execute(
                "CREATE TABLE manuscript_review(script_sha TEXT, asr_sha TEXT, review TEXT)"
            )
            db.execute(
                "INSERT INTO manuscript_review VALUES(?,?,?)",
                (packet["script_sha"], packet["asr_sha"], encode(script_record)),
            )
        db.execute("CREATE TABLE director(sha TEXT PRIMARY KEY,body TEXT NOT NULL)")
        db.execute(
            "INSERT INTO director VALUES(?,?)", (sha(out / "director.yaml"), body)
        )


def repair():
    import jieba
    import re

    report = read("inspect.json")
    if report["pin"] != sha(out / "project.json"):
        raise ValueError("stale visual review")
    if not report["ranges"]:
        return
    project = read("project.json")
    director = read("director.yaml")
    if director["project_sha"] != report["pin"]:
        raise ValueError("stale director")
    for item in report["ranges"]:
        for idx in range(item["start"], item["end"]):
            ops, dest = project["frames"][idx]
            cap = next(a[1] for op, a, k in ops if op == "caption")
            for op, a, k in ops:
                if op == "caption" and "small_type" in item["issues"]:
                    breaks = [
                        b
                        for w, _, b in jieba.tokenize(cap)
                        if 2 <= b <= len(cap) - 2 and cap[b] not in "，、,.。!?？%"
                    ]
                    if not breaks:
                        raise ValueError("no safe line break")
                    k["wrap"] = min(breaks, key=lambda b: abs(b - len(cap) / 2))
            if "duplicate" in item["issues"]:

                def keep(op, a, k):
                    if op not in ("text", "slide", "strip", "header"):
                        return True
                    label = a[1 if op == "text" else 2]
                    return re.sub(r"[^\w%]", "", label) != re.sub(r"[^\w%]", "", cap)

                project["frames"][idx][0] = [cmd for cmd in ops if keep(*cmd)]
    (out / "project.json").rename(out / "initial-project.json")
    write("project.json", project)
    director.update(project_sha=sha(out / "project.json"), repair=report)
    write("director.yaml", director)
    with sqlite3.connect(out / "run.sqlite") as db:
        db.execute(
            "INSERT INTO director VALUES (?,?)",
            (sha(out / "director.yaml"), (out / "director.yaml").read_text()),
        )


def measure(path):
    log = sp.run(
        [
            "ffmpeg",
            "-hide_banner",
            "-i",
            str(path),
            "-af",
            "ebur128=peak=true",
            "-f",
            "null",
            "-",
        ],
        capture_output=True,
        check=True,
        text=True,
    ).stderr.split("Summary:")[-1]
    return [float(re.search(k + r":\s*(-?[0-9.]+)", log)[1]) for k in ("I", "Peak")]


def finish():
    dry = out / "candidate.mp4"
    target = read("input.json")["mix_lufs"]
    receipt = read("verification.json")
    if sha(dry) != receipt["sha256"] or sha(out / "project.json") != receipt["project"]:
        raise ValueError("unbound candidate")
    before = measure(dry)
    dest = out / "mixed.mp4"
    sp.run(
        [
            "ffmpeg",
            "-v",
            "error",
            "-n",
            "-i",
            str(dry),
            "-c:v",
            "copy",
            "-af",
            f"volume={target-before[0]}dB,alimiter=limit=0.79:level=false:latency=true",
            "-c:a",
            "aac",
            "-b:a",
            "192k",
            "-ar",
            "48000",
            "-movflags",
            "+faststart",
            str(dest),
        ],
        check=True,
    )
    after = measure(dest)
    if (
        abs(after[0] - target) > 1
        or after[1] > -0.5
        or duration(dest) != receipt["frames"]
    ):
        raise ValueError(f"mix failed {after}")
    result = dict(
        status="technical_candidate",
        before=before,
        after=after,
        sha=sha(dest),
        director=sha(out / "director.yaml"),
        verification=receipt,
    )
    with sqlite3.connect(out / "run.sqlite") as db:
        db.execute(
            "CREATE TABLE IF NOT EXISTS measurements(director_sha TEXT,report TEXT)"
        )
        db.execute(
            "INSERT INTO measurements VALUES(?,?)", (result["director"], encode(result))
        )
    write("result.json", result)
    dest.rename(out / "pending-review.mp4")
    print(encode(result))


if __name__ == "__main__":
    stage, source, root, model, profiles, user, release, selector = sys.argv[1:]
    src = Path(source)
    out = Path(root)
    video = out / "normalized.mp4"
    {
        "prepare": prepare,
        "transcribe": transcribe,
        "direct": direct,
        "repair": repair,
        "finish": finish,
    }[stage]()
