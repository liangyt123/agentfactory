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
    if cap.get(5) != 30 or n < 120:
        raise ValueError("expected at least 4 seconds at 30 fps after normalization")
    return n


def program_header(profiles, user, caps):
    with sqlite3.connect(
        Path(profiles).resolve().as_uri() + "?mode=ro", uri=True
    ) as db:
        if not db.execute(
            "SELECT 1 FROM sqlite_master WHERE type='table' AND name='video_brand'"
        ).fetchone():
            return ""
        row = db.execute(
            "SELECT channel FROM video_brand WHERE user_id=?", (user,)
        ).fetchone()
    if not row:
        return ""
    if not re.fullmatch(r"[a-zA-Z0-9一-鿿 ]{1,8}", row[0]) or not row[0].strip():
        raise ValueError("invalid channel")
    from collections import Counter
    import jieba

    candidates = Counter(
        w
        for _, _, text in caps
        for w in jieba.cut(text)
        if re.fullmatch(r"[一-鿿A-Za-z]{3,6}", w)
    )
    ranked = candidates.most_common(2)
    if (
        ranked
        and ranked[0][1] >= 4
        and (len(ranked) == 1 or ranked[0][1] >= 2 * ranked[1][1])
        and any(ranked[0][0] in text for _, _, text in caps[:10])
    ):
        return row[0] + "   /   " + ranked[0][0]
    return row[0]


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
    if not cap.isOpened() or cap.get(3) > cap.get(4) or not cap.get(5):
        raise ValueError("portrait narration required")
    bound = sha(src)
    prior = os.getenv("AF_MATCHED_ASR")
    if prior:
        prior = Path(prior)
        prev = json.loads((prior / "input.json").read_text())
        if (
            prev["original"] != bound
            or sha(prior / "normalized.mp4") != prev["source"]
            or sha(prior / "input.json") != os.environ["AF_PRIOR_INPUT_SHA"]
        ):
            raise ValueError("unbound normalization")
        os.link(prior / "normalized.mp4", video)
    else:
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
    if prior and prev.get("voice_pickup"):
        raise ValueError("use the original unmodified normalization")
    pickup = None
    if os.getenv("AF_VOICE_ACCEPT") and not os.getenv("AF_VOICE_PLAN"):
        raise ValueError("missing approved voice plan")
    if os.getenv("AF_VOICE_PLAN") or os.getenv("AF_VOICE_CASES"):
        sp.run([sys.executable, "-c", os.environ["AF_VOICE_WORKER"],
                str(video), str(out), str(model)], check=True)
        if os.getenv("AF_VOICE_PLAN"):
            pickup = sha(out / "voice-review.json")
    source_voice = inspect_source_voice(video, bound)
    write(
        "input.json",
        dict(
            original=bound,
            voice_scan=source_voice,
            voice_pickup=pickup,
            master=make_master(src, out, bound, duration(video)),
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
    cache = None if info.get("voice_pickup") else os.getenv("AF_MATCHED_ASR")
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
            s["credit"] = credit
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


def draw_mechanism(emit, dst, kind, phase):
    # Dimensionless explanatory motion. Never invent business quantities.
    p = min(1.0, phase * 1.14)
    cream = [255, 239, 210]
    gold = [255, 195, 102]

    def segment(x, y, u, v, col=gold, thickness=4):
        emit("line", dst, [int(x), int(y)], [int(u), int(v)], col, thickness)

    def dot(x, y, r=6, col=cream):
        emit("dot", dst, [int(x), int(y)], r, col, -1)

    if kind == "amplify":
        segment(62, 667, 482, 667, [174, 74, 63], 2)
        last = (62, 667)
        for k in range(1, 1 + int(84 * p)):
            pt = (62 + k * 5, 667 - int((8 + 52 * k / 84) * np.sin(k * np.pi / 10)))
            segment(*last, *pt)
            last = pt
        dot(*last)
    elif kind == "balance":
        for k in range(21):
            x = 72 + 20 * k
            segment(x, 690, x, 690 - (18 if k % 5 == 0 else 8), cream, 2)
        segment(272, 615, 272, 708, gold, 3)
        x = 272 + int(164 * np.cos(p * 13) * np.exp(-4.2 * p) * (1 - p))
        emit("plate", dst, min(x, 272), 650, max(1, abs(272 - x)), 8, "#ffbe77")
        dot(x, 650, 11)
    elif kind == "flow":
        for row in range(3):
            y = 616 + row * 44
            segment(76, y, 467, y, [168, 74, 62], 3)
            for k in range(3):
                x = (
                    72
                    + k * 65
                    + int((210 - row * 21) * min(1, max(0, p * 1.6 - row * 0.25)))
                )
                emit(
                    "plate",
                    dst,
                    x,
                    y - 11,
                    49,
                    22,
                    ["#ffbe77", "#fff4da", "#f07b50"][row],
                )
            dot(470, y, 6)
    else:
        for j in range(2):
            y = 632 + 58 * j
            left, right = (90, 454) if not j else (454, 90)
            direction = 1 - 2 * j
            segment(left, y, right, y)
            for sign in (-1, 1):
                segment(right, y, right - direction * 20, y + sign * 13)
            dot(left + (right - left) * min(1, max(0, p * 2 - j)), y, 9)
        for x in (74, 470):
            emit("plate", dst, x - 6, 614, 12, 94, "#fff0cc")


def draw(i, cap, s, accent, base=2, header=""):
    ops = []

    def emit(operation, *args, **kw):
        ops.append([operation, list(args), kw])

    if globals().get("camera_zoom", 1) > 1:
        # Reframe the presenter while preserving the original inset source.
        emit("cover", 0, camera_zoom, 0.5, 1.0)
        emit("shade", base, ["fade", 458, 945, 0.72, 0])
        base += 1
    else:
        emit("shade", 0, ["fade", 480, 940, 0.67, 0])
    dst = base
    if s:
        t = (i - s["start"]) / 30
        text = s["text"]
        local = (i - s.get("reveal", s["start"])) / 30
        if s["role"] in ("sequence", "chapter"):
            emit("clone", 1)
            dst = base + 1
            if header:
                emit("plate", dst, 44, 103, 5, 29, "#ffce85")
                emit("slide", dst, t, header, 118, 21, "#fff9ed", 62, "l")
            chapter = s["role"] == "chapter"
            if chapter:
                emit("circle", dst, 0, t + 0.12, 272, 300, 112, box=s["box"])
            else:
                emit("circle", dst, 0, t + 0.25, 272, 262, 103, box=s["box"])
            for j, line in enumerate(s["lines"]):
                delay = (
                    0.16 + j * 0.42
                    if chapter
                    else [0.07, 0.65, min(3.8, (s["end"] - s["start"]) / 60)][j]
                )
                delay = s.get("delays", [delay] * len(s["lines"]))[j]
                emit(
                    "slide",
                    dst,
                    t - delay,
                    line,
                    (526 + j * 100 if chapter else 439 + j * 99),
                    min(62 if j == 0 else 46, 456 // len(line)),
                    "#ffcd76" if j == 0 else "#fffaf1",
                    272,
                    "c",
                    "serif",
                )
            emit(
                "plate",
                dst,
                62,
                580 if chapter else 487,
                420 * min(1, t * 3),
                3,
                "#ffd085",
            )
            if not chapter:
                phase = (i - s["start"]) / (s["end"] - s["start"])
                if s.get("motion") in ("flow", "balance", "feedback", "amplify"):
                    draw_mechanism(emit, dst, s["motion"], phase)
                elif s.get("motion") == "wave":
                    for q in range(41):
                        amp = 7 if t < 4.25 else 7 + min(1, (t - 4.25) * 1.5) * 24
                        high = round(amp * (0.55 + 0.45 * np.cos(t * 5 - q * 0.49)))
                        emit(
                            "plate",
                            dst,
                            72 + 10 * q,
                            700 - high,
                            6,
                            2 * high,
                            "#ffcd76",
                        )
                else:
                    # Sequential workflow. Advance the highlighted step on its spoken beat.
                    labels = s.get("stages", [])
                    if labels:
                        for j, name in enumerate(labels):
                            x = round(272 + (j - (len(labels) - 1) / 2) * 132)
                            local_phase = phase * len(labels) - j
                            onset = min(1, max(0, local_phase * 2.7))
                            emit("plate", dst, x - 58, 682, 116, 46, "#a52733")
                            if onset:
                                emit(
                                    "plate",
                                    dst,
                                    x - 58,
                                    682,
                                    116 * onset,
                                    46,
                                    "#ffcf83",
                                )
                            emit(
                                "text",
                                dst,
                                f"{j+1} {name}",
                                705,
                                20,
                                "#68101c" if onset > 0.58 else "#fff9ed",
                                x,
                            )
                    progress = (
                        0
                        if t < 0.15
                        else min(
                            1,
                            (t - 0.15)
                            / (max(0.2, (s["end"] - s["start"]) / 30 - 0.15)),
                        )
                    )
                    emit("plate", dst, 62, 485, 420 * progress, 7, "#fc9a4d")
                    emit(
                        "dot",
                        dst,
                        [62 + round(420 * progress), 488],
                        9,
                        [255, 236, 183],
                        -1,
                    )
                    if len(s["lines"]) > 1:
                        for j, line in enumerate(s["lines"][1:]):
                            if t > s["delays"][j + 1] + 0.25 and (
                                j == len(s["lines"]) - 2 or t < s["delays"][j + 2]
                            ):
                                span = (
                                    s["delays"][j + 2]
                                    if j < len(s["lines"]) - 2
                                    else (s["end"] - s["start"]) / 30
                                )
                                u = (t - s["delays"][j + 1] - 0.25) / max(
                                    0.1, span - s["delays"][j + 1] - 0.25
                                )
                                emit(
                                    "plate",
                                    dst,
                                    86,
                                    578 + j * 99,
                                    372 * min(1, u),
                                    6,
                                    "#f2a455",
                                )
        elif s["role"] == "metric":
            emit("cover", base, 1 + 0.05 * min(1, t / 0.7), 0.5, 0.72)
            dst = base + 1
            current = s["label"]
            for onset, label in s.get("label_changes", []):
                if i >= onset:
                    current = label
            emit("slide", dst, t, current, 594, 32, "#fff9ed", 46, "l", "serif")
            emit("slide", dst, local, text, 661, 68, "#ffcb73", 42, "l", "serif")
            emit(
                "plate", dst, 45, 708, 446 * min(1, max(0, local) / 0.35), 4, "#ff5935"
            )
        elif s["role"] == "push":
            emit("cover", base, 1 + 0.08 * min(1, t / 0.6), 0.5, 0.70)
            dst = base + 1
        elif s["role"] == "index":
            emit("plate", dst, 48, 584, 448, 104, "#132d3d", 0.85 * min(1, t / 0.2))
            emit("plate", dst, 48, 584, 448 * min(1, t / 0.32), 5, "#ff5935")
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
            emit("circle", dst, 0, t + 0.25, 410, 382, 94, box=s["box"])
            emit(
                "slide",
                dst,
                local,
                text,
                608,
                min(51, 444 // len(text)),
                "#ffcf83",
                272,
                "c",
                "serif",
            )
            emit("plate", dst, 68, 665, 408 * min(1, t * 3), 4, "#ff5935")
            for onset, end, value in s.get("timed_metrics", []):
                if onset <= i < end:
                    emit("slide", dst, (i-onset)/30, value, 704, 40, "#fff9ed")
            emit(
                "mix",
                base,
                dst,
                min(
                    1,
                    (t + 0.18 if s.get("carry_in") else t) * 6,
                    1 if s.get("carry_out") else (s["end"] - i) / 5,
                ),
            )
            dst += 1
        elif s["role"] == "contrast":
            prefix = s.get("prefix", text[:2])
            key = text if "prefix" in s else text[2:]
            emit("slide", dst, t, prefix, 598, 30, "#fff9ed", 49, "l")
            emit(
                "slide",
                dst,
                t - 0.1,
                key,
                653,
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
                699,
                min(442, 49 * len(key)) * min(1, max(0, t - 0.1) * 3),
                5,
                "#ff5935",
            )
        elif s["role"] == "question":
            emit("cover", base, 1 + 0.11 * min(1, t * 4), 0.5, 0.70)
            dst = base + 1
            emit("plate", dst, 42, 577, 6, 72, "#ff5935")
            emit(
                "slide",
                dst,
                t,
                text.rstrip("？") + "？",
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
    if (
        s
        and s["role"] in ("sequence", "chapter", "number")
        and any(c[0] == "clone" for c in ops)
    ):
        # The opaque card does not need a full resolution presenter background.
        while ops[0][0] in ("cover", "shade"):
            ops.pop(0)
            for op, args, kw in ops:
                if args[0] >= 2 and op != "clone":
                    args[0] -= 1
            dst -= 1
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


def align_card_returns(scenes, captions, jumps, cuts):
    """Hide a nearby source edit behind the cut from a live inset to full frame."""
    changed = []
    for scene in scenes:
        if scene["role"] != "sequence" or scene.get("motion"):
            continue
        end = scene["end"]
        # Never stretch across a second cue or expose a very short solo shot.
        limit = next((b for a, b, _ in captions if a == end), end)
        limit = min(limit, min((s["start"] for s in scenes if s["start"] >= end),
                               default=limit))
        nearby = [i for i, _ in jumps if end <= i <= end + 15]
        if len(nearby) != 1 or nearby[0] == end:
            continue
        seam = nearby[0]
        if seam + 15 > limit or any(a < seam + 15 and b > end for a, b in cuts):
            continue
        if any(seam < i < seam + 15 for i, _ in jumps):
            continue
        scene["end"] = seam
        changed.append([end, seam])
    return changed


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


def join_number_panels(scenes):
    # Extend the preceding card, never move the next spoken emphasis or change audio.
    for left, right in zip(scenes, scenes[1:]):
        if (
            all(
                s.get("role") == "number" and "box" in s and "image" not in s
                for s in (left, right)
            )
            and 0 < right["start"] - left["end"] < 24
        ):
            left["original_end"] = left["end"]
            left["end"] = right["start"]


if __package__:
    from .media_plan import media_profile, compose_media, media_distribution, allocate_media, chapter_coverage
elif "media_profile" not in globals():
    from media_plan import media_profile, compose_media, media_distribution, allocate_media, chapter_coverage


def edge_plan(events, cuts, audio, exclude=()):
    """Treat isolated transients conservatively. Never delete or synthesize speech."""
    cues = []
    for e in events:
        k, t = e["kind"], e["ms"]
        i = t*48
        if k not in ("check_onset","check_tail") or not 2400 <= i < len(audio)-2400:
            continue
        if any(a*1600-2400 <= i <= b*1600+2400 for a,b in cuts):
            continue
        if exclude and exclude[0]-50 <= t <= exclude[1]+50:
            continue
        if any(abs(t-u["ms"]) < 60 for u in events if u is not e):
            continue
        quiet, onset = ((audio[i-960:i],audio[i:i+240]) if k=="check_onset"
                        else (audio[i:i+960],audio[i-240:i]))
        if np.mean(quiet**2) <= .006**2 and np.mean(onset**2) >= .02**2:
            cues.append([k[6:],t])
    return cues


def retry_speech(points, trims, repairs, audio, protected=()):
    """Restore nearby room tone and balance clear level steps across a pause."""
    def safe(ms):
        return not protected or ms < protected[0]-400 or ms > protected[1]+400
    points = sorted(set(t for t in points if safe(t)))
    kept = [[a,b] for a,b in trims if not any(a*1000-2400 <= t*30 <= b*1000+2400 for t in points)]
    result = [r for r in repairs if r[0] != "join" or
              not any(round(b*1000/30)==r[1] for a,b in trims if [a,b] not in kept)]
    for t in points:
        if t < 400 or (t+400)*48 >= len(audio):
            continue
        chunk = audio[(t-400)*48:(t+400)*48].reshape(-1,240)
        power = np.mean(chunk**2,axis=1)
        gaps = np.flatnonzero(np.diff(np.r_[False,power<.009**2,False].astype(int))).reshape(-1,2)
        near = [(max(a-80,80-b,0),a,b) for a,b in gaps if b-a>=16 and a>=24 and b<=136]
        if not near:
            continue
        distance,a,b = min(near)
        if distance>16:
            continue
        left,right = [np.mean(np.sort(v)[-12:]) for v in (power[a-24:a],power[b:b+24])]
        if min(left,right)<.018**2 or max(left,right)<1.8*min(left,right):
            continue
        ms = int(t+(b-80)*5)
        if not any(k.startswith("level_") and abs(ms-u)<250 for k,u in result):
            result.append(["level_up" if left>right else "level_down",ms])
    return result,kept


def speech_plan(info, events, pickups, trims, audio):
    """Optional reviewed source-clock feedback, bound to this exact recording."""
    path = os.getenv("AF_SPEECH_PLAN")
    if not path:
        exclude = read("voice-review.json")["target_ms"] if info.get("voice_pickup") else ()
        return edge_plan(events,pickups+trims,audio,exclude), trims
    data = Path(path).read_bytes()
    if hashlib.sha256(data).hexdigest() != os.environ.get("AF_SPEECH_PIN"):
        raise ValueError("unbound speech feedback")
    plan = json.loads(data)
    if plan["source"] != info["source"] or not plan["reason"].strip():
        raise ValueError("stale speech feedback")
    permitted = {("join", round(b*1000/30)) for a,b in pickups}
    permitted.update((e["kind"][6:], e["ms"]) for e in events
                     if e["kind"] in ("check_onset", "check_tail"))
    cues = plan["repairs"]
    if len(set(map(tuple, cues))) != len(cues) or not set(map(tuple, cues)) <= permitted:
        raise ValueError("unverified speech location")
    result = list(trims)
    for a,b in plan["quiet_trims"]:
        if not (0 < a < b < info["frames"] and b-a <= 6) or any(
            l < b and r > a for l,r in pickups + result
        ) or np.max(abs(audio[a*1600:b*1600])) >= .01:
            raise ValueError("unsafe feedback trim")
        result.append([a,b])
    for mode,a in plan.get("narration_pauses",[]):
        if mode not in ("contrast","linked") or not any(a==l for l,r in plan["quiet_trims"]):
            raise ValueError("missing reviewed pause")
        cues.append([mode,round(a*1000/30)])
    return cues, sorted(result)


def voice_ranges(proof):
    return [i["target_ms"] for i in proof.get("items",[proof])]


def direct():
    global cam, detector, camera_zoom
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
        transcript = script_record["result"].get("transcript")
        if transcript:
            asr["words"], changes = restore_clock(asr["words"], packet, transcript)
        else:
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
    policy = load_policy(out)
    vocabulary = list(dict.fromkeys(policy.get("protected_phrases", []) + vocabulary))
    assets, rejected = screen_assets(assets, policy)
    distribution, routes = media_profile(info)
    available_assets = assets
    if distribution and info["frames"] >= policy["quality"]["long_frames"]:
        assets = []
    facts = script_record["result"].get("facts", []) if checked else []
    if checked and info["frames"] >= policy["quality"]["long_frames"] and not facts:
        raise ValueError("long manuscript needs grounded semantic evidence")
    pickups = retakes(
        asr["words"], read("alignment.json")["script"] if checked else "", policy, video
    )
    write("retakes.json", pickups)
    if info.get("voice_scan") != sha(out / "source-voice.json"):
        raise ValueError("stale speech preflight")
    camera_zoom, portrait = measure_portrait(video, info["frames"], detector, policy)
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
            lambda a, b: (portrait["box"], portrait["cy"]),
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
    caps, scenes, trace = compose_story(
        caps, scenes, pickups, assets, portrait, policy, info["frames"], rule, facts
    )
    if distribution and info["frames"] >= policy["quality"]["long_frames"]:
        assets = available_assets
        scenes = (compose_media(scenes, caps, routes, assets, portrait, pickups) if routes
                  else allocate_media(scenes, caps, assets, portrait, pickups))
        trace["quality"] = audit_plan(scenes, trace["quality"]["facts"], policy, info["frames"])
        trace.update(selected=len(scenes), catalog_hits=sum("asset" in s for s in scenes))
    analysis.update(
        policy=sha(out / "narrative.yaml"),
        portrait=portrait,
        decisions=trace,
        rejected_media=rejected,
        retakes=pickups,
    )
    header = program_header(profiles, user, caps)
    join_number_panels(scenes)
    jumps = source_jumps(video, info["frames"])
    analysis["aligned_card_returns"] = align_card_returns(scenes, caps, jumps, pickups)
    images, credits = stage_images(scenes, assets)
    colors = rule["style_package"]["scene_colors"]
    frames = []
    for i in range(info["frames"]):
        scene = next((s for s in scenes if s["start"] <= i < s["end"]), None)
        cap = next((t for a, b, t in caps if a <= i < b), "")
        frames.append(
            draw(i, cap, scene, colors["reveal_accent"], 2 + len(images), header)
        )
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
    trims = [[a, b] for a, b in trims if not any(a < e and b > l for l, e in pickups)]
    repairs, trims = speech_plan(info, read("source-voice.json")["events"], pickups, trims, audio)
    analysis["speech_repairs"] = repairs
    analysis["speech_events"] = read("source-voice.json")["events"]
    if os.getenv("AF_SPEECH_RECHECK"):
        retry = json.loads(os.environ["AF_SPEECH_RECHECK"])
        if retry["source"] != info["source"]:
            raise ValueError("stale speech recheck")
        for t in retry["points"]:
            if type(t) is not int or not 0 <= t*30 < info["frames"]*1000:
                raise ValueError("invalid speech recheck")
            analysis["speech_events"].append(dict(ms=t, kind="previous_rejection"))
        if not os.getenv("AF_SPEECH_PLAN"):
            protected = read("voice-review.json")["target_ms"] if info.get("voice_pickup") else ()
            before_retry = list(trims)
            repairs,trims = retry_speech(retry["points"],trims,repairs,audio,protected)
            analysis["restored_pauses"] = [c for c in before_retry if c not in trims]
            analysis["speech_repairs"] = repairs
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
    if info.get("voice_pickup"):
        proof = read("voice-review.json")
        if (sha(out / "voice-review.json") != info["voice_pickup"] or
                (not proof["accepted_review"] and not (proof.get("auto_applied") and proof["plan"]==os.getenv("AF_VOICE_PIN"))) or proof["clip"] != sha(out / "pickup.f32")):
            raise ValueError("unapproved replacement audio")
        spans = voice_ranges(proof)
        if proof.get("auto_applied"):
            repairs[:] = [[k,t] for k,t in repairs if not any(l-150<=t<=r+150 for l,r in spans)]
        if any(any(a*100 < hi*3 and b*100 > lo*3 for a,b in pickups + trims)
                or any(lo-25 <= ms <= hi+25 for _,ms in repairs) for lo,hi in spans):
            raise ValueError("edit overlaps replacement speech")
        analysis["synthetic_speech"] = proof
    project = dict(
        source_jumps=jumps,
        bridges=bridges,
        reviewed_retakes=pickups,
        master=info.get("master"),
        silence_cuts=trims,
        speech_repairs=repairs,
        retained_frames=analysis.get("retained_frames", len(frames)),
        version=1,
        source=info["source"],
        images=images,
        credits=("Contains AI-generated replacement speech. " if info.get("voice_pickup") else "") + "Original presenter footage, generated graphics and procedural audio. "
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
    if distribution and len(frames) >= policy["quality"]["long_frames"]:
        analysis["media_profile"] = distribution
        try:
            retained_cuts = pickups + trims + [(project["retained_frames"], len(frames))]
            analysis["media_distribution"] = media_distribution(frames, retained_cuts, distribution)
            analysis["media_chapters"] = chapter_coverage(scenes, frames, retained_cuts)
        except ValueError as exc:
            write("media-gaps.json", dict(reason=str(exc), source=info["source"], rule=info["rule"],
                cues=[c for c in caps if not any(s["start"] <= c[0] < s["end"]
                      and s["role"] in ("sequence","chapter","illustration") for s in scenes)]))
            raise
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
        db.execute("CREATE TABLE editorial_rules(pin TEXT PRIMARY KEY, body TEXT)")
        db.execute(
            "INSERT INTO editorial_rules VALUES(?,?)",
            (analysis["policy"], (out / "narrative.yaml").read_text()),
        )
        db.execute(
            "CREATE TABLE editorial_events(frame INTEGER, kind TEXT, evidence TEXT)"
        )
        db.executemany(
            "INSERT INTO editorial_events VALUES(?,?,?)",
            [(s["start"], s["role"], encode(s)) for s in scenes]
            + [(a, "retake", encode([a, b])) for a, b in pickups]
            + [(round(e["ms"]*.03), "speech_review", encode(dict(event=e,
                action="taper" if [e["kind"][6:],e["ms"]] in repairs else "listen")))
               for e in analysis["speech_events"]],
        )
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
    approval = read("input.json").get("voice_pickup")
    if approval:
        proof = read("voice-review.json")
        lo,hi = proof["target_ms"]
        if (sha(out / "voice-review.json") != approval or
                sha(video) != read("input.json")["source"] or
                read("director.yaml")["semantic"].get("synthetic_speech") != proof or
                any(a*100 < hi*3 and b*100 > lo*3 for lo,hi in voice_ranges(proof) for a,b in receipt["cuts"])):
            raise ValueError("unverified synthetic speech in final timeline")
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
        soundcheck=verify_seconds(video, dest, receipt),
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
