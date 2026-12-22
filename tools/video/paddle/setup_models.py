"""One-time verified download. No user media is read."""

import hashlib, io, tarfile, zipfile, subprocess, sys, tempfile
from pathlib import Path
from urllib.request import urlopen

root = Path("pp")
root.mkdir(exist_ok=True)


def verify(b, expected):
    if hashlib.sha256(b).hexdigest() != expected:
        raise ValueError("unexpected model digest")


for kind, sha in [
    ("det", "5f7217e0a89612e2f80d62f3c99a8bf5f7ae9cdc1ffd706be7dde07765627edf"),
    ("rec", "830ea228e20c2b30c4db9666066c48512f67a63f5b1a32d0d33dc9170040ce7d"),
]:
    name = "ch_PP-OCRv4_" + kind + "_infer"
    with urlopen(
        "https://paddleocr.bj.bcebos.com/PP-OCRv4/chinese/" + name + ".tar", timeout=90
    ) as r:
        b = r.read()
    verify(b, sha)
    (root / name).mkdir(exist_ok=True)
    with tarfile.open(fileobj=io.BytesIO(b)) as archive:
        for ext in ("pdmodel", "pdiparams"):
            path = name + "/inference." + ext
            (root / path).write_bytes(archive.extractfile(path).read())
with tempfile.TemporaryDirectory() as tmp:
    subprocess.run(
        [
            sys.executable,
            "-m",
            "pip",
            "download",
            "--no-deps",
            "--only-binary=:all:",
            "paddleocr==2.9.1",
            "-d",
            tmp,
        ],
        check=True,
    )
    with zipfile.ZipFile(next(Path(tmp).glob("*.whl"))) as z:
        keys = z.read("paddleocr/ppocr/utils/ppocr_keys_v1.txt")
    verify(keys, "a1c84d9bdb9ab29043c58896224d32941783eb821629618416dcb08f12886492")
    (root / "keys.txt").write_bytes(keys)
