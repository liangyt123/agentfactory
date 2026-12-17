#!/usr/bin/env python3
"""Research adapter: render a bounded, cue-grounded part/whole observation.
No template input, no scene plan, no model client and no production approval.
"""
import argparse
import json
import math
import re
import subprocess
from functools import lru_cache
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont, ImageColor
from replay_relation_contract import QUANTITY, bind, parse, read_recipe, require, sha

W, H, FPS = 576, 1024, 30
CAPTION_TOP = round(.863 * H)
CJK = "/usr/share/fonts/opentype/noto/NotoSansCJK-{}.ttc"
NUM = "/usr/share/fonts/truetype/dejavu/DejaVuSansCondensed-Bold.ttf"


def ease(t):
    t = min(max(t, 0), 1)
    return t*t*(3-2*t)


def mix(a, b, p):
    return tuple(round(x*(1-p)+y*p) for x, y in zip(a, b))


def luminance(c):
    def f(x):
        x = x / 255
        return x / 12.92 if x <= .04045 else ((x+.055) / 1.055)**2.4
    return sum(w*f(x) for w, x in zip((.2126, .7152, .0722), c))


def contrast(a, b):
    x, y = sorted((luminance(a), luminance(b)))
    return (y+.05)/(x+.05)


def legible(fg, bg, threshold):
    if contrast(fg, bg) >= threshold:
        return fg
    best = max(((255, 255, 255), (0, 0, 0)), key=lambda color: contrast(color, bg))
    return next(x for x in (mix(fg, best, n/20) for n in range(1, 21))
                if contrast(x, bg) >= threshold)


@lru_cache(maxsize=160)
def font(size, mode):
    if mode == "number":
        return ImageFont.truetype(NUM, size)
    return ImageFont.truetype(CJK.format(mode), size, index=2)


def label(draw, text, xy, size, color, width, mode="Bold", anchor="mm"):
    size = round(size)
    while size > 11:
        f = font(size, mode)
        if draw.textlength(text, font=f) <= width:
            draw.text(xy, text, font=f, fill=color, anchor=anchor)
            return
        size -= 1
    raise ValueError("label overflow: " + text)


@lru_cache(maxsize=16)
def caption(text):
    out = Image.new("RGBA", (W, 115))
    draw = ImageDraw.Draw(out)
    f = font(28, "Bold")
    width = lambda s: draw.textlength(s, font=f)
    lines = [text]
    if width(text) > W-50:
        # Do not split dates, decimal numbers or unit suffixes between lines.
        numbers = re.finditer(r"[零〇一二两三四五六七八九十百千万亿点0-9.年月日]+(?:美元|元|%)?", text)
        inside = {i for m in numbers for i in range(m.start()+1, m.end())}
        options = []
        for i in range(1, len(text)):
            if i in inside or text[i] in "。！？，、：；）" or text[i-1] == "（":
                continue
            a, b = text[:i], text[i:]
            if max(width(a), width(b)) <= W-50:
                options.append((abs(width(a)-width(b)) + (0 if a[-1] in "，、；：" else 180), a, b))
        require(options, "cannot fit caption")
        _, *lines = min(options)
    for j, line in enumerate(lines):
        draw.text((W/2, 57+(j-(len(lines)-1)/2)*39), line, font=f,
                  fill="white", stroke_fill="#091420", stroke_width=3, anchor="mm")
    return out


def bounded_box(box, progress=1):
    x, y, w, h = box
    width, height = max(1, round(W*w*progress)), max(1, round(H*h*progress))
    return round(W*(x+w/2)-width/2), round(H*(y+h/2)-height/2), width, height


