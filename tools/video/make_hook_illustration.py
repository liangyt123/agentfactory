#!/usr/bin/env python3
"""Original procedural editorial illustration; no media, data or remote inputs."""
import argparse
import hashlib
import json
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

W, H = 576, 1024
FONT = "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"
BOLD = "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc"


def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def canvas():
    img = Image.new("RGB", (W, H))
    base = ImageDraw.Draw(img)
    for y in range(H):
        p = y / H
        base.line(((0, y), (W, y)), fill=(round(14+9*p), round(29+22*p), round(45+24*p)))
    overlay = Image.new("RGBA", (W, H))
    draw = ImageDraw.Draw(overlay)
    teal, ivory, soft = "#76dbc2", "#f2f0de", "#b6cbd2"
    # Invented blueprint: asymmetric console grid, dotted holder links and
    # document objects. There is deliberately no graph axis, figure or scale.
    for x in range(24, W-12, 24):
        draw.line((x, 248, x, 850), fill=(142, 204, 206, 21), width=1)
    for y in range(254, 862, 22):
        draw.line((22, y, W-24, y), fill=(142, 204, 206, 20), width=1)
    for k in (210, 174, 131):
        draw.arc((-20+k//2, 240+k//2, W+20-k//2, 913-k//2),
                 start=220, end=327, fill=(118, 219, 194, 48), width=2)
    draw.rounded_rectangle((29, 29, 546, 875), radius=23, outline=(126, 210, 204, 78), width=1)

    def txt(x, y, item, size, color=ivory, bold=False, anchor="lm"):
        font = ImageFont.truetype(BOLD if bold else FONT, size, index=2)
        draw.text((x, y), item, fill=color, anchor=anchor, font=font)

    draw.rounded_rectangle((52, 60, 202, 95), radius=16, fill="#205b5a")
    txt(127, 77, "主题示意 · 非数据", 15, anchor="mm")
    txt(52, 148, "债务风险怎么看？", 46, bold=True)
    txt(54, 209, "国债 · 持有人 · 风险", 22, soft)
    draw.line((55, 240, 521, 240), fill=(128, 209, 202, 120), width=2)
    # Distinct right-hand inquiry accent remains visible when the presenter
    # fills the centre. Empty question, not a directional/quantitative signal.
    draw.ellipse((444, 289, 517, 362), fill="#233b4a", outline="#bc803f", width=2)
    txt(480, 325, "?", 41, "#edbd7c", bold=True, anchor="mm")
    # Horizontal anatomy: a stack of generic certificates and three neutral
    # person glyphs linked to them. Different icon shapes encode no proportions.
    for dx, dy, fc, ec in ((33, -18, "#264952", "#408385"), (18, -7, "#3b6568", "#66b8ad"),
                           (0, 0, "#d5ebd6", "#74d2b3")):
        x, y = 59 + dx, 597 + dy
        draw.rounded_rectangle((x, y, x+190, y+114), radius=15, fill=fc, outline=ec, width=2)
    txt(82, 624, "国债", 25, "#1b3b49", bold=True)
    for y in (656, 671, 686):
        draw.line((83, y, 183 if y < 686 else 147, y), fill="#537978", width=3)
    for (x, y) in ((341, 575), (414, 644), (482, 714)):
        draw.line(((251, 655), (279, 655), (x, y)), fill=(130, 222, 197, 149), width=2)
        draw.ellipse((x-26, y-26, x+26, y+26), fill="#23605e", outline=teal, width=1)
        draw.ellipse((x-8, y-12, x+8, y+4), fill="#e1ead9")
        draw.rounded_rectangle((x-14, y+5, x+14, y+16), radius=5, fill="#e1ead9")
    txt(348, 768, "持有人", 21, soft)
    draw.line((54, 815, 520, 815), fill=(133, 207, 209, 110), width=1)
    txt(54, 845, "原创程序插图 · 仅作背景", 16, soft)
    img = Image.alpha_composite(img.convert("RGBA"), overlay).convert("RGB")
    return img


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--out", type=Path, required=True)
    p.add_argument("--manifest", type=Path, required=True)
    args = p.parse_args()
    if args.out.exists() or args.manifest.exists() or args.out.suffix != ".png":
        p.error("use fresh PNG and manifest output paths")
    art = canvas()
    art.save(args.out, format="PNG", optimize=True)
    o = dict(schema="agentfactory.reviewed-hook-illustrations/v1", illustrations=[{
        "id": "original-bond-and-holder-diagram", "sha256": digest(args.out), "filename": args.out.name,
        "source_url": "local-procedural:sha256:"+digest(Path(__file__)),
        "license": "owned-original", "attribution": "AgentFactory 原创程序插图（无第三方素材、无数字；示意非数据）",
        "topic": "sovereign_debt_risk", "review": "approved", "role": "non_evidentiary_illustration",
    }])
    with args.manifest.open("x", encoding="utf-8") as f:
        json.dump(o, f, ensure_ascii=False, indent=2)
        f.write("\n")


if __name__ == "__main__":
    main()
