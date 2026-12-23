import unicodedata
import os, sys, cv2 as v, numpy as np, hashlib, subprocess as sp, json
from pathlib import Path
from PIL import Image, ImageDraw, ImageFont
from functools import lru_cache

v.setNumThreads(1)
W, H = 544, 960
HD = False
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
    if HD:
        x, y, w, h = x * W / 544, y * 2, w * W / 544, h * 2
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
    if HD:
        x, y, size, stroke, limit = (
            x * W / 544,
            y * 2,
            size * 2,
            stroke * 2,
            limit * W / 544,
        )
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
    if HD:
        w, h = round(w * W / 544), h * 2
    ih, iw = im.shape[:2]
    if iw == w and ih == h and k >= 1:
        cw, ch = round(iw / k), round(ih / k)
        x, y = round((iw - cw) * px), round((ih - ch) * py)
        return v.resize(im[y : y + ch, x : x + cw], (w, h))
    s = k * max(w / iw, h / ih)
    return v.warpAffine(
        im,
        np.float32([[s, 0, (w - iw * s) * px], [0, s, (h - ih * s) * py]]),
        (w, h),
        borderMode=v.BORDER_REPLICATE,
    )


yy, xx = np.mgrid[:H, :W]


def shade(im, m, col=(4, 16, 24)):
    return v.blendLinear(im, matte(col), 1 - m, m)


@lru_cache(4)
def matte(col):
    return np.full((H, W, 3), col, dtype="uint8")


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


def circle(a, src, t, cx, cy, r, box=None):
    u = ease(t, 0.23)
    if not u:
        return
    if HD:
        cx, cy, r = round(cx * W / 544), cy * 2, r * 2
    x = round(cx + (1 - u) * (W + r - cx))
    y = round(cy + 60 * (1 - u))
    left, top, side = box or (44, 185, 455)
    if HD:
        left, top, side = round(left * W / 544), top * 2, round(side * W / 544)
    crop = src[top : top + side, left : left + side]
    im = v.resize(crop, (2 * r, 2 * r))
    im = v.warpAffine(
        im, v.getRotationMatrix2D((r, r), -88 * (1 - u), 1), (2 * r, 2 * r)
    )
    v.circle(a, (x, y), r + 4, rgb(white), -1, v.LINE_AA)
    v.circle(
        a,
        (x, y),
        r + 2,
        rgb("#74121c" if sty.get("red_theme") else "#162b39"),
        -1,
        v.LINE_AA,
    )
    mask = np.zeros((r * 2, r * 2), np.uint8)
    v.circle(mask, (r, r), r, 255, -1, v.LINE_AA)
    n = min(2 * r, W - x + r)
    if n > 0:
        v.copyTo(im[:, :n], mask[:, :n], a[y - r : y + r, x - r : x - r + n])


def strip(a, t, s, y=602, sz=49, zoom=False, contrast=False):
    if t < 0:
        return
    u = ease(t, sty["target_entry_frames"] / 30)
    if contrast:
        plate(
            a,
            42,
            y - 43,
            460,
            86,
            "#870e1a" if sty.get("red_theme") else "#202733",
            0.94 * u,
        )
        text(a, s, y, sz, white, op=u, scale=0.95 + 0.05 * u)
        return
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


def caption(a, s, y, *args, wrap=None, **kw):
    if not wrap:
        return text(a, s, y, *args, **kw)
    text(a, s[:wrap], y - 23, *args, **kw)
    text(a, s[wrap:], y + 23, *args, **kw)