def phase_plan(cues, values, a, pilot):
    k = values[0]["cue"]
    # Both scene seams are confined to actual voice-free gaps. The paper and
    # chart transforms that follow are internal to one scene, below captions.
    enter = cues[k-1]["end"], cues[k]["start"]
    leave = cues[k+2]["end"], cues[k+3]["start"]
    require(enter[1] >= enter[0] and leave[1] >= leave[0], "overlapping voice handles")
    t0 = max(enter[0], enter[1] - a["entry_sec"])
    t1 = min(leave[1], leave[0] + a["entry_sec"])
    # Learn relative motion, not absolute cue locations. Place the end of the
    # learned zoom before the final reveal when the new narrative runs faster.
    span = leave[0]-enter[1]
    speed = min(span/a["duration_sec"], (cues[k+2]["start"]-enter[1])/a["zoom_sec"], 1.5)
    require(.15 <= speed and 3 <= span <= 27, "unsupported pacing")
    anchors = [enter[1]+a[phase+"_sec"]*speed for phase in ("entry", "reveal", "zoom")]
    if pilot:
        start = max(enter[1], min(cues[k+2]["start"]-1.2, leave[0]-4))
        end = start+4
    else:
        # Two available prose handles establish the hand-off: the setup
        # and the source introduction. Never borrow time from another clip.
        start = cues[max(0, k-2)]["start"]
        end = cues[k+3]["end"]
    f0, f1 = math.floor(start*FPS), math.ceil(end*FPS)
    require(f0 >= 0 and 90 <= f1-f0 <= FPS*40, "invalid render duration")
    return dict(enter=[t0, enter[1]], leave=[leave[0], t1], phases=anchors,
                scale=speed, first=f0, stop=f1, foreground_onsets=[cues[i]["start"] for i in (k+1, k+2)])


def scoped_plan(cues, values, action, frames, pilot=False, full=False, review=None):
    """Plan against the entire source; only then intersect the evaluator window."""
    require(sum((pilot, full, review is not None)) <= 1, "select one playback scope")
    require(type(frames) is int and 1 <= frames <= FPS*1800, "unsupported source duration")
    require(values or not pilot, "no positive relation to pilot")
    plan = phase_plan(cues, values, action, pilot) if values else {"first": 0, "stop": frames}
    mode = "pilot" if pilot else "excerpt"
    if full or not values:
        plan.update(first=0, stop=frames)
        mode = "full"
    if review is not None:
        require(re.fullmatch(r"[0-9]{1,8}:[0-9]{1,8}", review), "expected source START:STOP")
        start, stop = map(int, review.split(":"))
        plan.update(first=start, stop=stop)
        mode = "review_window"
    require(0 <= plan["first"] < plan["stop"] <= frames, "playback outside source")
    return plan, mode


def decision_trace(cues, values, plan, rule):
    """Distinguish source decisions from actual visibility in an excerpt."""
    roles = {v["cue"]: ("whole" if n == 0 else "constituent") for n, v in enumerate(values)}
    rows = []
    for i, cue in enumerate(cues):
        a, b = math.ceil(cue["start"]*FPS), math.ceil(cue["end"]*FPS)
        x, y = max(a, plan["first"]), min(b, plan["stop"])
        if i in roles:
            reason = roles[i]
        elif QUANTITY.search(cue["text"]):
            reason = "amount_outside_a_supported_partition"
        else:
            reason = "no_applicable_evidence_action"
        rows.append(dict(cue=i, source_frames=[a, b],
                         rendered_frames=[x-plan["first"], y-plan["first"]] if y>x else None,
                         op=rule if i in roles else "keep_host", reason=reason))
    return rows


