"""Local candidate planner. No prior captions, projects or reference frames."""

import sys, json, sqlite3, hashlib, re, subprocess as sp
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
    engine = WhisperModel(
        model, device="cpu", compute_type="int8", cpu_threads=4, local_files_only=True
    )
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


def captions(words, n):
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
    groups = []
    left = 0
    bounds = set()
    for tok, a, b in jieba.tokenize(converted):
        bounds.add(b)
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


def plan(caps, rule):
    cadence = rule["median_shot_frames"]
    scenes = []
    last = -cadence
    for idx, (a, b, text) in enumerate(caps):
        if a - last < cadence or b - a < 18:
            continue
        t = text.strip("，。！？,.!?")
        if len(t) < 3:
            continue
        role = "opening" if not scenes else "emphasis"
        if scenes and re.search(r"\d|[一二三四五六七八九十百千万亿]+[万亿元倍个年]", t):
            role = "number"
        if (
            scenes
            and re.search("不是|而是|并非|却是", t)
            and rule["rhetorical_presentation"]["kind"] == "exclude_then_reveal"
        ):
            role = "contrast"
        if role == "emphasis" and any(
            re.search(r"\d+[%亿万倍]", u[2])
            for u in caps[idx + 1 : idx + 3]
            if u[0] - a < cadence
        ):
            continue
        if role == "emphasis" and a - last < cadence * 1.5:
            continue
        if role != "opening":
            phrase = focus(t)
            if not phrase:
                continue
            if role == "contrast":
                trigger = re.search("不是|而是|并非|却是", t)
                if trigger.start() > t.find(phrase):
                    continue
                phrase = t[trigger.start() : t.find(phrase) + len(phrase)]
                if len(phrase) <= 4:
                    continue
            t = phrase
        end = min(b, a + rule["sustained_cadence"]["p75_frames"])
        scene = dict(start=a, end=end, text=t, role=role)
        if role == "number" and end - a >= 30:
            scene["box"], scene["center_y"] = faces(a, end)
        scenes.append(scene)
        last = a
    if not scenes:
        raise ValueError("no supported scenes")
    return scenes


def draw(i, cap, s, accent):
    ops = []

    def emit(op, *args, **kw):
        ops.append([op, args, kw])

    emit("shade", 0, ["fade", 480, 940, 0.67, 0])
    dst = 2
    if s:
        t = (i - s["start"]) / 30
        text = s["text"]
        if "box" in s:
            emit("clone", 1)
            dst = 3
            emit("header", dst, "", "关键数字")
            emit("circle", dst, 0, t + 0.12, 272, 314, 136, box=s["box"])
            emit("slide", dst, t, text, 587, min(62, 460 // len(text)), "#ffcf83")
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
            emit("strip", dst, t, text, 627, 48, bool(re.search("而是|却是", text)))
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
    caps = captions(asr["words"], info["frames"])
    scenes = plan(caps, rule)
    colors = rule["style_package"]["scene_colors"]
    frames = []
    for i in range(info["frames"]):
        scene = next((s for s in scenes if s["start"] <= i < s["end"]), None)
        cap = next((t for a, b, t in caps if a <= i < b), "")
        frames.append(draw(i, cap, scene, colors["reveal_accent"]))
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
    project = dict(
        silence_cuts=trims,
        version=1,
        source=info["source"],
        images=[],
        credits="Original presenter footage, generated graphics and procedural audio",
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
        input=info,
        captions=caps,
        scenes=scenes,
        uncertain_words=[w for w in asr["words"] if w["confidence"] < 0.55],
        asr_sha=sha(out / "asr.json"),
        project_sha=sha(out / "project.json"),
    )
    body = encode(director)
    (out / "director.yaml").write_text(body)
    with sqlite3.connect(out / "run.sqlite") as db:
        db.execute("CREATE TABLE director(sha TEXT PRIMARY KEY,body TEXT NOT NULL)")
        db.execute(
            "INSERT INTO director VALUES(?,?)", (sha(out / "director.yaml"), body)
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
        db.execute("CREATE TABLE measurements(director_sha TEXT,report TEXT)")
        db.execute(
            "INSERT INTO measurements VALUES(?,?)", (result["director"], encode(result))
        )
    write("result.json", result)
    dest.rename(out / "review.mp4")
    print(encode(result))


if __name__ == "__main__":
    stage, source, root, model, profiles, user, release, selector = sys.argv[1:]
    src = Path(source)
    out = Path(root)
    video = out / "normalized.mp4"
    {"prepare": prepare, "transcribe": transcribe, "direct": direct, "finish": finish}[
        stage
    ]()
