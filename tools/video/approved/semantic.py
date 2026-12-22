"""Optional local semantic backend. Values are bound to the operator's catalog."""

import os, hashlib, sqlite3, re
from pathlib import Path
import numpy as np


class Encoder:
    def __init__(self, folder):
        import onnxruntime as ort
        from tokenizers import Tokenizer

        ort.disable_telemetry_events()
        root = Path(folder)
        hashes = {
            "model_quantized.onnx": "15b717c382bcb518ba457b93ea6850ede7f4f1cd8937454aa06972366cd19bcc",
            "tokenizer.json": "48cea5d44424912a6fd1ea647bf4fe50b55ab8b1e5879c3275f80e339e8fae26",
        }
        for name, digest in hashes.items():
            if hashlib.sha256((root / name).read_bytes()).hexdigest() != digest:
                raise ValueError("unexpected sentence model")
        self.model = hashes["model_quantized.onnx"]
        self.tok = Tokenizer.from_file(str(root / "tokenizer.json"))
        self.tok.enable_padding()
        self.tok.enable_truncation(max_length=128)
        settings = ort.SessionOptions()
        settings.intra_op_num_threads = 2
        self.net = ort.InferenceSession(
            str(root / "model_quantized.onnx"),
            settings,
            providers=["CPUExecutionProvider"],
        )

    def vectors(self, lines):
        blocks = []
        for i in range(0, len(lines), 16):
            tokens = self.tok.encode_batch(lines[i : i + 16])
            inputs = {
                k: np.asarray([getattr(row, attr) for row in tokens], np.int64)
                for k, attr in [
                    ("input_ids", "ids"),
                    ("attention_mask", "attention_mask"),
                    ("token_type_ids", "type_ids"),
                ]
            }
            v = self.net.run(None, inputs)[0][:, 0, :]
            blocks.append(
                v / np.maximum(np.linalg.norm(v, axis=1, keepdims=True), 1e-9)
            )
        return np.vstack(blocks)


def context_terms(text, confidence, entries, encoder):
    changes = []
    for alias, term, ctx, limit in entries:
        if (
            not alias
            or len(alias) != len(term)
            or not 0 < limit <= 1
            or not ctx
            or not re.fullmatch(r"[\u4e00-\u9fff]+", alias + term)
        ):
            raise ValueError("invalid context term")
        if re.findall("[零一二三四五六七八九十百千万亿元倍]", alias) != re.findall(
            "[零一二三四五六七八九十百千万亿元倍]", term
        ):
            raise ValueError("protected quantity")
        for found in re.finditer(re.escape(alias), text):
            a, b = found.span()
            left = text[max(0, a - 24) : a]
            right = text[b : b + 24]
            keys = [k for k in ctx.split("|") if k and k in left + right]
            if not keys or min(confidence[a:b]) >= limit:
                continue
            original, revised, topic = encoder.vectors(
                [left + alias + right, left + term + right, " ".join(keys) + " " + term]
            )
            delta = float((revised - original) @ topic)
            if delta < 0:
                continue
            text = text[:a] + term + text[b:]
            changes.append(
                dict(
                    offset=a,
                    original=alias,
                    replacement=term,
                    reason="domain context",
                    delta=round(delta, 5),
                    anchors=keys,
                )
            )
    return text, changes


