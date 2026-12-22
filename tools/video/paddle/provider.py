#!/usr/bin/env python3
"""Local batch bridge. Only trusted deployment files determine model paths."""

import base64, hashlib, json, os, sys
from pathlib import Path

os.environ["OPENBLAS_NUM_THREADS"] = "1"
os.environ["OMP_NUM_THREADS"] = "1"
import numpy as np
import cv2
from paddle_subs import PaddleSubs

ROOT = Path(__file__).resolve().parent


def recognize(model, encoded):
    raw = base64.b64decode(encoded, validate=True)
    im = cv2.imdecode(np.frombuffer(raw, np.uint8), cv2.IMREAD_COLOR)
    if im is None:
        raise ValueError("invalid input frame")
    h, w = im.shape[:2]
    # The reference uses one centered line near 78% of picture height.
    y0, y1 = round(h * 710 / 1024), round(h * 860 / 1024)
    band = cv2.resize(im[y0:y1], (576, 150), interpolation=cv2.INTER_CUBIC)
    boxes = model.infer(band)
    choices = [
        b
        for b in boxes
        if abs((b[0] + b[2]) / 2 - 288) < 72
        and abs((b[1] + b[3]) / 2 - 90) < 23
        and b[3] - b[1] >= 32
    ]
    best = max(choices, key=lambda b: b[2] - b[0], default=None)
    row = {
        "sha256": hashlib.sha256(raw).hexdigest(),
        "text": "",
        "confidence": 0.0,
        "box": [0, 0, 0, 0],
    }
    if best:
        l, t, r, d, text, conf = best
        row.update(
            text=text,
            confidence=conf,
            box=[
                round(l * w / 576),
                y0 + round(t * (y1 - y0) / 150),
                round(r * w / 576),
                y0 + round(d * (y1 - y0) / 150),
            ],
        )
    # Separate candidates, never concatenate chart numerals into the subtitle.
    other = model.infer(im[:y0], (480, 608))
    row["overlay_candidates"] = [
        {"text": txt, "confidence": conf, "box": [l, t, r, d]}
        for l, t, r, d, txt, conf in sorted(
            other, key=lambda b: -(b[2] - b[0]) * (b[3] - b[1])
        )[:4]
        if txt.strip() and len(txt.encode()) <= 128
    ]
    return row


if __name__ == "__main__":
    for line in (ROOT / "models.sha256").read_text().splitlines():
        expected, name = line.split()
        if hashlib.sha256((ROOT / name).read_bytes()).hexdigest() != expected:
            raise ValueError("model digest mismatch")
    batch = json.load(sys.stdin)
    if not isinstance(batch, list) or not 1 <= len(batch) <= 64:
        raise ValueError("invalid batch")
    model = PaddleSubs(ROOT / "pp")
    json.dump(
        [recognize(model, item) for item in batch],
        sys.stdout,
        ensure_ascii=False,
        allow_nan=False,
    )
