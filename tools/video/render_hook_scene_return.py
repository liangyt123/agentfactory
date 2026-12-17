#!/usr/bin/env python3
"""Render a research-only opening plan inside run_reference_free."""
import argparse
from bisect import bisect_right
from fractions import Fraction
from functools import lru_cache
import json
from pathlib import Path
import subprocess

from PIL import Image, ImageDraw, ImageFont, ImageOps

from hook_scene_return import FPS, cues_from_receipt, make_plan, require, sha, strict_json, verified_illustrations

W, H = 576, 1024
FRAME_BYTES = W*H*3
FONT = "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"
FF = ["ffmpeg", "-nostdin", "-v", "error", "-xerror", "-threads", "2", "-filter_threads", "1"]


def clip_probe(path):
    p = subprocess.run(["ffprobe", "-v", "error", "-count_frames", "-show_entries",
                        "stream=codec_type,width,height,avg_frame_rate,nb_read_frames,duration",
                        "-of", "json", str(path)], check=True, capture_output=True, timeout=60)
    streams = json.loads(p.stdout)["streams"]
    video = [s for s in streams if s["codec_type"] == "video"]
    audio = [s for s in streams if s["codec_type"] == "audio"]
    require(len(video) == len(audio) == 1 and video[0]["width"] == W and video[0]["height"] == H
            and Fraction(video[0]["avg_frame_rate"]) == FPS,
            "this candidate requires one 576x1024/30fps portrait stream and one audio stream")
    length = int(video[0].get("nb_read_frames","0"))
    require(length >= 1, "no decoded video frames")
    return length, streams


def split_lines(draw, text, font, width):
    text = text.strip()
    lines, row = [], ""
    for c in text:
        if row and draw.textlength(row+c, font) > width and c not in "，。？！；、":
            lines.append(row)
            row = c
        else:
            row += c
    return lines+[row]