def clauses(text, times, n, protected):
    import jieba

    # Shortest path through legal lexical and prosodic boundaries.
    punct = "，。！？,.!?；：、"
    boundaries = {b for _, _, b in jieba.tokenize(text)}
    locks = set()
    for term in protected:
        if not term:
            continue
        for m in re.finditer(re.escape(term), text):
            locks.update(range(m.start() + 1, m.end()))
    for m in re.finditer(
        r"[A-Za-z]+[\u4e00-\u9fff]{0,2}|\d+(?:\.\d+)?(?:平方米|亿元|万元|公斤|[%％亿万元倍月年])?",
        text,
    ):
        locks.update(range(m.start() + 1, m.end()))
    markers = (
        "因为",
        "导致",
        "所以",
        "这就是",
        "而且",
        "这是",
        "那这些",
        "可以说",
        "市场",
        "作为",
        "紧盯",
        "第一",
        "第二",
        "它已经",
        "较低点",
        "看清",
        "咱们",
        "国产",
        "等成熟",
        "比如",
        "但是",
        "而是",
        "为什么",
        "如果",
    )
    costs = {0: (0, None)}
    for b in range(1, len(text) + 1):
        if b < len(text) and (
            b in locks or text[b] in punct or times[b - 1][0] == times[b][0]
        ):
            continue
        for a in range(max(0, b - 17), b):
            if a not in costs:
                continue
            piece = text[a:b]
            gap = times[b][0] - times[b - 1][1] if b < len(text) else 0
            strong = b == len(text) or piece[-1] in punct or gap > 7
            cost = (
                costs[a][0]
                + 2
                + ((len(piece) - 10) / 4) ** 2
                + (5 if b not in boundaries else 0)
            )
            cost -= (
                7
                if strong
                else (
                    7
                    if text.startswith(
                        markers + ("把", "咱们", "应该", "在晶圆", "较低点"), b
                    )
                    else 0
                )
            )
            if b < len(text) and text[b] in "了的呢吗":
                cost += 12
            if piece.endswith(("导致", "而且", "因为", "所以", "应该", "国际")):
                cost += 10
            if piece[-1] in "的了和把在去用对是等为这" and not strong:
                cost += 6
            if any(c in punct for c in piece[:-1]):
                cost += 8
            if times[b - 1][1] - times[a][0] < 19:
                cost += 6
            if any(times[k][0] - times[k - 1][1] > 10 for k in range(a + 1, b)):
                cost += 15
            if b not in costs or cost < costs[b][0]:
                costs[b] = (cost, a)
    b = len(text)
    result = []
    while b:
        if b not in costs:
            raise ValueError("no safe caption break")
        a = costs[b][1]
        end = min(n, times[b - 1][1] + 4, times[b][0] if b < len(text) else n)
        if end <= times[a][0]:
            raise ValueError("caption clock")
        result.append([times[a][0], end, text[a:b]])
        b = a
    return result[::-1]


def clean(s):
    return re.sub(r"[^\w%]", "", s)


def rank_images(caps, assets, model):
    import cv2

    # Only read catalog-listed, licensed, digest-bound files.
    rows = []
    used = []
    decisions = []
    for file, digest, tags, credit in assets:
        if not credit.strip() or Path(file).name != file:
            raise ValueError("unlicensed or invalid image")
        path = Path(os.environ["AF_VIDEO_CATALOG"]).resolve().parent / file
        if (
            path.is_symlink()
            or not path.is_file()
            or hashlib.sha256(path.read_bytes()).hexdigest() != digest
        ):
            raise ValueError("asset digest mismatch")
        img = cv2.imread(str(path), 0)
        if img is None or min(img.shape) < 320 or img.std() < 15:
            continue
        img = cv2.resize(img, (256, 160), interpolation=cv2.INTER_AREA)
        score = min(1.0, float(cv2.Laplacian(img, cv2.CV_64F).var()) / 500)
        signature = cv2.resize(img, (16, 16)).astype(float)
        if score < 0.05 or any(np.mean(np.abs(signature - x)) < 5 for x in used):
            continue
        rows.append((file, tags.split("|"), score))
        used.append(signature)
    if not rows:
        return {}, []
    items = [s[2] for s in caps] + ["，".join(tags) for _, tags, _ in rows]
    emb = model.vectors(items)
    matrix = emb[: len(caps)] @ emb[len(caps) :].T
    options = []
    for i, (a, b, t) in enumerate(caps):
        if b - a < 36:
            continue
        for j, (file, tags, q) in enumerate(rows):
            match = max((k for k in tags if k and k in t), key=len, default="")
            similarity = float(matrix[i, j])
            if not match:
                continue
            rank = 0.75 * similarity + 0.15 * q + 0.1 * min(len(match) / 6, 1)
            decisions.append(
                dict(
                    frame=a,
                    file=file,
                    similarity=round(similarity, 4),
                    quality=round(q, 4),
                    score=round(rank, 4),
                    label=match,
                )
            )
            options.append((rank, i, match, file))
    selected = {}
    seen = set()
    for rank, i, match, file in sorted(options, reverse=True):
        if (
            file in seen
            or i in selected
            or any(abs(caps[i][0] - caps[k][0]) < 75 for k in selected)
        ):
            continue
        selected[i] = (match, file)
        seen.add(file)
    return selected, decisions


