import unicodedata
import os, sys, cv2 as v, numpy as np, hashlib, subprocess as sp, json
from pathlib import Path
from PIL import Image, ImageDraw, ImageFont
from functools import lru_cache

v.setNumThreads(1)
W, H = 544, 960
red = "#ff5935"
gold = "#ffcc78"
white = "#fff9ed"
muted = "#c3d5d9"


def rgb(h):
    return tuple(bytes.fromhex(h[1:]))


def P(t, d=0.28):
    return min(1, max(0, t / d))


def ease(t, d=0.28):
    return 1 - (1 - P(t, d)) ** 3


def mix(a, b, u):
    return v.addWeighted(a, 1 - u, b, u, 0)


def plate(a, x, y, w, h, col, op=1):
    x0, y0 = max(0, int(x)), max(0, int(y))
    x1, y1 = min(W, int(x + w)), min(H, int(y + h))
    if x1 > x0 and y1 > y0:
        part = a[y0:y1, x0:x1]
        part[:] = mix(part, np.full_like(part, rgb(col)), op)


@lru_cache(350)
def glyph(s, size, col, kind, stroke, outline):
    name = {
        "serif": "NotoSerifCJK-Bold",
        "sans": "NotoSansCJK-Bold",
        "reg": "NotoSansCJK-Regular",
    }[kind]
    f = ImageFont.truetype(
        "/usr/share/fonts/opentype/noto/" + name + ".ttc", size, index=2
    )
    x, y, r, b = f.getbbox(s)
    pad = stroke + 3
    im = Image.new("RGBA", (r - x + pad * 2, b - y + pad * 2))
    ImageDraw.Draw(im).text(
        (pad - x, pad - y), s, col, font=f, stroke_width=stroke, stroke_fill=outline
    )
    return np.asarray(im)


def text(
    a,
    s,
    y,
    size=38,
    col=white,
    x=272,
    align="c",
    kind="sans",
    op=1,
    scale=1,
    stroke=0,
    outline="#12232d",
    limit=490,
    slant=0,
):
    if not s or op <= 0:
        return
    g = glyph(s, size, col, kind, stroke, outline)
    h, w = g.shape[:2]
    sc = min(limit / w, scale)
    if sc != 1:
        g = v.resize(
            g,
            None,
            fx=sc,
            fy=sc,
            interpolation=v.INTER_AREA if sc < 1 else v.INTER_CUBIC,
        )
    if slant:
        h, w = g.shape[:2]
        g = v.warpAffine(
            g, np.float32([[1, -slant, h * slant], [0, 1, 0]]), (w + int(h * slant), h)
        )
    h, w = g.shape[:2]
    l = round(x - w / 2 if align == "c" else x)
    t = round(y - h / 2)
    x0, x1 = max(0, l), min(W, l + w)
    y0, y1 = max(0, t), min(H, t + h)
    if x0 >= x1 or y0 >= y1:
        return
    p = g[y0 - t : y1 - t, x0 - l : x1 - l]
    r = a[y0:y1, x0:x1]
    m = p[:, :, 3:].astype("f") * (op / 255)
    r[:] = p[:, :, :3] * m + r * (1 - m)


def cover(im, k=1, px=0.5, py=0.5, w=W, h=H):
    ih, iw = im.shape[:2]
    s = k * max(w / iw, h / ih)
    return v.warpAffine(
        im,
        np.float32([[s, 0, (w - iw * s) * px], [0, s, (h - ih * s) * py]]),
        (w, h),
        borderMode=v.BORDER_REPLICATE,
    )


yy, xx = np.mgrid[:H, :W]


def shade(im, m, col=(4, 16, 24)):
    return (im * (1 - m[:, :, None]) + np.array(col, dtype="f") * m[:, :, None]).astype(
        "uint8"
    )


@lru_cache(12)
def fade(y1, y2):
    return np.clip((yy - y1) / (y2 - y1), 0, 1).astype("f")


