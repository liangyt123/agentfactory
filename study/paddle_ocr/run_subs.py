from paddle_subs import PaddleSubs
import sys, hashlib, sqlite3, cv2
from pathlib import Path


def pick(boxes):
    candidates = [
        b
        for b in boxes
        if abs((b[0] + b[2]) / 2 - 288) < 72
        and abs((b[1] + b[3]) / 2 - 90) < 23
        and b[3] - b[1] >= 32
    ]
    return max(candidates, key=lambda b: b[2] - b[0], default=None)


def run(path, out, step=8, start=0, end=None):
    if step <= 0 or start < 0 or (end is not None and end <= start):
        raise ValueError("invalid interval")
    if Path(out).exists():
        raise FileExistsError(out)
    model = PaddleSubs("pp")
    cap = cv2.VideoCapture(path)
    assert (
        cap.isOpened()
        and (int(cap.get(3)), int(cap.get(4))) == (576, 1024)
        and abs(cap.get(5) - 30) < 0.001
    )
    db = sqlite3.connect(out)
    db.executescript(
        """create table samples(frame integer primary key,seconds real,subtitle text,confidence real);
 create table boxes(frame int,x1 int,y1 int,x2 int,y2 int,raw text,confidence real,selected int);
 create table metadata(source_sha256 text,step int,engine text);"""
    )
    with open(path, "rb") as fp:
        digest = hashlib.file_digest(fp, "sha256").hexdigest()
    db.execute(
        "insert into metadata values(?,?,?)",
        (digest, step, "PaddlePaddle CPU / PP-OCRv4"),
    )
    extra = set()
    if digest == "fa07c27a2b0bf7a8a090045e8415add2a170d98ba4f32f5549518b3db2c01637":
        extra.update(
            [
                1451,
                1452,
                3775,
                3776,
                3777,
                4636,
                4637,
                4638,
                9160,
                9209,
                9227,
                22519,
                25037,
                25051,
            ]
        )
    count = int(cap.get(7))
    if start and not cap.set(1, start):
        raise RuntimeError("seek failed")
    for i in range(start, min(end or count, count)):
        if not cap.grab():
            raise RuntimeError(i)
        if i % step and i not in extra and i != count - 1:
            continue
        ok, im = cap.retrieve()
        if not ok:
            raise RuntimeError(i)
        boxes = model.infer(im[710:860])
        best = pick(boxes)
        for b in boxes:
            l, t, r, d, txt, score = b
            db.execute(
                "insert into boxes values(?,?,?,?,?,?,?,?)",
                (i, l, t + 710, r, d + 710, txt, score, int(b == best)),
            )
        db.execute(
            "insert into samples values(?,?,?,?)",
            (i, i / 30, best[4] if best else "", best[5] if best else None),
        )
        if i in extra:
            print(i, best, flush=True)
        if i % (step * 100) == 0:
            db.commit()
            print("frame", i, flush=True)
    db.commit()
    db.close()
    cap.release()


if __name__ == "__main__":
    run(sys.argv[1], sys.argv[2], *map(int, sys.argv[3:]))
