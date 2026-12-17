#!/usr/bin/env python3
"""Same-topic drill-down within an existing grounded Treasury comparison.

A fixed policy for this research trial, not a learned/published semantic rule.
Only a relation is illustrated; bar areas remain those of the dated data.
"""
import math
from pathlib import Path
import re
import subprocess
from collections import Counter

from PIL import Image, ImageDraw
from replay_relation_contract import interval, parse, require, sha

SCHEMA = "agentfactory.treasury-containment-trial/v1"
FPS = 30
MSPD = "ebc53c2ff096a427ff29d12423344835577ff9f964a6039747d5c539846a1204"
TIC = "823847d64ba5ed06749ea3044208a8e76361b3610f579b2e1e9a4380deaec1d2"
MSPD_URL = "https://fiscaldata.treasury.gov/static-data/published-reports/mspd-entire/MonthlyStatementPublicDebt_Entire_202609.pdf#page=23"
TIC_URL = "https://ticdata.treasury.gov/resource-center/data-chart-center/tic/Documents/slt_table5.html"
NEGATED_SPLIT = re.compile(r"(?:先看清楚)?(?:这)?不是(?:按)?国内(?:和|与|外)?国外?(?:各占多少|拆分|来分类)")
POSITIVE_SUBSET = re.compile(r"外国投资者(?:持有)?(?:的)?(?:只是|属于)公众持有的?一部分")
HISTORICAL_FIELDS = ("tot_pub_debt_out_amt", "debt_held_public_amt", "intragov_hold_amt")
BRIDGE = re.compile(r"(?:真想回答)?谁在增持(?:得|要)用同口径的数据看变化")


def normalized(text):
    return "".join(x for x in text if x.isalnum())


def words_at(track, cue, index, phrases):
    row = track["segments"][index]
    require(all(interval(row[k], 0, 1800) and abs(row[k]-cue[k]) < 1/FPS
                for k in ("start","end")), "target word clock disagrees with corrected cue")
    words = row["words"]
    require(type(words) is list and 0 < len(words) <= 100, "missing target words")
    clean = []
    prior = row["start"]-.04
    for word in words:
        a,b,p=(word[k] for k in ("start","end","probability"))
        require(all(interval(x,0,1800) for x in (a,b)) and interval(p,0,1) and a<b
                and a>=prior-.034 and b<=row["end"]+.034 and type(word["text"]) is str,
                "invalid target word clock")
        prior=b
        clean.extend((char,a,b,p) for char in normalized(word["text"]))
    joined="".join(x[0] for x in clean)
    result=[]
    for phrase in phrases:
        hits=list(re.finditer(re.escape(phrase),joined))
        require(len(hits)==1, "ambiguous or missing spoken emphasis marker")
        a,b=hits[0].span()
        require(all(p>=.80 for _,_,_,p in clean[a:b]),"uncertain spoken emphasis marker")
        result.append(clean[a][1])
    require(all(a<b for a,b in zip(result,result[1:])),"unexpected target clause order")
    return result


def verified_definition(documents, as_of):
    require(as_of=="2026-09-30" and documents is not None,"date-matched Treasury definition is required")
    root=Path(documents).resolve(strict=True)
    pdf,html=(root/key for key in (MSPD,TIC))
    require(all(p.is_file() and not p.is_symlink() and sha(p)==h for (p,h) in ((pdf,MSPD),(html,TIC))),
            "public Treasury definition or foreign-holder evidence not verified")
    contents=" ".join(subprocess.check_output(["pdftotext","-f","23","-l","23","-layout",
                      str(pdf),"-"],timeout=12,text=True).split())
    require(re.search(r"Debt Held by the Public - The Debt Held by the Public is all federal debt held by "
                      r"individuals, corporations,.{0,222}foreign governments,.{0,222}"
                      r"other entities outside the United States Government",contents),
            "missing official Treasury scope statement")
    require("Estimated foreign holdings of U.S. Treasury marketable and non-marketable" in
            html.read_text(encoding="utf-8"),"missing Treasury foreign-holder scope statement")
    return dict(classification="non_quantitative_schematic", no_foreign_numbers=True,
                definition=dict(url=MSPD_URL,sha256=MSPD,page=23),
                holder_scope=dict(url=TIC_URL,sha256=TIC,used_for="defines holder scope, not balance or share"),
                eligible_statistical_date=as_of)