lower = fade(504, 950) * 0.6
edge = np.clip(((xx - 272) / 355) ** 2 + ((yy - 422) / 520) ** 2 - 0.48, 0, 1).astype(
    "f"
)
blue = np.full((H, W, 3), (6, 26, 37), dtype="uint8")
for i in range(0, H, 34):
    v.line(blue, (0, i), (543, i), (11, 34, 45))
for i in range(0, W, 34):
    v.line(blue, (i, 0), (i, 959), (11, 34, 45))


def circle(a, src, t, cx, cy, r):
    u = ease(t, 0.23)
    if not u:
        return
    x = round(cx + (1 - u) * (W + r - cx))
    y = round(cy + 60 * (1 - u))
    crop = src[185:640, 44:499]
    im = v.resize(crop, (2 * r, 2 * r))
    im = v.warpAffine(
        im, v.getRotationMatrix2D((r, r), -88 * (1 - u), 1), (2 * r, 2 * r)
    )
    v.circle(a, (x, y), r + 4, rgb(white), -1, v.LINE_AA)
    v.circle(a, (x, y), r + 2, rgb("#162b39"), -1, v.LINE_AA)
    mask = np.zeros((r * 2, r * 2), np.uint8)
    v.circle(mask, (r, r), r, 255, -1, v.LINE_AA)
    n = min(2 * r, W - x + r)
    if n > 0:
        v.copyTo(im[:, :n], mask[:, :n], a[y - r : y + r, x - r : x - r + n])


def strip(a, t, s, y=602, sz=49, zoom=False):
    if t < 0:
        return
    u = ease(t, sty["target_entry_frames"] / 30)
    plate(a, -330 * (1 - u), y - 23, 323, 73, sty["left_plate"], 0.78)
    plate(a, 204 + 345 * (1 - u), y - 44, 340, 81, sty["right_plate"], 0.9)
    text(
        a,
        s,
        y + 2,
        sz,
        "#bb361c",
        op=ease(t - 0.04, 0.16),
        stroke=2,
        outline=sty["ink_outline"],
        scale=(
            (0.68 + 0.46 * ease(t, 0.25) - 0.14 * ease(t - 0.25, 0.25))
            if zoom
            else 0.95 + 0.05 * u
        ),
    )


def slide(a, t, title, y, size, col=white, x=272, align="c", kind="sans"):
    u = ease(t)
    text(a, title, y + 20 * (1 - u), size, col, x, align, kind, op=u)


def header(a, idx, title):
    plate(a, 35, 83, 5, 45, red)
    text(a, idx, 104, 19, gold, 51, "l")
    text(a, title, 104, 24, white, 112, "l")


def paste(a, b):
    a[: len(b)] = b


def draw(src, images, frame):
    buffers = [src, blue, *images]
    functions = {
        "plate": plate,
        "text": text,
        "caption": text,
        "header": header,
        "circle": circle,
        "strip": strip,
        "slide": slide,
        "line": v.line,
        "dot": v.circle,
        "fillConvexPoly": v.fillConvexPoly,
        "paste": paste,
    }
    commands, result = frame
    if len(commands) > 128:
        raise ValueError("too many commands")
    for op, args, kw in commands:
        a = buffers[args[0]]
        rest = args[1:]
        if op == "clone":
            buffers.append(a.copy())
        elif op == "cover":
            buffers.append(cover(a, *rest, **kw))
        elif op == "mix":
            buffers.append(mix(a, buffers[rest[0]], rest[1]))
        elif op == "shade":
            key, *values = rest[0]
            if key == "edge":
                m = edge * values[0]
            elif key == "fade":
                start, end, k, offset = values
                m = fade(start, end) * k + offset
            else:
                raise ValueError(key)
            buffers.append(shade(a, m))
        else:
            if args[0] < len(images) + 2:
                raise ValueError("immutable source")
            if op in ("paste", "circle"):
                rest[0] = buffers[rest[0]]
            if op == "fillConvexPoly":
                rest[0] = np.int32(rest[0])
            functions[op](a, *rest, **kw)
    out = buffers[result]
    if out.shape != (H, W, 3):
        raise ValueError("wrong frame size")
    return out


