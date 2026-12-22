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
    for i, j in enumerate(source_ids):
        ok, img = stream.read()
        if not ok:
            raise ValueError("incomplete decoded candidate")
        gray = cv.cvtColor(img, cv.COLOR_BGR2GRAY)
        thumb = cv.resize(gray, (68, 120), interpolation=cv.INTER_AREA)
        if gray.std() < 6:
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
            light = int((roi > 195).sum())
            contrast = float(np.percentile(roi, 99.8) - np.percentile(roi, 10))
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
    mode, folder, pin = sys.argv[1:]
    root = Path(folder)
    raw = (root / "project.json").read_bytes()
    if hashlib.sha256(raw).hexdigest() != pin:
        raise ValueError("unexpected render plan")
    p = json.loads(raw)
    if mode == "inspect" or mode == "recheck":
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
