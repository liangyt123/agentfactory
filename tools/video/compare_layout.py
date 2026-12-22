"""Private post-render layout audit. Never used for planning or automatic acceptance."""

import json, sys, hashlib
from pathlib import Path
from bisect import bisect_left
import numpy as np
import cv2 as cv


def feature(img):
    gray = cv.cvtColor(img, cv.COLOR_BGR2GRAY)
    edge = cv.Canny(gray, 50, 125)
    y = cv.resize(gray, (5, 9), interpolation=cv.INTER_AREA).astype(float)
    e = cv.resize(edge, (5, 9), interpolation=cv.INTER_AREA).astype(float)
    return np.concatenate(
        [((y - y.mean()) / max(20, y.std())).ravel(), (e / 30).ravel()]
    )


def compare(root, archive, out):
    out.mkdir(mode=0o700)
    ref = np.load(archive, allow_pickle=False)
    templates = ref["frames"][:, :, :, ::-1]
    ids = ref["ids"]
    keys = np.array([feature(t) for t in templates])
    v = json.loads((root / "visual.json").read_bytes())
    cuts = json.loads((root / "verification.json").read_bytes())["cuts"]
    keep = [
        i for i in range(v["scenes"][-1][1]) if not any(a <= i < b for a, b in cuts)
    ]
    pairs = []
    rows = []
    for start, end, role in v["scenes"]:
        a, b = bisect_left(keep, start), bisect_left(keep, end)
        mid = (a + b) // 2
        k = v["sampled"].index(keep[mid])
        ix = k // 12
        data = (root / f"sheet-{ix:02d}.jpg").read_bytes()
        if hashlib.sha256(data).hexdigest() != v["sheets"][ix]:
            raise ValueError("sheet changed")
        sheet = cv.imdecode(np.frombuffer(data, np.uint8), 1)
        x, y = (k % 4) * 204, (k % 12 // 4) * 360
        cur = cv.resize(
            sheet[y : y + 360, x : x + 204], (144, 256), interpolation=cv.INTER_AREA
        )
        distances = np.sqrt(((keys - feature(cur)) ** 2).mean(axis=1))
        best = int(distances.argmin())
        pairs.append(np.hstack([templates[best], cur]))
        rows.append(
            dict(
                role=role,
                output_frame=mid,
                source_frame=keep[mid],
                reference_frame=int(ids[best]),
                distance=round(float(distances[best]), 3),
            )
        )
    for i in range(0, len(pairs), 12):
        batch = pairs[i : i + 12]
        while len(batch) % 4:
            batch.append(np.zeros_like(pairs[0]))
        if not cv.imwrite(
            str(out / f"pair-{i//12}.jpg"),
            np.vstack([np.hstack(batch[j : j + 4]) for j in range(0, len(batch), 4)]),
        ):
            raise IOError("sheet write")
    (out / "layout.json").write_text(json.dumps(rows, indent=2))


if __name__ == "__main__":
    compare(*map(Path, sys.argv[1:]))