def digest(path):
    with open(path, "rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def audio(path):
    return (
        sp.check_output(
            [
                "ffmpeg",
                "-v",
                "error",
                "-i",
                str(path),
                "-map",
                "0:a:0",
                "-c",
                "copy",
                "-f",
                "hash",
                "-",
            ]
        )
        .decode()
        .strip()
    )


def main(stage, project, pin, source, directory, start):
    global sty
    data = Path(project).read_bytes()
    if hashlib.sha256(data).hexdigest() != pin:
        raise ValueError("project digest mismatch")
    p = json.loads(data)
    if p["version"] != 1 or digest(source) != p["source"] or not p["credits"].strip():
        raise ValueError("invalid project or source")
    sty = p["style"]
    images = []
    for name, expected in p["images"]:
        path = Path(project).parent / name
        if Path(name).name != name or path.is_symlink() or digest(path) != expected:
            raise ValueError("invalid asset")
        images.append(v.cvtColor(v.imread(str(path)), v.COLOR_BGR2RGB))
    frames = p["frames"]
    start = int(start)
    sample = start >= 0
    first = max(0, start)
    count = 120 if sample else len(frames)
    cap = v.VideoCapture(source)
    if [cap.get(k) for k in (3, 4, 5, 7)] != [
        W,
        H,
        30,
        len(frames),
    ] or first + count > len(frames):
        raise ValueError("expected matching 544x960 30 fps timeline")
    root = Path(directory)
    movie = root / "pending.mp4"
    if stage == "validate":
        blocked = json.loads(os.environ["AF_OVERLAY_POLICY"])["blocked"]
        for index, (commands, _) in enumerate(frames):
            for op, args, kw in commands:
                if op not in ("text", "strip", "header", "slide"):
                    continue
                for item in [*args, *kw.values()]:
                    if not isinstance(item, str):
                        continue
                    clean = "".join(
                        c
                        for c in item
                        if not c.isspace()
                        and not unicodedata.category(c).startswith("P")
                        and unicodedata.category(c) != "Cf"
                    )
                    if any(label in clean for label in blocked):
                        raise ValueError(f"draft overlay at frame {index}: {item}")
        (root / "credits.txt").write_text(p["credits"])
    elif stage == "render":
        if sample:
            cap.set(v.CAP_PROP_POS_FRAMES, first)
        inputs = (
            ["-an"]
            if sample
            else ["-i", source, "-map", "0:v", "-map", "1:a:0", "-c:a", "copy"]
        )
        with sp.Popen(
            [
                "ffmpeg",
                "-v",
                "error",
                "-n",
                "-f",
                "rawvideo",
                "-pix_fmt",
                "rgb24",
                "-s",
                "544x960",
                "-r",
                "30",
                "-i",
                "-",
                *inputs,
                "-metadata",
                "comment=" + p["credits"],
                "-c:v",
                "libx264",
                "-preset",
                "veryfast",
                "-threads",
                "4",
                "-crf",
                "16",
                "-pix_fmt",
                "yuv420p",
                "-movflags",
                "+faststart",
                str(movie),
            ],
            stdin=sp.PIPE,
        ) as pipe:
            for frame in frames[first : first + count]:
                ok, src = cap.read()
                if not ok:
                    raise ValueError("missing frame")
                pipe.stdin.write(
                    draw(v.cvtColor(src, v.COLOR_BGR2RGB), images, frame).tobytes()
                )
        if pipe.returncode:
            raise ValueError("encoder failed")
    elif stage == "verify":
        probe = v.VideoCapture(str(movie))
        if sum(1 for _ in iter(probe.grab, False)) != count or probe.get(5) != 30:
            raise ValueError("frame mismatch")
        if not sample and audio(source) != audio(movie):
            raise ValueError("audio mismatch")
        report = dict(
            project=pin,
            source=p["source"],
            frames=count,
            first=first,
            audio_copy=not sample,
            sha256=digest(movie),
        )
        (root / "verification.json").write_text(json.dumps(report, indent=2))
        movie.rename(root / ("sample.mp4" if sample else "candidate.mp4"))
        print(json.dumps(report))
    else:
        raise ValueError(stage)


if __name__ == "__main__":
    main(*sys.argv[1:])