class Scene:
    """One persistent quantitative object. The numerical encoding is a domain
    hypothesis; the SQLite row controls geometry, rhythm and palette only."""
    def __init__(self, a, plan, values, facts):
        self.a, self.plan, self.values, self.facts = a, plan, values, facts
        palette = {k: ImageColor.getrgb(a[k]) for k in ("dark", "paper", "background", "foreground", "accent")}
        bg = palette["background"]
        palette["foreground"] = legible(palette["foreground"], bg, 4.5)
        palette["accent"] = legible(palette["accent"], bg, 3.4)
        self.palette = palette
        self.cache = {}
        self.measures = []
        self.applied_frames = 0
        self.documents = None

    def graph(self, w, h, u, v):
        key = (w, h, round(u, 4), round(v, 4))
        if key in self.cache:
            return self.cache[key]
        bg, fg, primary = [self.palette[k] for k in ("background", "foreground", "accent")]
        ink = legible(mix(bg, fg, .76), bg, 4.5)
        grid = mix(bg, fg, .20)
        panel = Image.new("RGB", (w, h), bg)
        d = ImageDraw.Draw(panel)
        x = max(9, round(.067*w))
        unit = self.facts["unit"]
        total, left, right = self.values
        col = w/2
        # An unchanged axis, one parent quantity, and two absolute extents.
        # The values are never inferred by subtracting rounded numbers.
        label(d, total["label"], (x, .066*h), min(.06*w, .065*h), fg, .56*w, anchor="lm")
        label(d, self.facts["as_of"].replace("-", "."), (w-x, .07*h),
              .036*w, ink, .34*w, "number", "rm")
        d.line((x, .115*h, w-x, .115*h), fill=grid, width=1)
        label(d, "约", (x, .226*h), .045*w, ink, .06*w, anchor="lm")
        label(d, total["spoken"], (x+.064*w, .209*h), min(.165*w, .148*h),
              primary, .54*w, "number", "lm")
        label(d, unit, (w-x, .227*h), .046*w, fg, .255*w, anchor="rm")
        # A full-width, fixed, part-to-whole strip. After both mentions its
        # two widths add to the exact total, even with rounded speech.
        full = w-2*x
        split = round(left["ratio"]*full)
        y = round(.304*h)
        thickness = max(9, round(.038*h))
        d.rectangle((x, y, w-x-1, y+thickness-1), fill=mix(bg, primary, .3))
        if u > 0:
            d.rectangle((x, y, x+split-1, y+thickness-1), fill=mix(mix(bg, primary, .3), primary, u))
        if v > 0:
            d.rectangle((x+split, y, w-x-1, y+thickness-1), fill=mix(mix(bg, primary, .3), fg, v))
        # Keep a common baseline. Initially this is a single whole, then it
        # divides into two bars as the first and second constituents are spoken.
        base, ceiling = round(h*.80), round(h*.432)
        height = base-ceiling
        for tick in (0, .25, .5, .75, 1):
            yf = base-round(height*tick)
            d.line((x, yf, w-x, yf), fill=grid, width=1)
        parent = 1-ease(u/.35)
        if parent > 0:
            color = mix(bg, primary, parent*.87)
            d.rectangle((x, ceiling, w-x-1, base-1), fill=color)
            label(d, "100%", (col, (base+ceiling)/2), .113*w, bg, full*.93, "number")
            label(d, "总额", (col, .854*h), .052*w, mix(bg, fg, parent), full)
        column = round(.31*w)
        for i, (item, amount, color) in enumerate(((left, max(0., (u-.35)/.65), primary), (right, v, fg))):
            if amount <= 0:
                continue
            cx = round(w*(.275+.45*i))
            top = base - round(height*item["ratio"]*amount)
            bar = mix(bg, color, amount)
            if top < base:
                d.rectangle((cx-column//2, top, cx-column//2+column-1, base-1), fill=bar)
            text = mix(bg, fg, amount)
            ty = top-h*.055
            # An axis or a fading parent value must never cross a number.
            d.rectangle((cx-.195*w, ty-.047*h, cx+.195*w, ty+.047*h), fill=bg)
            label(d, item["spoken"], (cx, ty), min(w*.093, .077*h), text, .38*w, "number")
            share = f'{item["ratio"]:.1%}'
            if amount >= .94:
                label(d, share, (cx, (base+top)/2), min(.05*w, (base-top)*.62), bg,
                      column*.95, "number")
            label(d, item["label"], (cx, .85*h), .05*w, text, .42*w)
        d.line((x, .9*h, w-x, .9*h), fill=grid)
        source = self.facts["publisher"] + " · " + self.facts["dataset"]
        label(d, source, (x, .946*h), .031*w, ink, full, "Regular", "lm")
        if len(self.cache) >= 4:
            self.cache.pop(next(iter(self.cache)))
        self.cache[key] = panel
        return panel

    def frame(self, host, t):
        if self.documents is not None:
            document = self.documents.frame(host, t)
            if document is not None:
                return document.copy()  # Captions must never modify a cached plate.
        if not self.values:
            return host
        plan = self.plan
        a, b = plan["enter"]
        c, d = plan["leave"]
        if t < a or t >= d:
            return host
        self.applied_frames += 1
        paper_at, panel_at, zoom_at = plan["phases"]
        p = ease((t-b)/(paper_at-b))
        r = ease((t-paper_at)/(panel_at-paper_at))
        # Keep the chart still before the emphasis push; duration measured
        # in the learned row, not a fixed target-frame index.
        z = ease((t-panel_at)/(zoom_at-panel_at)*2-1)
        img = Image.new("RGB", (W, H), self.palette["dark"])
        if p > 0 and z < 1:
            rect = bounded_box(self.a["paper_box"], .68+.32*p)
            x, y, w, h = rect
            ImageDraw.Draw(img).rectangle((x, y, x+w-1, min(y+h-1, CAPTION_TOP-5)),
                fill=mix(self.palette["dark"], self.palette["paper"], p*(1-z)))
        if r > 0:
            box = [x+(y-x)*z for x, y in zip(self.a["box"], self.a["zoom_box"])]
            x, y, w, h = bounded_box(box)
            # A legible safe area is kept out of the single subtitle track.
            chart_h = min(h, round(H*.835)-y)
            require(w >= 256 and chart_h >= 330, "learned geometry clips caption region")
            delay = min(.62, panel_at-paper_at)
            u, v = [ease((t-onset)/delay) for onset in plan["foreground_onsets"]]
            graph = self.graph(w, chart_h, u, v)
            layer = Image.new("RGB", (w, h), self.palette["background"])
            layer.paste(graph, (0, 0))
            if r < 1:
                layer = Image.blend(img.crop((x, y, x+w, y+h)), layer, r)
            img.paste(layer, (x, y))
            if v == 1 and z == 1 and not self.measures:
                self.measures.append(dict(time_sec=t, panel=[x, y, w, h], chart_h=chart_h,
                    strip_px=[x+round(.067*w), y+round(.304*chart_h),
                              w-2*round(.067*w), round(.038*chart_h)],
                    bar_baseline_y=y+round(.8*chart_h), bar_x=[x+round(.275*w), x+round(.725*w)]))
        if t < b:
            return Image.blend(host, img, ease((t-a)/(b-a)))
        if t > c:
            return Image.blend(img, host, ease((t-c)/(d-c)))
        return img


def probe(path):
    return parse(subprocess.check_output(["ffprobe", "-v", "error", "-show_entries",
          "stream=codec_type,width,height,avg_frame_rate,start_time,duration,sample_rate,nb_frames",
          "-of", "json", str(path)], timeout=20))["streams"]


def render(src, dest, scene, plan, cues, research=None, containment=None):
    first, stop = plan["first"], plan["stop"]
    start, duration = f"{first/FPS:.9f}", f"{(stop-first)/FPS:.9f}"
    common = ["ffmpeg", "-nostdin", "-v", "error", "-threads", "2", "-filter_threads", "1"]
    decode = common + ["-ss", start, "-i", str(src), "-map", "0:v:0", "-an", "-frames:v",
        str(stop-first), "-threads:v", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1"]
    encode = common + ["-f", "rawvideo", "-pix_fmt", "rgb24", "-s", f"{W}x{H}",
        "-framerate", str(FPS), "-i", "pipe:0", "-ss", start, "-t", duration, "-i", str(src),
        "-map", "0:v:0", "-map", "1:a:0", "-t", duration, "-pix_fmt", "yuv420p",
        "-c:v", "libx264", "-threads:v", "3", "-preset", "veryfast", "-crf", "16", "-c:a", "aac",
        "-b:a", "160k", "-ar", "48000", "-movflags", "+faststart", "-n", str(dest)]
    with subprocess.Popen(decode, stdout=subprocess.PIPE) as dec, \
         subprocess.Popen(encode, stdin=subprocess.PIPE) as enc:
        try:
            for frame in range(first, stop):
                t = frame/FPS
                pixels = dec.stdout.read(W*H*3)
                require(len(pixels) == W*H*3, "short host decode")
                host = Image.frombytes("RGB", (W,H), pixels)
                output = containment.frame(host,t) if containment is not None else None
                if output is None:
                    output = scene.frame(host, t)
                if research is not None:
                    output = research.picture(host,output,frame)
                for index,cue in enumerate(cues):
                    if cue["start"] <= t < cue["end"]:
                        fallback=cue.get("display_text",cue["text"])
                        sub, top = (research.caption(i=frame,cue_index=index,fallback=fallback,normal=caption,
                                                     font=font,normal_top=CAPTION_TOP)
                                    if research is not None else (caption(fallback),CAPTION_TOP))
                        output.paste(sub, (0, top), sub)
                        break
                enc.stdin.write(output.tobytes())
            enc.stdin.close()
            require(not dec.wait(timeout=30) and not enc.wait(timeout=30), "ffmpeg error")
        finally:
            for proc in (enc, dec):
                if proc.poll() is None:
                    proc.kill()
    streams = probe(dest)
    require(len(streams) == 2 and int(streams[0]["nb_frames"]) == stop-first
            and streams[1]["codec_type"] == "audio"
            and abs(float(streams[1]["duration"])-float(duration)) <= 1/FPS, "bad output streams")
    return streams


def main():
    p = argparse.ArgumentParser(description=__doc__)
    names = ("source", "narration", "facts", "evidence", "db")
    for name in names+("out",):
        p.add_argument("--"+name, required=True, type=Path)
    p.add_argument("--id", required=True)
    p.add_argument("--allow-unverified-caption-preview",action="store_true")
    p.add_argument("--index", type=Path)
    p.add_argument("--documents", type=Path)
    p.add_argument("--research-opening-assets", type=Path)
    p.add_argument("--research-opening-dir", type=Path)
    p.add_argument("--research-target-words", type=Path)
    p.add_argument("--research-containment", action="store_true",
                   help="scope to this same-topic study; retain the existing chart for one nonquantitative drill-down")
    p.add_argument("--research-emphasis-db", type=Path)
    p.add_argument("--research-emphasis-db-sha")
    p.add_argument("--research-emphasis-scope",help="MODE:TEMPLATE:REVISION:TOPIC; research only")
    p.add_argument("--research-handoff-checklist",type=Path,
                   help="opt-in plan review; pass only a previously frozen target checklist")
    p.add_argument("--research-handoff-checklist-sha")
    p.add_argument("--research-handoff-asset",action="append",type=Path,default=[])
    p.add_argument("--research-handoff-plan-only",action="store_true")
    scope = p.add_mutually_exclusive_group()
    scope.add_argument("--pilot", action="store_true")
    scope.add_argument("--full", action="store_true")
    scope.add_argument("--review-frames", help="evaluator crop only, source START:STOP")
    args = p.parse_args()
    research = None
    require((args.research_handoff_checklist is None)==(args.research_handoff_checklist_sha is None)
            and (args.research_handoff_checklist is not None or
                 not (args.research_handoff_asset or args.research_handoff_plan_only)),
            "an opt-in handoff preflight requires its checklist SHA and explicit asset pins")
    require((args.research_opening_assets is None)==(args.research_opening_dir is None)
            and (args.research_opening_assets is not None or
                 not any((args.research_emphasis_db,args.research_emphasis_db_sha,args.research_emphasis_scope))),
            "opening and emphasis preview require an artwork directory and reviewed manifest")
    require(args.research_target_words is None or args.research_opening_assets is not None
            or args.research_containment,"target words require an explicit research operator")
    require(not args.research_containment or
            (args.research_target_words is not None and args.index is not None
             and (args.full or args.review_frames is not None)),
            "containment research requires bound target words, verified documents, and full or review-window playback")
    require(args.research_opening_assets is None or args.full,
            "research combinations are full source previews, not a tool for changing locked crops")
    args.out.mkdir(exist_ok=True, parents=True)
    require(not any(args.out.iterdir()), "output directory must be empty")
    hashes = {k:sha(getattr(args, k)) for k in names}
    payload, digest = read_recipe(args.db, args.id)
    streams = probe(args.source)
    require(len(streams) == 2 and streams[0]["width"] == W and streams[0]["height"] == H
            and streams[0]["avg_frame_rate"] == f"{FPS}/1" and streams[1]["codec_type"] == "audio"
            and all(float(x["start_time"]) == 0 for x in streams), "requires 576x1024 CFR30 with audio")
    voice, facts, evidence = [parse(path.read_bytes()) for path in (args.narration, args.facts, args.evidence)]
    from caption_quality import DUAL_ASR, assessment, contextual_terms, preview_allowed
    preview_allowed(voice,args.allow_unverified_caption_preview)
    cues, values = bind(voice, facts, evidence, hashes, min(float(x["duration"]) for x in streams))
    action = payload["action"]
    frames = int(streams[0]["nb_frames"])
    require(abs(frames/FPS-float(streams[0]["duration"])) <= 1/FPS, "inconsistent frame count")
    plan, mode = scoped_plan(cues, values, action, frames, args.pilot, args.full, args.review_frames)
    decisions = decision_trace(cues, values, plan, args.id)
    # Preflight every caption that can be rendered before encoding any frames.
    for cue, row in zip(cues, decisions):
        if row["rendered_frames"]:
            caption(cue["text"])
    scene = Scene(action, plan, values, facts)
    require((args.index is None) == (args.documents is None), "index and sources must be supplied together")
    if facts["schema"] == "relation-document-scope/v1":
        require(args.index is not None, "document source request requires a verified catalog")
    if args.index is not None:
        from replay_relation_documents import Documents
        dates = [k for k,v in evidence["meta"]["dataTypes"].items() if v == "DATE"]
        require(len(dates) == 1 and len(evidence["data"]) == 1, "no definite evidence date")
        try:
            scene.documents = Documents(args.index, args.documents, args.db, cues, plan,
                                        payload["evidence"].get("source_sha256"), evidence["data"][0][dates[0]])
        except (ValueError, OSError, KeyError, subprocess.SubprocessError) as exc:
            if args.research_handoff_checklist is None:
                raise
            from plan_scene_handoffs import failed
            failed(args.out,"document_plan_input_unbound",str(exc),
                   freeze_digest=args.research_handoff_checklist_sha)
            return 2
        scene.documents.annotate(decisions)
        for group in scene.documents.receipt["groups"]:
            for m in group["members"]:
                if m.get("match_mode")!="dual_audio_phonetic":continue
                from cue_phonetics import verified_caption_term
                cue=cues[m["cue"]]
                corrected=cue["text"]
                for term in sorted({t for group in m["matched_terms"] for t in group},key=lambda t:(-len(t),t)):
                    corrected=verified_caption_term(corrected,term,cue["asr_readings"])
                if corrected!=cue["text"]:
                    caption(corrected)  # same layout checks as raw subtitles
                    cue["display_text"]=corrected
                    cue["caption_status"]="catalog_terms_normalized_otherwise_unverified"
    if voice.get("schema") == "agentfactory.dual-asr-observed-narration/v1":
        from cue_phonetics import verified_caption_term
        for value in values[1:]:
            cue=cues[value["cue"]]
            label=value["label"]
            if len(label)<4 or not label.endswith("持有"):continue
            original=cue.get("display_text",cue["text"])
            corrected=verified_caption_term(original,"由"+label,cue["asr_readings"])
            if corrected!=original:
                caption(corrected)
                cue["display_text"]=corrected
                cue["caption_status"]="publisher_terms_normalized_otherwise_unverified"
    if voice.get("schema")==DUAL_ASR:
        contextual_terms(cues)
        for cue in cues:
            if cue.get("display_text"):caption(cue["display_text"])
    caption_assessment=assessment(voice,cues)
    if args.research_opening_assets is not None:
        from replay_hook_research import HookResearch
        research=HookResearch(voice=voice, source_hash=hashes["source"], source_frames=frames,
                              manifest=args.research_opening_assets, art_dir=args.research_opening_dir,
                              words=args.research_target_words, play_plan=plan,
                              documents=scene.documents, cues=cues, approved=True,
                              trial_db=args.research_emphasis_db,trial_db_sha=args.research_emphasis_db_sha,
                              trial_scope=args.research_emphasis_scope)
    containment = None
    if args.research_containment:
        from replay_relation_containment import ContainmentReplay
        containment = ContainmentReplay(scene,cues,voice,hashes["source"],
                                        args.research_target_words,args.documents)
    planned_handoff=None
    if args.research_handoff_checklist is not None:
        from plan_scene_handoffs import failed, prepare, select_transition
        try:
            director_choice=select_transition(args.research_handoff_checklist,args.research_handoff_checklist_sha,
                                              containment)
        except (ValueError,KeyError,TypeError,OSError) as exc:
            failed(args.out,"director_handoff_choice_unbound",str(exc),freeze_digest=args.research_handoff_checklist_sha)
            return 2
        planned_handoff, review=prepare(out=args.out,checklist=args.research_handoff_checklist,
                expected=args.research_handoff_checklist_sha,source_hashes=hashes,
                source_paths={k:getattr(args,k) for k in names},voice=voice,cues=cues,
                scene=scene,research=research,containment=containment,source_frames=frames,
                asset_paths=args.research_handoff_asset,canvas=(W,H),safe_top=CAPTION_TOP,director_choice=director_choice)
        if review["status"]!="allow_research_render":
            print(json.dumps(review,ensure_ascii=False))
            return 2
        if args.research_handoff_plan_only:
            print(json.dumps(review,ensure_ascii=False))
            return 0
    result = args.out/"relation.mp4"
    output = render(args.source, result, scene, plan, cues, research, containment)
    require(all(sha(getattr(args,k)) == h for k,h in hashes.items()), "input changed")
    if values and mode != "review_window":
        require(scene.measures, "never showed both values after zoom")
    if not values:
        require(scene.applied_frames == 0, "unexpected evidence takeover")
    docs = scene.documents
    document_count = docs.count if docs is not None else 0
    hook_count = research.visible_frames if research is not None else 0
    containment_receipt = containment.receipt() if containment is not None else None
    containment_count = containment_receipt["rendered_frames"] if containment_receipt is not None else 0
    fixture = payload["evidence"].get("synthetic_fixture") is True
    receipt = dict(schema="relation-trial/v1", mode=mode,
        decisions=decisions, candidate_applications=int(bool(values)),
        visible_action_frames=scene.applied_frames,
        visible_document_frames=document_count,
        documents=docs.receipt if docs is not None else None,
        keep_host_frames=plan["stop"]-plan["first"]-scene.applied_frames-document_count-hook_count-containment_count,
        promotion_allowed=False, acceptance="not_evaluated", caption_quality=caption_assessment,
        sources=hashes, streams=streams,
        recipe_id=args.id, recipe_sha256=digest, recipe_status=payload["status"],
        rule_origin="synthetic_fixture" if fixture else "candidate_only", condition=payload["condition"],
        action=action, effective_palette=scene.palette, caption_safe_top=CAPTION_TOP,
        measurements=scene.measures, plan=plan,
        values=values, captions=[x for x in cues if x["end"] > plan["first"]/FPS and
            x["start"] < plan["stop"]/FPS], output=output, output_sha256=sha(result),
        limitations=["Typed semantic facts and source inputs are separate from learned visual parameters.",
            "Drawing primitive and numeric grounding are adapter choices, not discoveries.",
            "Synthetic narration only. No original speaker, style or generalization claim."])
    if containment_receipt is not None:
        receipt["containment_research"]=containment_receipt
        receipt["visible_containment_frames"]=containment_count
    if research is not None:
        receipt.update(research_combination=research.receipt,visible_opening_frames=hook_count)
    if planned_handoff is not None:
        expected_counts=planned_handoff["planned_output_lane_counts"]
        require(all(receipt.get(k,0)==v for k,v in expected_counts.items()),
                "verified execution counts diverged from planned handoff")
        receipt["director_preflight"]={"kind":"verified_execution_binding",
                "planned_envelope_sha256":sha(args.out/"director-plan.json"),
                "director_checklist_sha256":args.research_handoff_checklist_sha,
                "preflight_sha256":sha(args.out/"director-preflight.json"),
                "planned_counts_match_execution":True,"promotion_allowed":False}
    (args.out/"relation.json").write_text(json.dumps(receipt, ensure_ascii=False, indent=2)+"\n")
    print(json.dumps(dict(render_mode=receipt["mode"], recipe_sha256=digest,
        output_sha256=receipt["output_sha256"], source_frames=[plan["first"], plan["stop"]],
        visible_chart_frames=scene.applied_frames, visible_document_frames=document_count,
        visible_evidence_frames=scene.applied_frames+document_count+containment_count,
        keep_host_frames=receipt["keep_host_frames"])))


if __name__ == "__main__":
    raise SystemExit(main())
