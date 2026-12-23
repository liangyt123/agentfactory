"""Separated read-only reviewer. The planner does not receive expected outcomes."""

import json, sys, re, hashlib
from pathlib import Path
import cv2 as cv
import numpy as np
from PIL import ImageFont


def canonical(s):
    return re.sub(r"[^\w%]", "", s)


def examine(frame, font):
    ops, _ = frame
    captions = [a[1] for op, a, k in ops if op == "caption"]
    if len(captions) > 1:
        raise ValueError("multiple caption tracks")
    # A step chip and its label must remain paired even during caption changes.
    labels = {
        (a[0], a[5])
        for op, a, _ in ops
        if op == "text" and len(a) > 5 and a[2] == 705 and str(a[1]).strip()
    }
    for op, a, _ in ops:
        if (
            op == "plate"
            and len(a) >= 6
            and a[2:5] == [682, 116, 46]
            and a[5] == "#a52733"
        ):
            if (a[0], a[1] + 58) not in labels:
                raise ValueError("unlabelled process step")
    if not captions:
        return []
    cap = captions[0]
    problems = []
    for op, a, k in ops:
        if op == "caption":
            line = k.get("wrap")
            parts = [cap[:line], cap[line:]] if line else [cap]
            if any(font.getlength(t) > k.get("limit", 490) * 36 / 31 for t in parts):
                problems.append("small_type")
        if op in ("text", "slide", "strip", "header"):
            label = a[1 if op == "text" else 2]
            if canonical(label) and canonical(label) == canonical(cap):
                problems.append("duplicate")
    return sorted(set(problems))


def scan(p):
    font = ImageFont.truetype(
        "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", 36, index=2
    )
    groups = []
    for idx, frame in enumerate(p["frames"][: p.get("retained_frames")]):
        issues = examine(frame, font)
        if issues:
            if groups and groups[-1]["end"] == idx and groups[-1]["issues"] == issues:
                groups[-1]["end"] += 1
            else:
                groups.append(dict(start=idx, end=idx + 1, issues=issues))
    return groups


def panel(thumb):
    # Saturated red/blue field across both margins, ignoring centered inset and titles.
    edge = np.concatenate((thumb[:, :8], thumb[:, -8:]), axis=1).astype(np.int16)
    b, g, r = cv.split(edge)
    return bool(((np.maximum(b, r) - g > 42) & (np.abs(b - r) > 32)).mean() > 0.77)


def brief_returns(flags, fps=30):
    # Only count returns between established panels. Ignore opening and closing tails.
    import itertools

    start = 0
    runs = []
    for state, group in itertools.groupby(flags):
        end = start + sum(1 for _ in group)
        runs.append((state, start, end))
        start = end
    return [
        (a, b)
        for (_, l, _), (on, a, b), (_, _, r) in zip(runs, runs[1:], runs[2:])
        if not on and min(a - l, r - b) >= fps * 0.4 and b - a < fps * 0.8
    ]


def histogram_contrast(hist, size):
    # Equivalent to linear percentiles on the full uint8 region.
    cumulative = hist.cumsum()
    def percentile(q):
        pos = (size - 1) * (q / 100)
        floor = int(pos)
        a, b = cumulative.searchsorted([floor, floor+1], side="right")
        return float(a + (pos-floor)*(b-a))
    return percentile(99.8) - percentile(10)


def inspect_video(path, project, receipt):
    cuts = receipt["cuts"]
    source_ids = [
        i for i in range(len(project["frames"])) if not any(a <= i < b for a, b in cuts)
    ]
    stream = cv.VideoCapture(str(path))
    prev = None
    freeze = 0
    longest = 0
    bad = []
    samples = 0
    visibility = []
    panels = []
    for i, j in enumerate(source_ids):
        ok, img = stream.read()
        if not ok:
            raise ValueError("incomplete decoded candidate")
        if img.shape[0] > 960:
            img = cv.resize(img, (544, 960), interpolation=cv.INTER_AREA)
        panels.append(panel(cv.resize(img, (68, 120), interpolation=cv.INTER_AREA)))
        gray = cv.cvtColor(img, cv.COLOR_BGR2GRAY)
        thumb = cv.resize(gray, (68, 120), interpolation=cv.INTER_AREA)
        if cv.meanStdDev(gray)[1][0, 0] < 6:
            bad.append((i, "blank"))
        freeze = (
            freeze + 1
            if prev is not None and cv.absdiff(thumb, prev).mean() < 0.08
            else 0
        )
        longest = max(freeze, longest)
        prev = thumb
        if i % 5:
            continue
        samples += 1
        commands = project["frames"][j][0]
        if any(op == "caption" for op, a, k in commands):
            roi = gray[739:840, 24:-24]
            hist = cv.calcHist([roi], [0], None, [256], [0, 256]).ravel().astype(np.int64)
            light = int(hist[196:].sum())
            contrast = histogram_contrast(hist, roi.size)
            visibility.append(contrast)
            if light < 20 or contrast < 65:
                bad.append((i, "unreadable"))
        if project["preferences"].get("theme") == "red" and any(
            op == "paste" for op, a, k in commands
        ):
            fade = next((a[2] for op, a, k in commands if op == "mix"), 0)
            if fade > 0.9:
                b, g, r = img[691:724, 30:-30].mean(axis=(0, 1))
                if b > r + 15:
                    bad.append((i, "theme"))
    if stream.grab():
        raise ValueError("surplus frames")
    for a, b in brief_returns(panels):
        bad.append((a, "brief_return", b))
    if longest > 45:
        bad.append((longest, "freeze"))
    return dict(
        decoded=len(source_ids),
        sampled=samples,
        max_frozen_run=longest,
        min_subtitle_contrast=min(visibility, default=None),
        failures=bad,
    )


def main():
    mode, folder, pin = sys.argv[1:4]
    root = Path(folder)
    raw = (root / "project.json").read_bytes()
    if hashlib.sha256(raw).hexdigest() != pin:
        raise ValueError("unexpected render plan")
    p = json.loads(raw)
    if mode == "decoded" and len(sys.argv) == 5 and not (root / "decode-proof.json").is_file():
        raise ValueError("missing decode proof")
    if mode == "decoded" and (root / "decode-proof.json").exists():
        proof = (root / "decode-proof.json").read_bytes()
        if len(sys.argv) != 5 or hashlib.sha256(proof).hexdigest() != sys.argv[4]:
            raise ValueError("unbound decode proof")
        data = json.loads(proof)
        receipt = json.loads((root / "verification.json").read_bytes())
        with (root / "candidate.mp4").open("rb") as f:
            movie_sha = hashlib.file_digest(f, "sha256").hexdigest()
        report = data["report"]
        if (receipt != data["verification"] or receipt["project"] != pin
                or movie_sha != receipt["sha256"] or report["decoded"] != receipt["frames"]
                or report["sampled"] != (receipt["frames"]+4)//5):
            raise ValueError("changed decoded candidate")
    elif mode == "inspect" or mode == "recheck":
        problems = scan(p)
        report = {"pin": pin, "ranges": problems}
    else:
        receipt = json.loads((root / "verification.json").read_bytes())
        if receipt["project"] != pin:
            raise ValueError("different project")
        report = inspect_video(root / "candidate.mp4", p, receipt)
    (root / (mode + ".json")).write_text(
        json.dumps(report, ensure_ascii=False, indent=2)
    )
    if mode == "recheck" and problems or report.get("failures"):
        raise ValueError("unresolved visual issue: " + str(report)[:400])


if __name__ == "__main__":
    main()