def draw(src, images, frame):
    buffers = [src, blue, *images]
    functions = {
        "plate": plate,
        "text": text,
        "caption": caption,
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
            buffers.append(
                shade(
                    a,
                    m,
                    (
                        (88, 8, 17)
                        if sty.get("red_theme")
                        and any(o in ("header", "paste") for o, _, _ in commands)
                        else (4, 16, 24)
                    ),
                )
            )
        else:
            if args[0] < len(images) + 2:
                raise ValueError("immutable source")
            if op in ("paste", "circle"):
                rest[0] = buffers[rest[0]]
            if HD and op in ("dot", "line", "fillConvexPoly"):

                def xy(pt):
                    return [round(pt[0] * W / 544), round(pt[1] * 2)]

                if op == "fillConvexPoly":
                    rest[0] = [xy(q) for q in rest[0]]
                else:
                    rest[0] = xy(rest[0])
                    rest[1] = xy(rest[1]) if op == "line" else rest[1] * 2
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


def pcm(path):
    raw = sp.check_output(
        [
            "ffmpeg",
            "-v",
            "error",
            "-i",
            str(path),
            "-map",
            "0:a:0",
            "-ar",
            "48000",
            "-ac",
            "1",
            "-f",
            "f32le",
            "-",
        ]
    )
    return np.frombuffer(raw, "<f4")


def effect(kind, pitch):
    t = np.arange(14400) / 48000
    phase = 2 * np.pi * t * pitch
    if kind == "sweep":
        rng = np.random.default_rng(42)
        noise = np.convolve(rng.standard_normal(len(t)), np.hanning(18) / 18, "same")
        wave = (noise + 0.11 * np.sin(phase * (240 + 1800 * t))) * np.sin(
            np.pi * t / 0.3
        ) ** 3
    elif kind == "hit":
        wave = np.sin(phase * (102 + 82 * np.exp(-25 * t))) * np.exp(
            -22 * t
        ) + 0.47 * np.sin(phase * 810) * np.exp(-73 * t)
    elif kind == "tick":
        wave = (np.sin(phase * 960) + 0.45 * np.sin(phase * 1480)) * np.exp(-56 * t)
    elif kind == "chime":
        wave = (
            np.sin(phase * 660)
            + 0.46 * np.sin(phase * 990)
            + 0.18 * np.sin(phase * 1320)
        ) * np.exp(-14 * t)
    else:
        raise ValueError("unknown effect")
    wave *= np.minimum(1, t / 0.003) * np.minimum(1, (0.3 - t) / 0.03)
    return wave / np.max(np.abs(wave))


def make_stem(cues, first, count):
    stem = np.zeros(count * 1600, dtype="<f4")
    for frame, kind, db, pitch in cues:
        if (
            not isinstance(frame, int)
            or frame < 0
            or not -42 <= db <= -16
            or not 0.5 <= pitch <= 2
        ):
            raise ValueError("invalid effect cue")
        start = frame * 1600 - first * 1600
        wave = effect(kind, pitch) * 10 ** (db / 20)
        left = max(start, 0)
        right = min(start + len(wave), len(stem))
        if right > left:
            stem[left:right] += wave[left - start : right - start]
    if np.max(np.abs(stem)) > 0.22:
        raise ValueError("overlapping effects too loud")
    return stem


def guard_splices(voice, cuts):
    # Test the retained sides at the actual video-frame boundary.
    # A quiet ASR search result may shift by up to 16.7 ms on rounding.
    for left, right in cuts:
        for edge, sign in ((left, -1), (right, 1)):
            off = 1600 * edge
            side = voice[max(0, off-480):off] if sign < 0 else voice[off:off+480]
            if len(side) and (not np.isfinite(side).all() or np.mean(side**2) > .015**2):
                raise ValueError(f"unsafe retained speech at source frame {edge}, review cut {left}:{right}")


def condition_voice(voice, cuts, repairs):
    """Apply reviewed, source-clock envelopes before mixing. Never shift sync."""
    if not repairs:
        return voice
    voice = voice.copy()
    for repair in repairs:
        kind, ms = repair
        offset = ms * 48
        if type(ms) is not int or offset < 2400 or offset + 2400 >= len(voice):
            raise ValueError("invalid speech cue")
        if kind in ("contrast","linked"):
            l,r = next(((a,b) for a,b in cuts if round(a*1000/30)==ms), (0,0))
            if not 0<r-l<=6 or l<4 or r*1600+480>len(voice) or np.max(abs(voice[l*1600:r*1600]))>=.01:
                raise ValueError("unverified narration pause")
            if kind=="contrast":
                tail = voice[l*1600-6240:l*1600]
                if np.max(abs(tail))<.055:
                    tail *= np.interp(np.arange(len(tail)),[0,1680,6239],[1,.15,.15])
            else:
                tail = voice[l*1600-1600:l*1600]
                head = voice[r*1600:r*1600+480]
                if max(np.max(abs(tail)),np.max(abs(head)))<.012:
                    tail[:480] *= np.linspace(1,0,480)
                    tail[480:] = 0
                    head *= np.linspace(0,1,480)
        elif kind in ("level_up","level_down"):
            region = voice[offset-960:offset+8640]
            if len(region)!=9600 or not np.isfinite(region).all():
                raise ValueError("invalid level window")
            db = 1.8 if kind=="level_up" else -1.8
            if db>0:
                db = min(db, max(0.,20*np.log10(.96/max(float(np.max(abs(region))),1e-8))))
            envelope = np.ones(9600)
            envelope[:960] = np.sin(np.linspace(0,np.pi/2,960))**2
            envelope[-4800:] = np.cos(np.linspace(0,np.pi/2,4800))**2
            region *= 10**(db*envelope/20)
        elif kind == "join":
            # Use adjacent room tone only for a reviewed fragment before the
            # onset. Keep the transient and the remainder at the original time.
            left, right = next(((a, b) for a, b in cuts if round(b * 1000 / 30) == ms),
                               (None, None))
            if left is None or left < 2:
                raise ValueError("speech cue outside cut")
            offset = right * 1600
            bed = voice[left * 1600 - 960:left * 1600]
            region = voice[offset:offset+960]
            if np.max(abs(bed)) >= .01 or not np.isfinite(region).all():
                raise ValueError("missing clean room tone")
            energy = np.convolve(region**2, np.ones(96)/96, mode="valid")
            start = int(np.argmin(energy[:385]))
            if energy[start] > .01**2:
                raise ValueError("no safe subframe boundary")
            fade = np.sin(np.clip((np.arange(960)-start)/480, 0, 1)*np.pi/2)**2
            region[:] = bed * (1-fade) + region * fade
        elif kind in ("onset", "tail"):
            side = voice[offset:offset+1200] if kind == "onset" else voice[offset-1200:offset][::-1]
            quiet = voice[offset-960:offset] if kind == "onset" else voice[offset:offset+960]
            if np.mean(quiet**2) > .006**2 or np.mean(side[:240]**2) < .02**2:
                raise ValueError("unconfirmed speech edge")
            before = float(np.mean(side[:240]**2))
            side *= .35 + .65 * np.sin(np.linspace(0, np.pi/2, len(side)))**2
            after = float(np.mean(side[:240]**2))
            if not np.isfinite(after) or not .1*before <= after <= .25*before:
                raise ValueError("speech taper verification failed")
        else:
            raise ValueError("unknown speech repair")
    return voice


def narration_pauses(cuts, repairs):
    for kind,ms in repairs or ():
        if kind in ("contrast","linked"):
            a = next(l for l,r in cuts if round(l*1000/30)==ms)
            yield kind, a-sum(r-l for l,r in cuts if r<=a)


def mix_inputs(source, stem, first, root, cuts, bed, repairs=()):
    voice = condition_voice(pcm(source).copy(), cuts, repairs)
    for l, r in reversed(cuts):
        if 0 < l < r < len(voice) // 1600:
            voice[l * 1600 - 240 : l * 1600] *= np.linspace(1, 0, 240)
            voice[r * 1600 : r * 1600 + 240] *= np.linspace(0, 1, 240)
        voice = np.r_[voice[: l * 1600], voice[r * 1600 :]]
    if bed is not None:
        block = np.pad(voice[: len(bed)], (0, max(0, len(bed) - len(voice)))).reshape(
            -1, 1600
        )
        activity = np.sqrt((block**2).mean(axis=1)) > 0.008
        level = np.convolve(
            np.pad(activity.astype(float), (4, 4), mode="edge"),
            np.ones(9) / 9,
            mode="valid",
        )
        ticks = np.arange(len(level)) * 1600
        gains = 0.195 - 0.103 * level
        for offset in range(0, len(bed), 480000):
            chunk = bed[offset : offset + 480000]
            chunk *= np.interp(np.arange(offset, offset + len(chunk)), ticks, gains)
        for mode,frame in narration_pauses(cuts,repairs):
            begin = max(0,frame*1600-28800)
            part = bed[begin:frame*1600+43200]
            knots,depth = (([-.45,-.06,.48,.9],.43) if mode=="contrast"
                           else ([-.47,-.13,.31,.71],.20))
            part *= np.interp((np.arange(len(part))+begin-frame*1600)/48000,knots,[1,depth,depth,1])
        del block
    voice = voice[first * 1600 : first * 1600 + len(stem)]
    if abs(len(voice) - len(stem)) > 1600:
        raise ValueError("audio length mismatch")
    voice = np.pad(voice, (0, len(stem) - len(voice)))
    mix = voice + stem
    if bed is not None:
        music = bed[first * 1600 : first * 1600 + len(stem)]
        if np.sqrt(np.mean(music**2)) < 0.001:
            raise ValueError("silent BGM")
        mix += music
        music.astype("<f4").tofile(root / "music.f32")
    gain = min(1.0, 0.8 / max(0.001, float(np.max(np.abs(mix)))))
    path = root / "mix.f32"
    (mix * gain).astype("<f4").tofile(path)
    return [
        "-f",
        "f32le",
        "-ar",
        "48000",
        "-ac",
        "1",
        "-i",
        str(path),
        "-map",
        "0:v",
        "-map",
        "1:a",
        "-c:a",
        "aac",
        "-b:a",
        "192k",
    ]


def verify_mix(movie, stem, root):
    actual = pcm(movie)
    expected = np.fromfile(root / "mix.f32", dtype="<f4")
    if not len(stem) <= len(actual) < len(stem) + 1024:
        raise ValueError("encoded audio length")
    error = actual[: len(stem)] - expected
    peak = float(np.max(np.abs(actual)))
    if (
        not np.isfinite(peak)
        or peak >= 1
        or np.linalg.norm(error) > 0.1 * np.linalg.norm(expected)
    ):
        raise ValueError("distorted mix")
    if np.any(stem) and abs(float(np.dot(error, stem))) > 0.2 * float(
        np.dot(stem, stem)
    ):
        raise ValueError("missing effects")
    if (root / "music.f32").exists():
        bg = np.fromfile(root / "music.f32", dtype="<f4")
        if abs(float(np.dot(error, bg))) > 0.15 * float(np.dot(bg, bg)):
            raise ValueError("missing BGM")
    (root / "mix.f32").unlink()
    return peak


def plan_effects(frames):
    """Detect entrances on the full timeline before slicing a preview."""
    previous = set()
    events = []
    for i, (ops, _) in enumerate(frames):
        active = set()
        for op, a, kw in ops:
            if op == "header":
                key = ("card", *a[1:3])
                cue = (-3, "sweep", -23, 1)
            elif op == "strip" and a[1] >= 0:
                key = ("strip", a[2])
                cue = (-3, "sweep", -22, 1.15)
                if key not in previous and (kw.get("zoom") or len(a) > 5 and a[5]):
                    events.append((i + 6, "hit", -20, 1.15))
            elif op == "slide" and a[1] >= 0 and a[4] >= 40:
                key = ("title", a[2])
                if i < 30 or i > len(frames) - 90:
                    cue = (1, "hit" if i < 30 else "chime", -23, 1.1)
                else:
                    cue = (2, "hit", -21, 1) if a[4] >= 50 else (1, "tick", -25, 1.1)
            elif op == "plate" and 0 < a[4] <= 5 and a[3] > 0:
                key = ("line", a[1], a[5])
                cue = (0, "tick", -25, 0.85)
            elif op == "text" and kw.get("op", 1) > 0 and a[3] >= 28:
                key = ("keyword", a[1])
                cue = (0, "tick", -26, 1)
            else:
                continue
            if key not in previous and key not in active:
                events.append((max(0, i + cue[0]), *cue[1:]))
            active.add(key)
        previous = active
    chosen = []
    reserved = set()
    for event in sorted(events, key=lambda e: (-e[2], e[0])):
        if event[0] < len(frames) and event[0] not in reserved:
            chosen.append(event)
            reserved.update(range(event[0] - 8, event[0] + 9))
    return sorted(chosen)


def score(count):
    """Original instrumental: syncopated bass, plucked chords and soft drums."""
    n = count * 1600
    out = np.zeros(n, dtype="f")
    beat = 48000 * 60 / 104
    rng = np.random.default_rng(819)
    chords = [
        (38, 57, 60, 65, 69),
        (34, 53, 57, 62, 65),
        (41, 57, 60, 64, 67),
        (36, 55, 60, 62, 64),
    ]

    def add(pos, duration, note, level, kind):
        i = round(pos * beat)
        if i >= n:
            return
        t = np.arange(min(n - i, round(duration * beat))) / 48000
        phase = 2 * np.pi * 440 * 2 ** ((note - 69) / 12) * t
        if kind == "kick":
            w = np.sin(2 * np.pi * (53 * t + 1.7 * (1 - np.exp(-38 * t)))) * np.exp(
                -17 * t
            )
        elif kind == "hat":
            noise = rng.normal(size=len(t) + 1)
            w = np.diff(noise) * np.exp(-48 * t)
        else:
            w = (
                np.sin(phase) + 0.23 * np.sin(phase * 2) + 0.08 * np.sin(phase * 3)
            ) * np.exp(-t * (5 if kind == "pluck" else 1.8))
        out[i : i + len(t)] += (
            level
            * w
            * np.minimum(1, t / 0.008)
            * np.minimum(1, (len(t) / 48000 - t) / 0.05)
        )

    for bar in range(int(n / (beat * 4)) + 1):
        root, *notes = chords[bar % 4]
        for off in (0, 1.5, 2.75):
            add(bar * 4 + off, 1, root, 0.19, "bass")
        for j in range(8):
            if j in (0, 3, 4, 6, 7):
                add(
                    bar * 4 + j / 2,
                    1.1,
                    notes[[0, 1, 2, 1, 3, 2, 1, 2][j]],
                    0.082,
                    "pluck",
                )
            if bar and j % 2:
                add(bar * 4 + j / 2, 0.24, 0, 0.022, "hat")
            if j in (0, 4):
                add(bar * 4 + j / 2, 0.48, 0, 0.24, "kick")
    for ramp, samples in ((out, 14400), (out[::-1], 62400)):
        size = min(n, samples)
        ramp[:size] *= np.arange(size) / samples
    return out


def contrast_cuts(frames, voice, ms):
    if not ms:
        return []
    if not 200 <= ms <= 600:
        raise ValueError("pause target out of range")
    if len(voice) < len(frames) * 1600 - 1600:
        raise ValueError("short narration")
    blocks = np.pad(
        voice[: len(frames) * 1600], (0, max(0, len(frames) * 1600 - len(voice)))
    ).reshape(-1, 1600)
    silent = np.max(np.abs(blocks), axis=1) < 0.01
    cuts = []
    last = -1000
    for i, (ops, _) in enumerate(frames):
        for op, a, kw in ops:
            if op != "strip" or a[1] < 0:
                continue
            zoom = kw.get("zoom", False) or len(a) > 5 and a[5]
            if not zoom:
                last = i
            if zoom and 0 <= a[1] < 1 / 30 and i - last <= 45:
                lo = max(0, i - 60)
                changes = (
                    np.flatnonzero(
                        np.diff(np.r_[False, silent[lo:i], False].astype(int))
                    ).reshape(-1, 2)
                    + lo
                )
                for l, r in changes[::-1]:
                    keep = round(ms * 0.03)
                    if i - r <= 15 and r - l >= max(18, keep + 5):
                        if cuts and l < cuts[-1][1]:
                            break
                        cuts.append((int(l + keep // 2), int(r - keep + keep // 2)))
                        break
    return cuts


def personalize(p):
    global blue, sty
    if p.get("preferences", {}).get("theme", "original") == "original":
        return
    if p["preferences"]["theme"] != "red":
        raise ValueError("unsupported theme")
    blue[:] = (105, 11, 20)
    blue[::34, :] = (124, 20, 27)
    blue[:, ::34] = (124, 20, 27)
    sty["right_plate"] = "#b41622"
    sty["red_theme"] = True
    colors = {
        "#04121a": "#670710",
        "#061a25": "#680916",
        "#132d3d": "#a6101c",
        "#64838d": "#e68d76",
    }
    for commands, _ in p["frames"]:
        for op, args, kw in commands:
            if op == "plate":
                args[5] = colors.get(args[5], args[5])
            if op == "dot" and args[3] == [15, 55, 69]:
                args[3] = [168, 24, 32]
            if op == "line" and args[3] == [54, 101, 114]:
                args[3] = [228, 120, 100]
            if op == "caption" and kw.get("outline") == "#13171b":
                kw["outline"] = "#210e10"


def changed_gops(keys, before, after):
    if (
        len(before) != len(after)
        or not keys
        or keys[0] != 0
        or keys != sorted(set(keys))
        or keys[-1] >= len(after)
    ):
        raise ValueError("invalid cached timeline")
    return [
        (a, b)
        for a, b in zip(keys, keys[1:] + [len(after)])
        if before[a:b] != after[a:b]
    ]


def retained_gops(keys, original, retained, before, after):
    """Project closed GOP boundaries onto a timeline with additional removals."""
    from bisect import bisect_left
    if original == retained:
        spans = changed_gops(keys, before, after)
        return {k: k for k in keys}, {a: (a, b) for a, b in spans}
    if (not keys or keys[0] != 0 or keys != sorted(set(keys))
            or keys[-1] >= len(original) or not retained
            or len(before) != len(original) or len(after) != len(retained)
            or retained != sorted(set(retained)) or original != sorted(set(original))
            or not set(retained).issubset(original)):
        raise ValueError("incompatible cached project")
    offsets = {k: bisect_left(retained, original[k]) for k in keys}
    spans = {}
    for a, b in zip(keys, keys[1:] + [len(original)]):
        start, end = offsets[a], offsets.get(b, len(retained))
        if (original[a:b] != retained[start:end] or before[a:b] != after[start:end]):
            if end - start < 5:
                raise ValueError("incompatible cached project")
            spans[a] = (start, end)
    return offsets, spans


def same_picture(original, revised):
    """Check compressed video, presentation times and display metadata."""
    def identity(path):
        import av
        with av.open(str(path)) as f:
            v = f.streams.video[0]
            h = hashlib.sha256(v.codec_context.extradata or b"")
            count = 0
            for pkt in f.demux(v):
                if not pkt.size:
                    continue
                if pkt.pts is None or pkt.dts is None:
                    raise ValueError("unclocked video")
                h.update(str((pkt.pts*v.time_base, pkt.dts*v.time_base, pkt.duration*v.time_base, pkt.size)).encode())
                h.update(bytes(pkt))
                count += 1
            if count != v.frames or not count:
                raise ValueError("incomplete video")
            return (v.width,v.height,v.average_rate,v.sample_aspect_ratio,v.metadata.get("rotate"),h.digest())
    return identity(original) == identity(revised)


def render_delta(root, project, cuts, indices, images, cap, inputs, movie, current):
    """Reuse only unchanged closed GOPs of an operator-pinned technical candidate."""
    import av
    import tempfile

    prior = Path(os.environ["AF_RENDER_CACHE"])
    report = prior / "result.json"
    if digest(str(report)) != os.environ["AF_RENDER_PIN"]:
        raise ValueError("untrusted render cache")
    r = json.loads(report.read_bytes())
    old = prior / "pending-review.mp4"
    if not old.exists():
        old = prior / "review.mp4"
    source = prior / "project.json"
    if (
        digest(str(old)) != r["sha"]
        or digest(str(source)) != r["verification"]["project"]
    ):
        raise ValueError("stale render cache")
    original = list(range(len(project["frames"])))
    for a, b in reversed(r["verification"]["cuts"]):
        del original[a:b]
    previous = json.loads(source.read_bytes())
    personalize(previous)
    if previous["source"] != project["source"] and os.getenv("AF_CACHE_ORIGINAL"):
        original_media = Path(os.environ["AF_CACHE_ORIGINAL"])
        if (digest(str(original_media)) != previous["source"] or
                not same_picture(original_media,current)):
            raise ValueError("changed video in voice-only revision")
        previous["source"] = project["source"]
        previous["credits"] = project["credits"]
    if {k: v for k, v in previous.items() if k not in ("frames", "reviewed_retakes", "silence_cuts", "speech_repairs")} != {
        k: v for k, v in project.items() if k not in ("frames", "reviewed_retakes", "silence_cuts", "speech_repairs")
    } or len(previous["frames"]) != len(project["frames"]):
        raise ValueError("incompatible cached project")
    before = [previous["frames"][i] for i in original]
    after = [project["frames"][i] for i in indices]
    keys = []
    with av.open(str(old)) as src:
        video = src.streams.video[0]
        if (video.width, video.height, video.average_rate) != (
            W,
            H,
            30,
        ) or video.frames != len(before):
            raise ValueError("incompatible video")
        for pkt in src.demux(video):
            if pkt.is_keyframe:
                stamp = pkt.pts * video.time_base * 30
                if stamp.denominator != 1:
                    raise ValueError("off-grid keyframe")
                keys.append(int(stamp))
    offsets, changes = retained_gops(keys, original, indices, before, after)
    spans = list(changes.values())
    if not spans:
        # Rebuild audio and mux even for an unchanged video track.
        sp.run(["ffmpeg", "-v", "error", "-n", "-i", str(old), *inputs,
                "-metadata", "comment=" + project["credits"], "-c:v", "copy",
                "-movflags", "+faststart", str(movie)], check=True)
        (root / "render-delta.json").write_text(json.dumps(dict(
            parent=r["sha"], intervals=[], frames=0, total=len(after))))
        return
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        tmp = Path(tmp)
        for a, b in spans:
            print("render changed interval", a, b, flush=True)
            cap.set(v.CAP_PROP_POS_FRAMES, indices[a])
            cursor = indices[a]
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
                    f"{W}x{H}",
                    "-r",
                    "30",
                    "-i",
                    "-",
                    "-c:v",
                    "libx264",
                    "-preset",
                    "superfast" if HD else "veryfast",
                    "-threads",
                    "4",
                    "-crf",
                    "18" if HD else "16",
                    "-pix_fmt",
                    "yuv420p",
                    str(tmp / f"{a}.mp4"),
                ],
                stdin=sp.PIPE,
            ) as pipe:
                for i in range(a, b):
                    while cursor < indices[i]:
                        if not cap.grab():
                            raise ValueError("missing skip")
                        cursor += 1
                    ok, raw = cap.read()
                    if not ok or int(cap.get(1)) != indices[i] + 1:
                        raise ValueError("incorrect source seek")
                    cursor += 1
                    pipe.stdin.write(
                        draw(
                            v.cvtColor(raw, v.COLOR_BGR2RGB), images, after[i]
                        ).tobytes()
                    )
            if pipe.returncode:
                raise ValueError("failed GOP")
        cache = tmp / "video.mp4"
        pending = changes.copy()
        with av.open(str(old)) as src, av.open(str(cache), "w") as out:
            video = src.streams.video[0]
            dst = out.add_stream_from_template(video)
            skip = False
            shift = 0
            count = 0
            for pkt in src.demux(video):
                if pkt.dts is None:
                    continue
                idx = int(pkt.pts * video.time_base * 30)
                if pkt.is_keyframe:
                    if count != offsets[idx]:
                        raise ValueError("open GOP")
                    skip = idx in pending
                    shift = pkt.pts - int(round(count / (30 * video.time_base)))
                if pkt.is_keyframe and skip:
                    start, end = pending.pop(idx)
                    with av.open(str(tmp / f"{start}.mp4")) as part:
                        stream = part.streams.video[0]
                        if (
                            stream.time_base != video.time_base
                            or stream.codec_context.extradata
                            != video.codec_context.extradata
                            or stream.frames != end - start
                        ):
                            raise ValueError("incompatible segment")
                        for item in part.demux(stream):
                            if item.dts is None:
                                continue
                            item.pts += pkt.pts - shift
                            item.dts += pkt.pts - shift
                            item.stream = dst
                            out.mux(item)
                            count += 1
                if not skip:
                    pkt.pts -= shift
                    pkt.dts -= shift
                    pkt.stream = dst
                    out.mux(pkt)
                    count += 1
            if count != len(after) or pending:
                raise ValueError("incomplete stream")
        sp.run(
            [
                "ffmpeg",
                "-v",
                "error",
                "-n",
                "-i",
                str(cache),
                *inputs,
                "-metadata",
                "comment=" + project["credits"],
                "-c:v",
                "copy",
                "-movflags",
                "+faststart",
                str(movie),
            ],
            check=True,
        )
    (root / "render-delta.json").write_text(
        json.dumps(
            dict(
                parent=r["sha"],
                intervals=spans,
                frames=sum(b - a for a, b in spans),
                total=len(after),
            )
        )
    )


def main(stage, project, pin, source, directory, start):
    global sty, HD, W, H, blue, yy, xx, edge
    data = Path(project).read_bytes()
    if hashlib.sha256(data).hexdigest() != pin:
        raise ValueError("project digest mismatch")
    p = json.loads(data)
    if p["version"] != 1 or digest(source) != p["source"] or not p["credits"].strip():
        raise ValueError("invalid project or source")
    master = Path(project).parent / "hd.mp4"
    if p.get("master"):
        if master.is_symlink() or digest(str(master)) != p["master"]:
            raise ValueError("HD input changed")
        HD = True
        W, H = 1080, 1920
        blue = v.resize(blue, (W, H))
        edge = v.resize(edge, (W, H))
        yy = np.broadcast_to(np.arange(H, dtype="f")[:, None] / 2, (H, W))
        fade.cache_clear()
        matte.cache_clear()
    sty = p["style"].copy()
    personalize(p)
    prefs = p.get("preferences", {})
    if prefs.get("music", "off") not in ("off", "pulse"):
        raise ValueError("unsupported music")
    music = prefs.get("music") == "pulse"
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

    cap = v.VideoCapture(str(master) if HD else source)
    if [cap.get(k) for k in (3, 4, 5, 7)] != [
        W,
        H,
        30,
        len(frames),
    ]:
        raise ValueError("expected matching 544x960 30 fps timeline")
    root = Path(directory)
    movie = root / "pending.mp4"
    cuts = (
        contrast_cuts(frames, pcm(source), prefs["contrast_pause_ms"])
        if prefs.get("contrast_pause_ms")
        else []
    )
    if p.get("reviewed_retakes"):
        for l, r in p["reviewed_retakes"]:
            if (
                not 0 <= l < r < len(frames)
                or r - l > 120
                or any(l < b and r > a for a, b in cuts)
            ):
                raise ValueError("invalid or overlapping retake")
            cuts.append((l, r))
        cuts.sort()
    if p.get("silence_cuts"):
        check = pcm(source)
        for l, r in p["silence_cuts"]:
            if (
                not 0 <= l < r <= len(frames)
                or np.max(np.abs(check[l * 1600 : r * 1600])) >= 0.01
            ):
                raise ValueError("unsafe trim")
            if all(r <= a or l >= b for a, b in cuts):
                cuts.append((l, r))
        cuts.sort()
    end = p.get("retained_frames", len(frames))
    if end != len(frames):
        if (
            not 120 <= end < len(frames)
            or len(frames) - end > 135
            or any(r > end for l, r in cuts)
        ):
            raise ValueError("invalid ending")
        if np.max(abs(pcm(source)[(end - 2) * 1600 : (end + 2) * 1600])) >= 0.013:
            raise ValueError("missing quiet ending")
        cuts.append((end, len(frames)))
    if cuts and p.get("audio_mode") == "auto":
        guard_splices(condition_voice(pcm(source), cuts, p.get("speech_repairs")), cuts)
    indices = list(range(len(frames)))
    for l, r in reversed(cuts):
        del indices[l:r]
    frames = [frames[i] for i in indices]
    count = 120 if sample else len(frames)
    if first + count > len(frames):
        raise ValueError("preview outside timeline")
    cues = p.get("effects", [])
    if cuts and (p.get("audio_mode") != "auto" or cues):
        raise ValueError("retiming requires auto effects")
    if music and p.get("audio_mode") == "voice_only":
        raise ValueError("music conflicts with voice_only")
    if p.get("audio_mode") == "auto":
        if cues:
            raise ValueError("choose either auto or explicit effects")
        cues = plan_effects(frames)
        pauses = list(narration_pauses(cuts,p.get("speech_repairs")))
        cues = [(i,k,max(-42,d-7) if k=="hit" and any(abs(i-f)<=90 for _,f in pauses) else d,pitch)
                for i,k,d,pitch in cues]
        if stage == "validate":
            (root / "effects.json").write_text(json.dumps(cues, indent=2))
    if not cues and p.get("audio_mode") != "voice_only":
        raise ValueError("require timed effects or explicit voice_only")
    if any(c[0] >= len(frames) for c in cues):
        raise ValueError("effect outside timeline")
    stem = make_stem(cues, first, count)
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
            cap.set(v.CAP_PROP_POS_FRAMES, indices[first])
        inputs = (
            ["-an"]
            if sample
            else ["-i", source, "-map", "0:v", "-map", "1:a:0", "-c:a", "copy"]
        )
        if cues or music:
            inputs = mix_inputs(
                source, stem, first, root, cuts, score(len(frames)) if music else None, p.get("speech_repairs")
            )
        if not sample:
            prior = root / "pass-0"
            if (prior / "result.json").is_file():
                os.environ["AF_RENDER_CACHE"] = str(prior)
                os.environ["AF_RENDER_PIN"] = digest(prior / "result.json")
            if os.getenv("AF_RENDER_CACHE"):
                try:
                    return render_delta(root, p, cuts, indices, images, cap, inputs, movie, source)
                except ValueError as exc:
                    if str(exc) not in ("incompatible cached project", "incompatible video"):
                        raise
                    print("Full render required:", exc, flush=True)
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
                f"{W}x{H}",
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
                "superfast" if HD else "veryfast",
                "-threads",
                "4",
                "-crf",
                "18" if HD else "16",
                "-pix_fmt",
                "yuv420p",
                "-movflags",
                "+faststart",
                str(movie),
            ],
            stdin=sp.PIPE,
        ) as pipe:
            cursor = indices[first]
            for idx, frame in zip(
                indices[first : first + count], frames[first : first + count]
            ):
                if idx % 900 == 0:
                    print("render source frame", idx, flush=True)
                while cursor < idx:
                    if not cap.grab():
                        raise ValueError("skip failed")
                    cursor += 1
                cursor += 1
                ok, src = cap.read()
                if not ok:
                    raise ValueError("missing frame")
                pipe.stdin.write(
                    draw(v.cvtColor(src, v.COLOR_BGR2RGB), images, frame).tobytes()
                )
        if pipe.returncode:
            raise ValueError("encoder failed")
    elif stage == "verify":
        fused = not sample and "inspect_video" in globals()
        probe = v.VideoCapture(str(movie))
        if (
            (probe.get(3), probe.get(4)) != (W, H)
            or (not fused and sum(1 for _ in iter(probe.grab, False)) != count)
            or probe.get(5) != 30
        ):
            raise ValueError("frame mismatch")
        probe.release()
        if not cues and not music and not sample and audio(source) != audio(movie):
            raise ValueError("audio mismatch")
        report = dict(
            project=pin,
            source=p["source"],
            frames=count,
            width=W,
            height=H,
            first=first,
            audio_copy=not cues and not music and not sample,
            preferences=prefs,
            cuts=cuts,
            effects=sum(first <= c[0] < first + count for c in cues),
            peak=verify_mix(movie, stem, root) if cues or music else None,
            sha256=digest(movie),
        )
        if fused:
            decoded = inspect_video(movie, p, report)
            if decoded["decoded"] != count or digest(movie) != report["sha256"]:
                raise ValueError("frame count or stream changed")
            with (root / "decode-proof.json").open("x") as f:
                json.dump(dict(verification=report, report=decoded), f)
        (root / "verification.json").write_text(json.dumps(report, indent=2))
        movie.rename(root / ("sample.mp4" if sample else "candidate.mp4"))
        print(json.dumps(report))
    else:
        raise ValueError(stage)


if __name__ == "__main__":
    main(*sys.argv[1:])
