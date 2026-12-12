"""Read-only MP4 observations; a companion to REA, not an upstream REA tool."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

import numpy as np
from PIL import Image, ImageDraw

INPUT = Path('/input')
WORK = Path('/work')
WIDTH, HEIGHT = 320, 568


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(path):
    with path.open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def observe(path: str, start: int = 0, end: int = 60, step: int = 5,
            *, input_root=INPUT, work_root=WORK):
    """Measure selected decoded frames, using zero-based decoder frame indexes."""
    root = input_root.resolve(strict=True)
    p = Path(path)
    require(p.is_absolute() and p.is_relative_to(root), 'absolute input path required')
    require(p == p.resolve(strict=True) and p.is_file() and p.suffix.lower() in ('.mp4', '.mov'),
            'only regular MP4/MOV inputs, without symlinks')
    require(0 < p.stat().st_size <= 2 << 30, 'unsupported source size')
    require(all(type(x) is int for x in (start, end, step)) and
            0 <= start < end <= 54000 and end-start <= 300 and 1 <= step <= 30,
            'invalid bounded frame interval')
    indices = list(range(start, end, step))
    require(len(indices) <= 120, 'sample budget exceeded')
    source_hash = sha(p)
    cmd = ['ffmpeg', '-v', 'error', '-xerror', '-nostdin', '-threads', '2',
           '-protocol_whitelist', 'file,pipe', '-f', 'mov', '-i', str(p),
           '-map', '0:v:0', '-an', '-sn', '-dn', '-filter_threads', '1', '-vf',
           f"select='between(n,{start},{end-1})*not(mod(n-{start},{step}))',"
           f'scale={WIDTH}:{HEIGHT}:force_original_aspect_ratio=decrease,'
           f'pad={WIDTH}:{HEIGHT}:(ow-iw)/2:(oh-ih)/2',
           '-frames:v', str(len(indices)), '-fps_mode', 'passthrough',
           '-pix_fmt', 'rgb24', '-f', 'rawvideo', '-']
    raw = subprocess.run(cmd, capture_output=True, check=True, timeout=90).stdout
    require(len(raw) == len(indices)*WIDTH*HEIGHT*3, 'incomplete decoded coverage')
    require(sha(p) == source_hash, 'source changed during observation')
    frames = np.frombuffer(raw, dtype=np.uint8).reshape((-1, HEIGHT, WIDTH, 3))
    out = Path(tempfile.mkdtemp(prefix='media-observation-', dir=work_root.resolve(strict=True)))
    samples, previous = [], None
    for index, frame in zip(indices, frames):
        lum = frame.astype(np.float32) @ np.array([.2126, .7152, .0722], dtype=np.float32)
        preview = out / f'frame-{index:06d}.png'
        Image.fromarray(frame).save(preview)
        samples.append(dict(frame=index, decoded_rgb_sha256=hashlib.sha256(frame.tobytes()).hexdigest(),
                            preview=str(preview), preview_sha256=sha(preview),
                            mean_luminance=round(float(lum.mean()), 4),
                            mean_absolute_luma_difference=None if previous is None else
                            round(float(np.abs(lum-previous).mean()), 4)))
        previous = lum
    # Make a small visual evidence index without pretending to recover layers.
    cols = min(4, len(samples))
    tw, th = 160, 284
    sheet = Image.new('RGB', (cols*tw, ((len(samples)+cols-1)//cols)*(th+20)), (16, 16, 16))
    draw = ImageDraw.Draw(sheet)
    for i, (sample, frame) in enumerate(zip(samples, frames)):
        x, y = i % cols*tw, i//cols*(th+20)
        sheet.paste(Image.fromarray(frame).resize((tw, th)), (x, y))
        draw.text((x+5, y+th+2), str(sample['frame']), fill='white')
    contact = out/'contact.jpg'
    sheet.save(contact, quality=88)
    evidence = dict(schema='agentfactory.media-observation/v1', source_sha256=source_hash,
                    source_size=p.stat().st_size, tool_sha256=sha(Path(__file__)),
                    frame_interval=[start, end], step=step, preview_size=[WIDTH, HEIGHT],
                    coverage='complete_requested_sample_only', samples=samples,
                    contact_sheet=str(contact), contact_sha256=sha(contact),
                    limitations=['Decoded frame indexes, not exact presentation timestamps.',
                                 'Preview-derived measurements; no recovered editing project or causal motion inference.',
                                 'No audio analysis or semantic/visual quality acceptance.'], promotion_allowed=False)
    record = out/'evidence.json'
    record.write_text(json.dumps(evidence, indent=2, allow_nan=False)+'\n')
    return dict(evidence=str(record), evidence_sha256=sha(record), **evidence)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--stdio', action='store_true')
    parser.add_argument('--input-root', type=Path, default=INPUT)
    parser.add_argument('--work-root', type=Path, default=WORK)
    args = parser.parse_args()
    require(args.stdio, 'use --stdio inside the research image')
    from mcp.server.fastmcp import FastMCP
    server = FastMCP('agentfactory-media')

    @server.tool()
    def inspect_video(path: str, start: int = 0, end: int = 60, step: int = 5) -> dict:
        """Observe authorized MP4/MOV under /input, with bounded decoded frame evidence in /work."""
        return observe(path, start, end, step, input_root=args.input_root, work_root=args.work_root)

    server.run(transport='stdio')


if __name__ == '__main__':
    main()