def captioner(cues):
    # Stable bottom band excludes the useful graphic and presenter aperture.
    # The transcript is carried verbatim, with layout-only line breaks.
    font = ImageFont.truetype(FONT, 29, index=2)
    overlays = []
    for c in cues:
        tmp = Image.new("RGBA", (W, 134))
        d = ImageDraw.Draw(tmp)
        lines = split_lines(d, c.text, font, W-83)
        require(len(lines) <= 3, "long caption will not fit the safe band")
        d.rounded_rectangle((21, 4, W-22, 130), radius=16, fill=(7, 16, 26, 224))
        y0 = 68 - (len(lines)-1)*18
        for i, row in enumerate(lines):
            d.text((W//2, y0+36*i), row, font=font, anchor="mm", fill="#fbfbf7",
                   stroke_width=1, stroke_fill="#182738")
        overlays.append(tmp)
    return overlays


@lru_cache(maxsize=8)
def round_mask(w, h):
    mask = Image.new("L", (w*2, h*2))
    ImageDraw.Draw(mask).ellipse((0,0,mask.width-1,mask.height-1), fill=255)
    return mask.resize((w,h), Image.Resampling.LANCZOS)


def avatar_overlay(out, host, state, elapsed):
    x, y, w, h = (round(n*s) for n, s in zip(state["xywh"], (W, H, W, H)))
    require(abs(w-h) <= 1 and 0 <= x < W-w and 0 <= y < H-h, "inset is not a safe circle")
    # A short ease-in changes only the live speaker layer, not the evidence
    # background or cue clock. No dependency on the opening template's pixels.
    duration = 7
    linear = min(1.0, (elapsed+1)/duration)
    ease = 1 - (1-linear)**3
    dx = round(min(round(W*.20), W-x-w-4)*(1-ease))
    mask = round_mask(w, h)
    stem = ImageOps.fit(host,(w,h),Image.Resampling.BICUBIC, centering=(.5,.46))
    draw = ImageDraw.Draw(out)
    draw.ellipse((x+dx-4,y-4,x+dx+w+3,y+h+3), fill="#8acebc", outline="#203947", width=1)
    out.paste(stem,(x+dx,y),mask)
    return (x,y,w,h)


def render(source, first, stop, plan, cues, asset_dir, output):
    if plan.get("asset"):
        with Image.open(asset_dir/plan["asset"]["filename"]) as im:
            require(im.size == (W,H), "asset must fit the portrait canvas; no unexplained crop")
            backdrop = im.convert("RGB")
    else:
        backdrop = None
    captions = captioner(cues)
    cue_starts = [c.start for c in cues]
    shot_starts = [s["start"] for s in plan["shots"]]
    duration = f"{(stop-first)/FPS:.9f}"
    start = f"{first/FPS:.9f}"
    dargs = FF+["-ss", start, "-i", str(source), "-an", "-frames:v", str(stop-first),
                "-threads:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    eargs = FF+["-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{W}x{H}", "-framerate", str(FPS), "-i", "pipe:0",
                "-ss", start, "-t", duration, "-i", str(source), "-t", duration,
                "-map", "0:v:0", "-map", "1:a:0", "-c:v", "libx264", "-threads:v", "3", "-preset", "veryfast",
                "-crf", "16", "-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "160k", "-ar", "48000",
                "-movflags", "+faststart", "-n", str(output)]
    scene_counts = {}
    bounds = None
    with subprocess.Popen(dargs, stdout=subprocess.PIPE) as dec, subprocess.Popen(eargs, stdin=subprocess.PIPE) as enc:
        try:
            for i in range(first,stop):
                raw = dec.stdout.read(FRAME_BYTES)
                require(len(raw) == FRAME_BYTES, "source decode ended before the selected interval")
                shot = plan["shots"][bisect_right(shot_starts,i)-1]
                mode = shot["op"]
                scene_counts[mode] = scene_counts.get(mode,0)+1
                host = Image.frombytes("RGB",(W,H),raw)
                if mode == "keep_host":
                    screen = host
                else:
                    require(backdrop is not None, "evidence mode without reviewed illustration")
                    screen = backdrop.copy()
                    if mode == "live_host_over_same_backdrop":
                        bounds = avatar_overlay(screen, host, shot["overlay"], i-shot["start"])
                c = bisect_right(cue_starts, i)-1
                if c >= 0 and i < cues[c].end:
                    screen.paste(captions[c],(0,H-138),captions[c])
                enc.stdin.write(screen.tobytes())
            enc.stdin.close()
            require(dec.wait(timeout=20) == 0 and enc.wait(timeout=20) == 0, "decoder or encoder failed")
        finally:
            for proc in (dec,enc):
                if proc.poll() is None:
                    proc.kill()
    count, streams = clip_probe(output)
    require(count == stop-first, "rendered frame count does not match scoped interval")
    return dict(frames=count, streams=streams, scene_frames=scene_counts, live_inset_native_xywh=bounds)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    for k in ("source","narration","assets","asset-dir","out-dir"):
        p.add_argument("--"+k, required=True, type=Path)
    p.add_argument("--from-frame", type=int, default=0)
    p.add_argument("--to-frame", type=int)
    p.add_argument("--deny-sha", action="append", default=[])
    a = p.parse_args()
    try:
        require(a.out_dir.is_dir(), "isolated output directory required")
        digest = sha(a.source)
        require(digest not in a.deny_sha, "source is denied")
        length, _ = clip_probe(a.source)
        stop = length if a.to_frame is None else a.to_frame
        require(0 <= a.from_frame < stop <= length, "invalid review window")
        cues = cues_from_receipt(strict_json(a.narration), digest, length)
        assets = verified_illustrations(strict_json(a.assets), a.asset_dir, {digest, *a.deny_sha})
        plan = make_plan(cues, digest, length, assets)
        video = a.out_dir/"opening.mp4"
        result = render(a.source,a.from_frame,stop,plan,cues,a.asset_dir,video)
        with (a.out_dir/"opening-receipt.json").open("x", encoding="utf-8") as f:
            json.dump(dict(schema="agentfactory.opening-research-render/v1", rendered_sha256=sha(video),
                           receipt_sha256=sha(a.narration), illustration_manifest_sha256=sha(a.assets),
                           frame_range=[a.from_frame,stop], plan=plan, **result), f, ensure_ascii=False, indent=2)
            f.write("\n")
    except (ValueError, OSError, subprocess.SubprocessError) as e:
        p.exit(1,f"opening research render refused: {e}\n")


if __name__ == "__main__":
    main()
