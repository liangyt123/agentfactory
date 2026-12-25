"""Frame-level observations are candidates. Only reviewed relations enter direction."""
from bisect import bisect_left
from statistics import median

from portrait_boundaries import TRACKS, note, require

LAYERS = ("shot", "transition", *TRACKS)
PAIRS = (("voice","subtitle"), ("voice","sfx"), ("voice","animation"),
         ("subtitle","sfx"), ("subtitle","animation"), ("transition","sfx"),
         ("effect","sfx"), ("transition","bgm"))


def distribution(values):
    if not values:
        return {"count":0}
    return dict(count=len(values),min=min(values),median=median(values),max=max(values))


def measure(events, rows, labels):
    # Canonical event IDs are positions in the sorted timeline, including empty tracks.
    require(len(rows)==len(labels) and bool(rows),"missing shot labels")
    frames=[round(r["start_ms"]*30/1000) for r in rows]
    total=round(rows[-1]["end_ms"]*30/1000)
    tracks={k:[] for k in LAYERS}
    for i,(k,a,b,kind,text) in enumerate(sorted(events)):
        require(k in tracks and k!="shot" and 0<=a<b<=total,"invalid layer event")
        shot=bisect_left(frames,a+1)-1
        tracks[k].append(dict(id=i,start=a,end=b,kind=kind,layout=labels[shot],observed=text))
    tracks["shot"]=[dict(id=len(events)+i,start=a,end=b,kind="shot",layout=l,observed=l)
                    for i,(a,b,l) in enumerate(zip(frames,frames[1:]+[total],labels))]
    stats={}
    for k,items in tracks.items():
        stats[k]=dict(duration_frames=distribution([e["end"]-e["start"] for e in items]),
                      onset_gap_frames=distribution([y["start"]-x["start"] for x,y in zip(items,items[1:])]))
    pairs={}
    for src,dst in PAIRS:
        targets=tracks[dst]
        starts=[e["start"] for e in targets]
        hits=[]
        used=set()
        for event in tracks[src]:
            a=event["start"]
            pos=bisect_left(starts,a)
            near=targets[max(0,pos-1):pos+1]
            if near:
                match=min(near,key=lambda e:abs(e["start"]-a))
                delta=match["start"]-a
                if abs(delta)<=15 and match["start"] not in used:
                    used.add(match["start"])
                    hits.append([event["id"],match["id"],delta])
        if hits:
            pairs[src+"_"+dst]=dict(offset_frames=distribution([h[2] for h in hits]),matches=hits)
    return dict(fps=30,tracks=tracks,stats=stats,pairs=pairs)


def validate(data,task):
    require(isinstance(data,dict) and data.get("digest")==task["digest"],"stale layer evidence")
    for key,expected in (("layers",task["stats"]),("relations",task["pairs"])):
        group=data.get(key)
        require(isinstance(group,dict) and set(group)==set(expected),"incomplete "+key)
        for name,row in group.items():
            require(isinstance(row,dict) and note(row.get("rule")) and len(row["rule"])<=300,
                    "missing layer explanation")
            if key=="layers":
                count=expected[name]["duration_frames"]["count"]
                require(row.get("state")==("observed" if count else "absent"),"unbound layer state")
            else:
                state=row.get("state")
                require(state in ("linked","coincidence","insufficient"),"invalid relation")
                ids=row.get("matches")
                require(isinstance(ids,list) and all(type(i)==int and 0<=i<expected[name]["count"] for i in ids)
                        and len(ids)==len(set(ids)) and (state!="linked" or ids),"unbound relation")
    entrances(data,task.get("sources",{}))
    require(note(data.get("narrative")),"missing narrative structure")


def compile_rules(measured,decision):
    # Select examples spread over each layout, keeping the full private evidence for review.
    examples={}
    for key,items in measured["tracks"].items():
        groups={}
        for e in items:
            groups.setdefault(e["layout"],[]).append(e)
        examples[key]=[dict(g[i],observed=g[i]["observed"][:80]) for g in groups.values()
                       for i in sorted({0,len(g)//2,len(g)-1})]
    linked={}
    for key,row in decision["relations"].items():
        if row["state"]=="linked":
            hits=[measured["pairs"][key]["matches"][i] for i in row["matches"]]
            linked[key]=dict(rule=row["rule"],offset_frames=distribution([h[2] for h in hits]),
                             examples=hits[:3])
    return dict(entrances=entrances(decision,entrance_sources(measured)),stats=measured["stats"],examples=examples,relations=linked,
                rules={k:v["rule"] for k,v in decision["layers"].items() if v["state"]=="observed"},
                narrative=decision["narrative"],digest=decision["digest"])


def axes(plan):
    model=plan.get("layer_model")
    if not model:
        return []
    return (["layer_"+k for k in model["stats"]]+["sync_"+k for k in model["relations"]]
            +["layer_narrative"])


def align_effects(events,model):
    """Only retime an existing audible cue anchored to a spoken word."""
    summary=model["relations"].get("voice_sfx",{}).get("offset_frames",{})
    if summary.get("count",0)<3 or summary["max"]-summary["min"]>2:
        return
    offset=round(summary["median"]*1000/30)
    audible=[e for e in events if e["effect"]]
    for i,event in enumerate(audible):
        if "anchor" not in event or abs(offset)>150:
            continue
        target=event["anchor"]+offset
        if not event["ms"]<=target<event["end"]:
            continue
        if i and target-audible[i-1]["at"]<1100:
            continue
        if i+1<len(audible) and audible[i+1]["at"]-target<1100:
            continue
        event.update(at=target,onset_sync=True)


def entrances(data, sources):
    """Whitelist layout-specific text entrances. Never execute host-provided JS."""
    rules=data.get("entrances",[])
    require(isinstance(rules,list),"invalid entrances")
    seen=set()
    for row in rules:
        require(isinstance(row,dict) and set(row)=={"layout","target","event","frames","rise_px","ease"},
                "invalid entrance fields")
        event=row["event"]
        target=row["target"]
        require(type(event)==int and str(event) in sources,"unknown entrance evidence")
        src=sources[str(event)]
        require(target in ("caption","title","card") and row["layout"]==src["layout"]
                and (src["track"]=="animation" or target=="caption" and src["track"]=="subtitle"),
                "unbound entrance")
        require((target=="card")== (row["layout"] in ("dark","paper")),"unrenderable entrance")
        require(type(row["frames"])==int and 2<=row["frames"]<=min(15,src["frames"])
                and type(row["rise_px"])==int and -40<=row["rise_px"]<=40
                and row["ease"] in ("none","power1.out","power2.out","sine.out"),"unsafe entrance")
        key=(row["layout"],target)
        require(key not in seen,"duplicate entrance")
        seen.add(key)
    return rules


def entrance_sources(measured):
    return {str(e["id"]):dict(layout=e["layout"],track=k,frames=e["end"]-e["start"])
            for k in ("animation","subtitle") for e in measured["tracks"][k]}