def story(caps, rule, assets, vocab, model, locate):
    roles = {
        "question": "提出问题，为什么，去哪里，应该怎么办",
        "cause": "解释原因、因果机制，为什么会产生这种结果",
        "effect": "后果与影响，发生了什么变化",
        "contrast": "否定一种观点，澄清误区，转折对比",
        "indicator": "指数、指标、走势与市场表现",
        "number": "占比、跌幅或增长百分比数据",
        "answer": "答案、结论、总结观点",
    }
    neighborhood = [
        "".join(c[2] for c in caps[max(i - 1, 0) : i + 2]) for i in range(len(caps))
    ]
    vs = model.vectors([c[2] for c in caps] + neighborhood + list(roles.values()))
    n = len(caps)
    rel = (0.76 * vs[:n] + 0.24 * vs[n : 2 * n]) @ vs[2 * n :].T
    rel = rel - rel.mean(axis=0, keepdims=True)
    selected, ranks = rank_images(caps, assets, model)
    profile = []
    pool = []
    for i, (a, b, raw) in enumerate(caps):
        text = raw.strip("，。,.!?？！")
        probs = dict(zip(roles, [round(float(s), 4) for s in rel[i]]))
        idea = max(probs, key=probs.get)
        profile.append(dict(start=a, meaning=idea, scores=probs))
        if b - a < 24:
            continue
        number = re.search(
            r"(?:超过|逼近|约|近|增长|反弹了|下降)?\d+(?:\.\d+)?(?:%|亿|万|倍|元)", text
        )
        neg = re.search(r"(不是|并非|而是|却是)(.{2,})", text)
        h = max((v for v in vocab if v in text and v != text), key=len, default="")
        if i in selected:
            title, file = selected[i]
            role = "illustration"
            weight = 10
        elif number and clean(number.group()) != clean(text):
            title = number[0]
            role = "metric" if not i else "number"
            weight = 9
        elif neg and rule["rhetorical_presentation"]["kind"] == "exclude_then_reveal":
            role = "contrast"
            title = neg[2]
            weight = 8
        elif "?" in raw or "？" in raw or re.search("如何|怎么|为什么|哪里", text):
            role = "question"
            title = max(
                (x for x in ("为什么", "去哪里", "怎么", "如何") if x in text),
                key=len,
                default="",
            )
            q = re.search(r"(?:怎么|如何)(?:去)?(.{4,11})$", text)
            if q:
                title = q[1]
            elif "哪里" in text:
                title = re.sub("^(那|那么|这些)+|了呢$", "", text)
            weight = 6
        elif h:
            role = "index" if re.search("指数|指标", h) else "emphasis"
            title = h
            weight = (
                4
                + len(h) * 0.1
                + probs.get("indicator" if role == "index" else idea, 0)
            )
        elif idea in ("cause", "effect", "answer") and b - a >= 45:
            role = "push"
            title = ""
            weight = 2 + probs[idea]
        else:
            continue
        if role == "contrast" and title.startswith(("因为", "由于")):
            continue
        if role != "push" and (not title or clean(title) == clean(text)):
            continue
        scene = dict(start=a, end=b, text=title, role=role, meaning=idea)
        if role == "illustration":
            scene["asset"] = file
        if role == "contrast":
            scene["prefix"] = neg[1]
        if role in ("number", "metric"):
            scene["label"] = text[: number.start()][-8:]

        pool.append((weight + probs[idea], scene))
    chosen = []
    for weight, s in sorted(pool, key=lambda item: -item[0]):
        gap = rule["median_shot_frames"] * (0.7 if weight >= 6 else 0.92)
        if any(abs(s["start"] - prev["start"]) < gap for prev in chosen):
            continue
        if s["role"] in ("number", "illustration"):
            s["box"], s["center_y"] = locate(s["start"], s["end"])
        chosen.append(s)
    if not chosen:
        raise ValueError("no reliable focal phrases")
    chosen.sort(key=lambda s: s["start"])
    for j, scene in enumerate(chosen):
        if scene["role"] == "question" and j + 1 < len(chosen):
            scene["resolution"] = chosen[j + 1]["start"]
        if scene["role"] == "illustration":
            scene["pace"] = (
                "accelerate" if scene["meaning"] in ("effect", "cause") else "settle"
            )
    return chosen, dict(model=model.model, paragraphs=profile, assets=ranks), vs[:n]


