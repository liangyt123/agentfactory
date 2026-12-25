"""Plan independent visual cuts before any asset is decoded."""
from contextlib import closing
from collections import defaultdict
from statistics import median
from pathlib import Path
import sqlite3
import json
import re
from template_direction import digest

FILM=("split","circle","full_scene")


def metric(rows,profile,end):
    lengths=defaultdict(list)
    for row in rows:
        a,b,k=row["start"],row["end"],row["layout"]
        stop=row.get("return_to_host",b)
        lengths[k].append(stop-a)
        if stop<b:
            lengths["host"].append(b-stop)
    target={k:v["pct"] for k,v in profile["layouts"].items() if k!="platform_end"}
    total=sum(target.values())
    shares={k:round(sum(lengths[k])*100/end,3) for k in target}
    overlap=sum(min(shares[k],100*v/total) for k,v in target.items())
    reasons=[]
    if overlap<85:
        reasons.append("layout_distribution")
    if shares.get("circle",0)+shares.get("split",0)<.9*(target.get("circle",0)+target.get("split",0)):
        reasons.append("footage_budget")
    for k in FILM:
        if target.get(k,0)*end/100>=1500 and not lengths[k]:
            reasons.append("missing_"+k)
        if lengths[k] and median(lengths[k])>1.6*profile["layouts"][k]["median_ms"]:
            reasons.append("slow_"+k)
    return dict(shares=shares,overlap=round(overlap,2),issues=reasons,
                medians={k:median(v) for k,v in lengths.items() if v})


def partition(a,b,count):
    return [a]+[round(round((a+(b-a)*j/count)*.03)/.03) for j in range(1,count)]+[b]


def schedule(cfg,profile,examples,groups,end):
    ratios={k:v["pct"] for k,v in profile["layouts"].items() if k in examples}
    if end<15000 or not sum(ratios.get(k,0) for k in FILM):
        return None
    budget={k:round(end*v/sum(ratios.values())) for k,v in ratios.items()}
    topics=dict(cfg.get("topics",{}))
    components=cfg.get("components",{})
    for tag in [*components,*cfg.get("motion",{}).get("queries",{}),
                *(t for item in cfg.get("catalog",[]) for t in item["tags"])]:
        topics.setdefault(tag,[tag])
    spans=[]
    for start,stop,cues in groups:
        # Contrast with past manual work must not inherit a preceding automation clip.
        pivot=next((j for j,c in enumerate(cues) if j and
                    re.match("以前|过去|但我|然而|可是",c[2])),None)
        parts=[(start,stop,cues)] if pivot is None else [
            (start,cues[pivot][0],cues[:pivot]),(cues[pivot][0],stop,cues[pivot:])]
        for a,b,words in parts:
            text="".join(w[2] for w in words)
            tags=[t for t,terms in topics.items() if any(v and v.casefold() in text.casefold() for v in terms)]
            spans.append((a,b,words,tags,text))
    attempts=[]
    flexible=[a for a,b,w,t,text in spans if any(k in components for k in t) and not set(t).intersection(cfg.get("required_components",[]))]
    # Try bounded alternatives. A diagram may give way to verified footage only.
    options=[set(),set(flexible[::2]),set(flexible[1::2]),set(flexible[:2]),set(flexible[-2:])]
    for scale,replace in [(s,r) for s in (1,1.18,.86) for r in options]:
        used=dict.fromkeys(budget,0)
        rows=[]
        def add(a,b,k,tags,words):
            used[k]+=b-a
            rows.append(dict(start=a,end=b,layout=k,tags=tags,
                cues=[c for c in words if c[0]<b and c[1]>a]))
        for a,b,words,tags,text in spans:
            if a not in replace and any(t in components for t in tags) and "diagram_host" in examples:
                add(a,b,"diagram_host",tags,words)
            elif tags:
                opts=[k for k in FILM if k in budget]
                typical=sum(budget[k]*profile["layouts"][k]["median_ms"] for k in opts)/sum(budget[k] for k in opts)
                n=max(1,min(int((b-a)/750),round((b-a)/(typical*scale))))
                points=partition(a,b,n)
                for l,r in zip(points,points[1:]):
                    def cost(k):
                        duration=profile["layouts"][k]["median_ms"]
                        return (used[k]/max(1,budget[k])+.35*abs((r-l)/duration-1)
                                +.12*bool(rows and rows[-1]["layout"]==k))
                    remaining=budget.get("split",0)+budget.get("circle",0)-used.get("split",0)-used.get("circle",0)
                    if "full_scene" in opts and remaining>0 and used["full_scene"]>=budget["full_scene"]*.8:
                        opts=[k for k in opts if k!="full_scene"] or opts
                    add(l,r,min(opts,key=cost),tags,words)
            else:
                choices=["host"]
                if len(words)>1 and "paper" in budget and not re.search("人等料|干等|我要讲",text):
                    choices.append("paper")
                if re.search(r"\d",text) and "dark" in budget:
                    choices.append("dark")
                k=min(choices,key=lambda k: (used[k]-budget[k])/end
                      -.4*(k=="dark" and "强" in text)-.3*(k=="paper" and "第一" in text))
                add(a,b,k,[],words)
        # Keep quick inserts near their measured duration and return surplus
        # frames to neighboring shots within the same semantic span.
        for i,row in enumerate(rows):
            if row["layout"]!="full_scene":
                continue
            limit=round(profile["layouts"]["full_scene"]["median_ms"]*.03)
            if (row["end"]-row["start"])*.03<=limit:
                continue
            if i+1<len(rows) and rows[i+1]["tags"]==row["tags"]:
                row["end"]=rows[i+1]["start"]=round((round(row["start"]*.03)+limit)/.03)
            elif i and rows[i-1]["tags"]==row["tags"]:
                row["start"]=rows[i-1]["end"]=round((round(row["end"]*.03)-limit)/.03)
        for row in rows:
            row["cues"]=[c for c in cfg["captions"] if c[0]<row["end"] and c[1]>row["start"]]
        stat=metric(rows,profile,end)
        stat["penalty"]=sum(abs(stat["medians"][k]/profile["layouts"][k]["median_ms"]-1)
                            for k in FILM if k in stat["medians"])
        stat["slots"]=len(rows)
        stat["footage_slots"]=sum(r["layout"] in FILM for r in rows)
        attempts.append((stat,rows))
    stat,rows=min(attempts,key=lambda pair:(len(pair[0]["issues"]),-pair[0]["overlap"]+4*pair[0]["penalty"]+.35*pair[0]["footage_slots"],len(pair[1])))
    report=dict(version=1,budget_ms=budget,attempts=[s for s,_ in attempts],selected=stat,rows=rows)
    key=digest([profile["pin"],cfg["captions"],report])
    db=Path(cfg.get("portrait_db") or Path(cfg["profile"]).with_suffix(".sqlite"))
    with closing(sqlite3.connect(db)) as con,con:
        con.execute("create table if not exists visual_budget(id text primary key,pin text,plan text)")
        con.execute("insert or ignore into visual_budget values(?,?,?)",(key,profile["pin"],json.dumps(report,ensure_ascii=False)))
    return dict(report,id=key)


def clock(shots,captions):
    return all(s["cues"]==[c for c in captions if c[0]<s["end"] and c[1]>s["start"]] for s in shots)
