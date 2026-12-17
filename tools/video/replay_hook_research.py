"""Optional, same-topic-only opening and closing subtitle treatment.

No source template observations enter render. The first mechanism picks states
from clause anchors; the second only resegments verbatim approved display text.
"""
from bisect import bisect_right
import math
import re
import sqlite3

from PIL import Image, ImageDraw

from hook_scene_return import FPS, make_plan, cues_from_receipt, require, sha, strict_json, verified_illustrations
from render_hook_scene_return import avatar_overlay

BEATS = re.compile(r"(?P<prefix>.+?美债新高，)(?P<first>先问谁.{0,4}持有，)(?P<second>再问借钱.{0,10}[。？?])\Z")
PUNCT = re.compile(r"[^\w\u4e00-\u9fff]")


def cue_beats(cues, source_hash, raw, approved):
    default = lambda reason: dict(applied=False, reason=reason)
    if not approved:
        return default("corrected_display_required")
    if not isinstance(raw,dict) or raw.get("source_sha256") != source_hash:
        return default("word_track_not_bound_to_target")
    if (not isinstance(raw.get("segments"),list) or not cues
            or not isinstance(raw["segments"][-1] if raw["segments"] else None,dict)):
        return default("word_track_missing")
    cue, row = cues[-1], raw["segments"][-1]
    text = cue.get("display_text",cue["text"])
    m = BEATS.fullmatch(text)
    if not m:
        return default("no_exact_paired_closing_questions")
    if any(not isinstance(row.get(k),(int,float)) or not math.isfinite(row[k])
           or abs(row[k]-cue[k]) > 1/FPS for k in ("start","end")):
        return default("word_track_cue_disagrees")
    words = row.get("words")
    if not isinstance(words,list) or any(not isinstance(w,dict) or not isinstance(w.get("text"),str)
            or any(not isinstance(w.get(k),(int,float)) or not math.isfinite(w[k]) for k in
                   ("start","end","probability"))
            or not 0 <= w["probability"] <= 1 or not row["start"]-.04 <= w["start"] < w["end"] <= row["end"]+.04
            for w in words):
        return default("word_track_invalid")
    if any(x["start"] >= y["start"] or x["end"] > y["start"]+.034 for x,y in zip(words,words[1:])):
        return default("word_track_overlapping")
    clean = [PUNCT.sub("",w["text"]) for w in words]

    def onsets(markers):
        hits=[]
        for i,w in enumerate(words[:-1]):
            if clean[i]+"问" not in markers or clean[i+1] != "问":
                continue
            nxt=words[i+1]
            if w["probability"] >= .55 and nxt["probability"] >= .80 and nxt["start"]-w["end"] <= .07:
                hits.append(w["start"])
        return hits

    one, two = onsets({"先问","线问"}), onsets({"再问"})
    if len(one) != 1 or len(two) != 1:
        return default("spoken_question_markers_not_unique")
    bounds = [math.ceil(t*FPS-1e-8) for t in (cue["start"],one[0],two[0],cue["end"])]
    if any(b-a<d for a,b,d in zip(bounds,bounds[1:],(18,24,27))):
        return default("insufficient_word_anchored_reading_time")
    sections={k:dict(text=m[k],frames=bounds[i:i+2])
              for i,k in enumerate(("prefix","first","second"))}
    assert "".join(x["text"] for x in sections.values()) == text
    return dict(applied=True, cue=len(cues)-1, sections=sections, onset_seconds=[one[0],two[0]],
                basis="target ASR word anchors; no reference times")


def trial_style(path, db_sha, scope, beats):
    """Read the actual scoped SQLite row only when the target supports the intent."""
    common = dict(promotion_allowed=False)
    if not beats["applied"]:
        return dict(**common, accepted=False, reason="no_target_two_question_alignment")
    if path is None or not db_sha or not scope:
        return dict(**common, accepted=False, reason="no_explicit_trial_database_scope")
    try:
        mode, template, revision, topic = scope.split(":")
    except ValueError:
        return dict(**common, accepted=False, reason="invalid_trial_scope")
    # Style authorization must not be silently inferred from a similar look or a
    # different template. This intent comes from the target cue test above.
    request = dict(mode=mode, template_id=template, revision=revision, topic=topic,
                   inferred_intent="linked_questions", expected_db_sha=db_sha)
    from template_emphasis_trial import read_director
    try:
        approval = read_director(path,db_sha,mode,template,revision,topic,request["inferred_intent"])
    except (OSError, ValueError, sqlite3.Error) as exc:
        return dict(**common, accepted=False, reason="trial_style_not_authorized",
                    request=request, validation=type(exc).__name__)
    require(approval["promotion_allowed"] is False and approval["operation"]["keep_live_speaker"] is True
            and approval["operation"]["normal_caption_visibility"]=="suppress_while_active",
            "unexpected read-only trial director contract")
    return dict(**common, accepted=True, request=request, database_sha256=sha(path),
                director_receipt=approval)