def sentence_end(words, video, n):
    """Only remove an incomplete tail after a conjunction and a measured quiet boundary."""
    import subprocess

    last = "".join(w["text"].strip() for w in words[-30:])
    if not last.endswith(("的", "了个", "因为", "还有", "由于", "有个", "是一个")):
        return n
    for j in range(len(words) - 1, max(-1, len(words) - 25), -1):
        if words[j]["text"].strip() not in (
            "而且",
            "但是",
            "另外",
            "不过",
            "然后",
            "而是",
        ):
            continue
        if not re.search(
            r"[%。！？!?]", "".join(w["text"] for w in words[max(0, j - 6) : j])
        ):
            return n
        x = np.frombuffer(
            subprocess.check_output(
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
            "<f4",
        )
        k = round(words[j]["start"] * 30)
        if not 120 < k < n or n - k > 135:
            return n
        for i in range(k, min(k + 17, n - 5)):
            if np.max(abs(x[i * 1600 : (i + 5) * 1600])) < 0.013:
                return i + 3
    return n


def semantic_plan(
    asr, info, rule, terms, assets, vocab, changes, locate, video, checked=False
):
    from opencc import OpenCC

    model = Encoder(os.environ["AF_SEMANTIC_MODEL"])
    end = (
        sentence_end(asr, video, info["frames"])
        if os.getenv("AF_TRIM_FRAGMENT") == "1"
        else info["frames"]
    )
    words = [w for w in asr if round(w["start"] * 30) < end]
    if end < info["frames"]:
        while words and words[-1]["text"].strip() not in (
            "而且",
            "但是",
            "另外",
            "不过",
            "然后",
            "而是",
        ):
            words.pop()
        words.pop()
    text = OpenCC("t2s").convert("".join(w["text"].strip() for w in words))
    times = [
        (round(w["start"] * 30), round(w["end"] * 30))
        for w in words
        for _ in w["text"].strip()
    ]
    conf = [w["confidence"] for w in words for _ in w["text"].strip()]
    if len(text) != len(times):
        raise ValueError("normalization changed clock")
    orig = text
    if not checked:
        text, edits = correct(text, conf, terms)
        changes.extend(edits)
    with sqlite3.connect(
        Path(os.environ["AF_VIDEO_CATALOG"]).resolve().as_uri() + "?mode=ro", uri=True
    ) as db:
        extra = db.execute(
            "select alias,term,context,confidence from contextual_terms order by alias"
        ).fetchall()
    if not checked:
        text, edits = context_terms(text, conf, extra, model)
        changes.extend(edits)
    token = r"\d+(?:\.\d+)?[%亿元万倍月年]?|[零一二三四五六七八九十百千万亿]+"
    if re.findall(token, orig) != re.findall(token, text):
        raise ValueError("quantity altered")
    protected = (
        vocab
        + [r[1] for r in terms + extra]
        + [k for _, _, tags, _ in assets for k in tags.split("|")]
    )
    caps = clauses(text, times, end, protected)
    if "".join(c[2] for c in caps) != text:
        raise ValueError("lost transcript text")
    scenes, report, vec = story(caps, rule, assets, vocab, model, locate)
    offset = 0
    table = {s["start"]: s for s in scenes}
    for a, b, cap in caps:
        s = table.get(a)
        if s:
            key = s["text"]
            if s["role"] in ("number", "metric"):
                key = re.search(r"\d+", key)[0]
            loc = cap.find(key)
            if loc >= 0 and key:
                s["spoken_frame"] = times[offset + loc][0]
                s["reveal"] = max(a, min(s["spoken_frame"] - 2, b - 17))
        offset += len(cap)
    if (
        end < info["frames"]
        and scenes[-1]["role"] == "number"
        and end - scenes[-1]["end"] < 12
    ):
        scenes[-1]["end"] = end
    report["retained_frames"] = end
    return caps, scenes, report, vec
