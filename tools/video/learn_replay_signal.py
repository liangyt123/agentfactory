"""Learn when the edit leaves its dominant shot, not what the replacement depicts."""
from collections import Counter
import re

import numpy as np

from discover_template_patterns import HEIGHT, WIDTH, RATE, sha

# Magnitudes are a single mention even in mixed writing such as 2万3400亿.
# Keep time, ordinal and unqualified numbers as controls, never chart values.
_NUMBER = re.compile(
    r"(百分之)?([0-9〇零一二两三四五六七八九十百千万亿]+"
    r"(?:[.点][0-9〇零一二两三四五六七八九十百千万亿]+)*)"
    r"(?:(?:多|余|来)[万亿]?)?\s*(人民币|美元|美金|欧元|日元|英镑|港元|元|%|％|"
    r"个百分点|纳米|微米|毫米|厘米|公里|千瓦|瓦|千克|公斤|毫秒|分钟|小时|世纪|季度|"
    r"年|月|日|号|秒|岁|倍|nm|mm|cm|kg|khz|mhz|ghz|hz|mb|gb|tb|kw|w)?",
    re.IGNORECASE)
_TIME = {"年","月","日","号","岁","世纪","季度","分钟","小时","秒"}
_ALIAS = {"％":"%", "美金":"美元", "公斤":"千克", "nm":"纳米", "mm":"毫米",
          "cm":"厘米", "kg":"千克","kw":"千瓦","w":"瓦"}
_CONTROL = {"calendar", "unqualified", "ordinal"}


def mentions(text):
    """Do not interpret this lexical proxy as a truth check or a chart data extractor."""
    # Do not merge two spoken amounts separated by Chinese punctuation.
    text = re.sub(r'(?<=\d),(?=\d{3}(?!\d))', '', text)
    found=[]
    for match in _NUMBER.finditer(text):
        pct, n, suffix = match.groups()
        u = (suffix or "").lower()
        prefix = text[:match.start()].rstrip()
        if pct:
            u = "%"
        if prefix.endswith("第"):
            u = "ordinal"
        elif u in _TIME:
            u = "calendar"
        elif not u:
            if n.endswith(("万","亿","千")) and len(n)>1:
                u = "unspecified_scale"
            elif re.search(r"\d",n):
                u = "unqualified"
            else:
                continue
        found.append(_ALIAS.get(u,u))
    return found


def groups(cues):
    grouped=[]
    for c in sorted(cues, key=lambda t: t["start"]):
        units = mentions(c["text"])
        if not units:
            continue
        a,b = c["start"],c["end"]
        # A date immediately before a series must not consume the bounded
        # duration for that series. Keep it as a separate, explicit control.
        nominal=all(u in _CONTROL for u in units)
        if (not grouped or a-grouped[-1][-1][1]>4 or b-grouped[-1][0][0]>10
                or nominal!=all(u in _CONTROL for u in grouped[-1][-1][2])):
            grouped.append([])
        grouped[-1].append((a,b,units))
    return grouped


def mode(frames, split):
    # A modal signature can be a speaker, slide, or another repeated setting.
    # It is not evidence of face identity. Ignore the persistent lower third.
    features = frames[:,:HEIGHT*3//4].reshape(-1,6,HEIGHT//8,6,WIDTH//6,3)
    features = features.mean((2,4),dtype=np.float32).reshape(-1,108)
    choices=np.flatnonzero((split==0)&(np.arange(len(frames))%RATE==0))
    if len(choices)<3:
        raise ValueError("missing dominant appearance training set")
    # Bounded discovery: subsample very long programmes; do not allocate O(video²) memory.
    ix=choices[::max(1,(len(choices)+1499)//1500)]
    support=[]
    for i in ix:
        support.append(int((np.abs(features[ix]-features[i]).mean(1)<16).sum()))
    anchor=int(ix[np.argmax(support)])
    if max(support)<3:
        raise ValueError("no stable dominant appearance")
    return np.abs(features-features[anchor]).mean(1), dict(
        anchor_sample=anchor,anchor_sha256=sha(frames[anchor].tobytes()),
        neighbours=max(support),observations=len(ix))


def census(cues, split, distance, block_sec, phase_sec):
    rows=[]
    # Partition before any lexical grouping so a change to validation speech
    # cannot split an adjacent training group or change its membership.
    partitioned=[]
    for fold in (0,1):
        local=[]
        for cue in cues:
            left=int(np.floor(cue["start"]*RATE))
            right=int(np.ceil(cue["end"]*RATE))
            if left<right<=len(split) and (split[left:right]==fold).all():
                local.append(cue)
        partitioned.extend(groups(local))
    for group in partitioned:
        spans=[(int(np.ceil(a*RATE)),int(np.ceil(b*RATE))) for a,b,_ in group]
        lo,hi=spans[0][0],spans[-1][1]
        if hi>len(split) or hi<=lo or np.any(split[lo:hi]!=split[lo]):
            continue
        ids=np.unique(np.concatenate([np.arange(a,b) for a,b in spans]))
        if not len(ids):
            continue
        vals=[u for _,_,units in group for u in units]
        # Elided denominations are an association proxy only. Do not infer that
        # "100亿" is in the same currency as an arbitrary preceding named value.
        counts=Counter(u for u in vals if u not in _CONTROL)
        count=max(counts.values(),default=0)
        share=float((distance[ids]>22).mean())
        state="handoff" if share>=2/3 else "dominant" if share<=1/3 else "mixed"
        rows.append(dict(start=lo,stop=hi,fold=int(split[lo]),
                         block=int((lo/RATE+phase_sec)//block_sec),samples=len(ids),
                         mentions=len(vals),same_unit=count,control_mentions=len(vals)-sum(counts.values()),
                         off_mode_fraction=round(share,5),outcome=state))
    return rows


def contrast(rows, field, minimum):
    counts=Counter()
    pos,neg=set(),set()
    for row in rows:
        label=row["outcome"]
        if label=="mixed":
            counts["mixed"]+=1
            continue
        predict=row[field]>=minimum
        actual=label=="handoff"
        if predict and actual:
            pos.add(row["block"])
        if not predict and not actual:
            neg.add(row["block"])
        counts[("true" if predict==actual else "false")+("_handoff" if predict else "_dominant")]+=1
    a,b,c,d=(counts[k] for k in ("true_handoff","false_handoff","false_dominant","true_dominant"))
    return dict(feature=field,minimum=minimum,true_handoff=a,false_handoff=b,
                false_dominant=c,true_dominant=d,mixed=counts["mixed"],
                positive_blocks=len(pos),negative_blocks=len(neg),
                handoff_given_match=round(a/(a+b),5) if a+b else None,
                handoff_given_other=round(c/(c+d),5) if c+d else None,
                separation=round(a/(a+c)-b/(b+d),5) if (a+c)*(b+d) else None)


def study_signal(frames,cues,split,protocol):
    distance,prototype=mode(frames,split)
    rows=census(cues,split,distance,protocol["block_sec"],protocol["phase_sec"])
    def compare(fold):
        pool=[r for r in rows if r["fold"]==fold]
        return [contrast(pool,k,n) for k,n in [("mentions",1),("mentions",2),("same_unit",2)]]
    training=compare(0)
    eligible=[r for r in training if r["positive_blocks"]>=2 and r["negative_blocks"]>=2
              and r["separation"]>0 and r["handoff_given_match"]>r["handoff_given_other"]]
    winner=max(eligible,key=lambda r:r["separation"],default=None)
    return winner,dict(prototype=prototype,train=training,validation=compare(1),groups=rows)