def plan_containment(cues, voice, source_hash, raw_path, scene, documents):
    def skip(reason):
        return dict(schema=SCHEMA,applied=False,promotion_allowed=False,reason=reason)
    try:
        require(raw_path is not None and source_hash==voice["source_sha256"] and
                sha(raw_path)==voice["raw_asr_sha256"],"word track not bound to this target")
        track=parse(Path(raw_path).read_bytes())
        require(track["source_sha256"]==source_hash and len(track["segments"])==len(cues),
                "raw and corrected target do not align")
        require(len(scene.values)==3 and scene.facts["publisher"]=="美国财政部" and
                scene.facts["dataset"]=="Debt to the Penny" and
                tuple(v["field"] for v in scene.values)==HISTORICAL_FIELDS,
                "no existing verified Treasury public/intragovernmental comparison")
        i=scene.values[-1]["cue"]+1
        require(i+2<len(cues),"no paired distinction and affirmative subset")
        text=lambda c: normalized(c.get("display_text",c["text"]))
        distinction, subset = (text(cues[j]) for j in (i,i+1))
        require(NEGATED_SPLIT.fullmatch(distinction) and POSITIVE_SUBSET.fullmatch(subset),
                "no unambiguous corrected anti-partition and affirmative subset")
        edge=scene.plan["leave"][1]
        require(0<=cues[i]["start"]-edge<=.4 and 0<=cues[i+1]["start"]-cues[i]["end"]<=.9,
                "neighboring target beats not continuous with the comparison")
        deny,*_ = words_at(track,cues[i],i,("不是","国内","国外"))
        child,relation,_ = words_at(track,cues[i+1],i+1,("外国投资者","只是","一部分"))
        opening=scene.plan["leave"][0]
        require(opening==edge,"existing chart would leave before continuous drill-down")
        bridge=None
        end=cues[i+1]["end"]
        if BRIDGE.fullmatch(text(cues[i+2])):
            bridge,=words_at(track,cues[i+2],i+2,("口径",))
            end=cues[i+2]["end"]
        require(2<=end-edge<=14 and relation-child>=.25 and end-relation>=1.35 and deny-edge>=.25,
                "insufficient continuous, readable target beats")
        official=verified_definition(documents,scene.facts["as_of"])
        clock=lambda t:math.ceil(t*FPS-1e-8)
        start,lens,subject,insert,leave=map(clock,(edge,deny,child,relation,end))
        # There is no historical-chart exit fade on the actual handoff. Seam
        # motion here is independent and relative to available target speech.
        return dict(schema=SCHEMA,applied=True,promotion_allowed=False,source_sha256=source_hash,
                    word_sha256=voice["raw_asr_sha256"],historical_date=scene.facts["as_of"],
                    provenance=official,cue_indices=[i,i+1]+([i+2] if bridge is not None else []),
                    first=start,denial_frame=lens,subject_frame=subject,subset_frame=insert,
                    comparison_basis_frame=clock(bridge) if bridge is not None else None, stop=leave,
                    historical_fields=list(HISTORICAL_FIELDS), foreign_quantity=None,
                    no_copied_reference_media=True)
    except (ValueError,KeyError,IndexError,TypeError,OSError,subprocess.SubprocessError) as exc:
        return skip(str(exc))


def draw_containment(scene, settled, bounds, kind):
    """Build one full-frame state retaining old heading, date, ratio strip."""
    from replay_relation import label, legible, mix
    panel=settled.copy()
    d=ImageDraw.Draw(panel)
    x,y,w,h=bounds
    bg,fg,accent=(scene.palette[k] for k in ("background","foreground","accent"))
    note=legible(mix(bg,fg,.76),bg,4.5)
    active=legible(accent,bg,4.5)
    line=mix(bg,fg,.24)
    def u(a,b):
        return round(x+a*w),round(y+b*h)
    def rect(a,b,c,e):
        return (*u(a,b),*u(c,e))
    if kind=="denial":
        d.rounded_rectangle(rect(.08,.365,.92,.422),radius=7,fill=bg,outline=line,width=1)
        label(d,"这不是国内／国外的比例",u(.5,.393),.041*w,fg,.78*w)
        return panel
    # The actual old ratio strip above is not drawn from the subtitle and is
    # not recast as a foreign split. A single outline and indented text below
    # signify membership, never a quantitative partition or relative area.
    d.rectangle(rect(0,.353,1,.9),fill=bg)
    d.line((*u(.26,.350),*u(.26,.442)),fill=active,width=3)
    d.line((*u(.26,.442),*u(.13,.442)),fill=active,width=3)
    label(d,"范围示意 · 不按比例",u(.92,.397),.035*w,note,.63*w,anchor="rm")
    d.rounded_rectangle(rect(.075,.443,.925,.819),radius=13,outline=active,width=3)
    label(d,"公众持有",u(.12,.496),.059*w,fg,.63*w,anchor="lm")
    d.line((*u(.12,.553),*u(.88,.553)),fill=line,width=1)
    if kind in ("subset","compare"):
        d.line((*u(.16,.54),*u(.16,.629),*u(.21,.629)),fill=active,width=3)
        d.ellipse(rect(.205,.624,.221,.634),fill=active)
        label(d,"外国投资者持有",u(.26,.629),.059*w,fg,.62*w,anchor="lm")
        label(d,"只是其中一部分",u(.27,.714),.039*w,note,.62*w,anchor="lm")
    if kind=="compare":
        d.rounded_rectangle(rect(.115,.760,.885,.798),radius=6,fill=mix(bg,fg,.115))
        label(d,"看增持，要比较同口径数据",u(.5,.778),.034*w,fg,.70*w)
    return panel