def emphasis_plate(operation, text, font, w=576, h=1024):
    """Draw the two measured rail fills and the measured glyph color."""
    img=Image.new("RGBA",(w,h))
    d=ImageDraw.Draw(img)
    for rail in operation["rails"]:
        x,y,rw,rh=rail["box"]
        x0,y0,x1,y1=round(x*w),round(y*h),round((x+rw)*w),round((y+rh)*h)
        d.rectangle((x0,y0,x1-1,y1-1),fill=rail["composite_rgb"])
    face=font(38,"Bold")
    step=2
    while face.size>20 and d.textlength(text,font=face)>w-76:
        face=font(face.size-step,"Bold")
    require(d.textlength(text,font=face)<=w-76,"research caption cannot fit the measured safe area")
    # The hue comes from the measured glyph and the thin light outline keeps
    # it readable across the dark rail. The original footage is never sampled.
    d.text((w/2,round(operation["anchor_y"]*h)),text,font=face,anchor="mm",
           fill=operation["glyph_composite_rgb"],stroke_width=2,stroke_fill="#fff3e8")
    return img


class HookResearch:
    def __init__(self, *, voice, source_hash, source_frames, manifest, art_dir, words,
                 play_plan, documents, cues, approved, trial_db=None, trial_db_sha=None, trial_scope=None):
        self.plan = make_plan(cues_from_receipt(voice,source_hash,source_frames),
                              source_hash,source_frames,
                              verified_illustrations(strict_json(manifest),art_dir,{source_hash}))
        h = self.plan["shots"]
        self.starts = [s["start"] for s in h]
        self.art = None
        self.frame_counts = {}
        self.beat_frames = {}
        linked = words is not None and sha(words) == voice.get("raw_asr_sha256")
        self.beats = cue_beats(cues,source_hash,strict_json(words) if linked else None,approved)
        self.trial=trial_style(trial_db,trial_db_sha,trial_scope,self.beats)
        self.receipt = {"mode":"same_topic_research_only", "promotion_allowed":False,
                        "opening":self.plan, "caption_beats":self.beats,
                        "emphasis_trial":self.trial,
                        "visible_opening_frame_counts":self.frame_counts, "visible_caption_beats":self.beat_frames,
                        "illustrations_sha256":sha(manifest),
                        "target_word_receipt_sha256":sha(words) if words is not None else None}
        if self.plan.get("asset"):
            chart0=round(play_plan["enter"][0]*FPS) if "enter" in play_plan else source_frames
            doc0=min((x["changes"][0][0]*FPS for x in documents.receipt["groups"]),default=source_frames
                     ) if documents is not None else source_frames
            require(h[2]["end"] <= min(chart0,doc0),"research opening overlaps established evidence state")
            with Image.open(art_dir/self.plan["asset"]["filename"]) as f:
                require(f.size==(576,1024),"research artwork dimensions changed")
                self.art=f.convert("RGB")
        self.caption_cache={}

    @property
    def visible_frames(self):
        return sum(self.frame_counts.values())

    def picture(self, original, settled, i):
        if self.art is None:
            return settled
        shot=self.plan["shots"][bisect_right(self.starts,i)-1]
        stage=shot["op"]
        if stage=="keep_host":
            return settled
        self.frame_counts[stage]=self.frame_counts.get(stage,0)+1
        img=self.art.copy()
        if stage=="live_host_over_same_backdrop":
            avatar_overlay(img,original,shot["overlay"],i-shot["start"])
        return img

    def caption(self, *, i, cue_index, fallback, normal, font, normal_top):
        if not self.trial["accepted"] or cue_index!=self.beats["cue"]:
            return normal(fallback), normal_top
        for k,s in self.beats["sections"].items():
            if not s["frames"][0]<=i<s["frames"][1]:
                continue
            self.beat_frames[k]=self.beat_frames.get(k,0)+1
            if k=="prefix":
                return normal(s["text"]), normal_top
            if k not in self.caption_cache:
                op=self.trial["director_receipt"]["operation"]
                self.caption_cache[k]=emphasis_plate(op,s["text"],font)
            return self.caption_cache[k], 0
        return normal(fallback), normal_top
