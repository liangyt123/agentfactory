"""Curated public stills only. No user media, transcript or private queries."""
import hashlib
import json
import pathlib
import sys
import urllib.parse
import urllib.request
from PIL import Image, ImageOps
import io

root = pathlib.Path(sys.argv[1])
root.mkdir(parents=True, exist_ok=False)
items = json.loads(pathlib.Path("tools/video/public-stills.json").read_text())
Image.MAX_IMAGE_PIXELS = 40_000_000
out = []
for item in items:
    url = item["url"]
    if urllib.parse.urlsplit(url).hostname != "upload.wikimedia.org":
        raise ValueError("unexpected public media host")
    req = urllib.request.Request(url, headers={"User-Agent": "AgentFactory-public-still-fixture/1.0 (https://github.com/liangyt123/agentfactory)"})
    with urllib.request.urlopen(req, timeout=45) as response:
        if urllib.parse.urlsplit(response.geturl()).hostname != "upload.wikimedia.org":
            raise ValueError("unexpected redirect")
        data = response.read(16 * 1024 * 1024 + 1)
    if not data or len(data) > 16 * 1024 * 1024:
        raise ValueError("invalid media size")
    with Image.open(io.BytesIO(data)) as im:
        im = ImageOps.exif_transpose(im).convert("RGB")
        im.thumbnail((1800, 1800), Image.Resampling.LANCZOS)
        name = item["id"] + ".jpg"
        path = root / name
        im.save(path, quality=92, optimize=True)
    out.append(dict(item, path=name, source_sha256=hashlib.sha256(data).hexdigest(),
                    sha256=hashlib.sha256(path.read_bytes()).hexdigest(),
                    modifications="EXIF orientation normalized and resized; further crop or color grading must be recorded"))
(root / "manifest.json").write_text(json.dumps(out, ensure_ascii=False, indent=2) + "\n")