def editorial_handoff(plan, group):
    """Use the finished compare plate only for a closely adjacent, verified TIC card."""
    first=group["members"][0]
    a,b=group["changes"][0]
    semantic_end=plan["stop"]/FPS
    if (plan["comparison_basis_frame"] is None or first["cue"]!=plan["cue_indices"][-1]+1
            or first["document_sha256"]!=TIC or first["source_url"]!=TIC_URL
            or not (0<=a-semantic_end<=.22 and a<b<=semantic_end+.4)):
        return None
    return dict(first=math.ceil(a*FPS-1e-8),stop=math.ceil(b*FPS-1e-8),
                from_state="compare",to_document_sha256=TIC,policy="retain_backing_until_first_verified_card")


class ContainmentReplay:
    def __init__(self, scene, cues, voice, source_hash, raw_path, documents):
        self.scene=scene
        self.plan=plan_containment(cues,voice,source_hash,raw_path,scene,documents)
        self.counts=Counter()
        self.plates={}
        self.handoff=None
        self.handoff_crossfade_count=0
        # A competing evidence card is not allowed to disappear. If its
        # timeline overlaps this add-on, switch off the add-on as one unit.
        if self.plan["applied"] and scene.documents is not None:
            for group in scene.documents.receipt["groups"]:
                a,b=group["changes"][0][0],group["leave"][1]
                if math.ceil(a*FPS)<self.plan["stop"] and math.ceil(b*FPS)>self.plan["first"]:
                    self.plan=dict(schema=SCHEMA,applied=False,promotion_allowed=False,
                                   reason="would replace a tested evidence card")
                    self.handoff=None
                    break
                if "members" in group:
                    candidate=editorial_handoff(self.plan,group)
                    if candidate is not None:
                        self.handoff=candidate

    def prepare_plates(self):
        from replay_relation import H,W,bounded_box
        if self.plates:
            return
        x,y,w,h=bounded_box(self.scene.a["zoom_box"])
        chart_h=min(h,round(H*.835)-y)
        require(w>=256 and chart_h>=330,"invalid previous chart plate")
        old=Image.new("RGB",(W,H),self.scene.palette["dark"])
        layer=Image.new("RGB",(w,h),self.scene.palette["background"])
        layer.paste(self.scene.graph(w,chart_h,1,1),(0,0))
        old.paste(layer,(x,y))
        self.plates.update(base=old)
        for k in ("denial","focus","subset","compare"):
            self.plates[k]=draw_containment(self.scene,old,(x,y,w,chart_h),k)

    def frame(self,host,t):
        p,h=self.plan,self.handoff
        i=math.floor(t*FPS+1e-8)
        if not p["applied"] or not p["first"]<=i<(h["stop"] if h else p["stop"]):
            return None
        from replay_relation import ease
        self.prepare_plates()
        if h is not None and i>=p["stop"]:
            if i<h["first"]:
                self.counts["hold_for_document"]+=1
                return self.plates["compare"].copy()
            # Documents still owns the verified source and a fresh live inset;
            # only its first fade's previous background changes.
            card=self.scene.documents.frame(host,t,entry_backdrop=self.plates["compare"])
            require(card is not None,"verified document handoff drifted")
            self.handoff_crossfade_count+=1  # Counted by Documents, not a second evidence action.
            return card.copy()
        transitions=[(p["first"],"base"),(p["denial_frame"],"denial"),(p["subject_frame"],"focus"),
                     (p["subset_frame"],"subset")]
        if p["comparison_basis_frame"] is not None:
            transitions.append((p["comparison_basis_frame"],"compare"))
        for j in range(len(transitions)-1,-1,-1):
            at,kind=transitions[j]
            if at<=i: break
        self.counts[kind]+=1
        out=self.plates[kind]
        if j and i-at<8:
            out=Image.blend(self.plates[transitions[j-1][1]],out,ease((i-at)/8))
        end=p["stop"]-i
        if end<8 and h is None:
            out=Image.blend(out,host,ease((8-end)/8))
        return out.copy()

    def receipt(self):
        return dict(**self.plan,frames_by_stage=dict(self.counts),rendered_frames=sum(self.counts.values()),
                    document_handoff=self.handoff,document_crossfade_frames=self.handoff_crossfade_count)
