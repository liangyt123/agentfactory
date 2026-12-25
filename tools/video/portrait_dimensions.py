"""Trusted portrait contract. JSON subset of YAML 1.2, no executable tags."""
import hashlib
import json
from pathlib import Path
import re

PATH = Path(__file__).with_name("portrait-dimensions.yaml")
REPAIRS = {
    "replan":"核对分镜和叙事，需改布局或切点时阻断并重排",
    "footage":"核实实拍素材和运动，必要时换检索词，无法修改则阻断",
    "text":"检查文字、强调词和入场参数，超出受支持的文字操作时阻断",
    "music":"仅可调整已有配乐增益，曲目或曲线不合时阻断",
    "sound":"检查已有声音锚点，缺合适素材或无法调整时阻断",
    "speech":"回原片复听并重新对齐，禁止用视觉改动掩盖断字",
}
# Only these handlers have executable controls beyond director guidance.
SPECIAL = {"caption_entrance":"subtitle","text_entrance":"animation","anchored_sfx":"voice_sfx"}


def unique(pairs):
    result={}
    for k,v in pairs:
        if k in result:
            raise ValueError("duplicate dimension field "+k)
        result[k]=v
    return result


def load(path=PATH):
    raw=json.loads(path.read_bytes(),object_pairs_hook=unique)
    if (not isinstance(raw,dict) or set(raw)!={"version","dimensions","special_checks"} or
            type(raw["version"])!=int or raw["version"]!=1 or not isinstance(raw["dimensions"],list)):
        raise ValueError("unsupported portrait registry")
    entries={}
    for d in raw["dimensions"]:
        fields={"id","label","kind","observe","production","repair"}
        if isinstance(d,dict) and d.get("kind")=="pair":
            fields.update(("from","to"))
        if (not isinstance(d,dict) or set(d)!=fields or
                not all(isinstance(v,str) and v.strip() for v in d.values())):
            raise ValueError("incomplete portrait dimension")
        k=d["id"]
        if not re.fullmatch("[a-z][a-z0-9_]*",k) or k in entries:
            raise ValueError("duplicate or invalid dimension "+k)
        if d["kind"] not in ("clock","boundary","event","pair","story") or d["repair"] not in REPAIRS:
            raise ValueError("unhandled dimension "+k)
        if d["production"]!="direction" and SPECIAL.get(d["production"])!=k:
            raise ValueError("unsupported production handler "+k)
        entries[k]=d
    for kind,ids in (("clock",["shot"]),("boundary",["transition"]),("story",["narrative"])):
        if [k for k,d in entries.items() if d["kind"]==kind]!=ids:
            raise ValueError("missing required "+kind)
    for handler,key in SPECIAL.items():
        if (entries.get(key,{}).get("production")!=handler or
                entries[key]["kind"]!=("pair" if handler=="anchored_sfx" else "event")):
            raise ValueError("missing production handler "+handler)
    for k,d in entries.items():
        if d["kind"]!="pair":
            continue
        a,b=d["from"],d["to"]
        if (a==b or k!=a+"_"+b or any(entries.get(x,{}).get("kind") not in
                                       ("clock","boundary","event") for x in (a,b))):
            raise ValueError("invalid relation "+k)
    if sum(d["kind"]=="event" for d in entries.values())<8 or sum(
            d["kind"]=="pair" for d in entries.values())<8:
        raise ValueError("incomplete portrait registry")
    checks=raw["special_checks"]
    expected={"visual_semantics":"template_visual_review","motion":"template_motion_review",
              "speech_join":"template_av_review","music_ducking":"template_av_review"}
    if not isinstance(checks,dict) or set(checks)!=set(expected):
        raise ValueError("missing special evidence handler")
    for axis,d in checks.items():
        if (not isinstance(d,dict) or set(d)!={"label","unit","repair","task","observe"}
                or not all(isinstance(v,str) and v.strip() for v in d.values())
                or d["repair"] not in REPAIRS or d["task"]!=expected[axis]):
            raise ValueError("invalid special check "+axis)
    return raw,entries


DOCUMENT, ENTRIES=load()
# Preserve V5 layer identities. The V6 cache also binds the special evidence contract.
CHECKS=DOCUMENT["special_checks"]
CHECK_SHA=hashlib.sha256(json.dumps(CHECKS,sort_keys=True,ensure_ascii=False).encode()).hexdigest()
STAMP=dict(version=DOCUMENT["version"],sha256=hashlib.sha256(
    json.dumps({k:v for k,v in DOCUMENT.items() if k!="special_checks"},sort_keys=True,ensure_ascii=False).encode()).hexdigest())
TRACKS=tuple(k for k,d in ENTRIES.items() if d["kind"]=="event")
LAYERS=tuple(k for k,d in ENTRIES.items() if d["kind"] in ("clock","boundary","event"))
RELATIONS={k:(d["from"],d["to"]) for k,d in ENTRIES.items() if d["kind"]=="pair"}
PAIRS=tuple(RELATIONS.values())
AXES={("sync_" if k in RELATIONS else "layer_")+k:d for k,d in ENTRIES.items()}


def check_model(model):
    # Historical partial profiles have no registry stamp. Never invent observations.
    if model is None:
        return
    if not isinstance(model,dict):
        raise ValueError("invalid portrait model")
    stats,links=model.get("stats"),model.get("relations")
    if (not isinstance(stats,dict) or not isinstance(links,dict) or
            set(stats)-set(LAYERS) or set(links)-set(RELATIONS)):
        raise ValueError("unknown portrait dimension")
    if "registry" not in model:
        return
    if model["registry"]!=STAMP:
        raise ValueError("portrait registry changed; relearn template")
    states=model.get("relation_states",{})
    rules=model.get("rules")
    if (not isinstance(states,dict) or not isinstance(rules,dict) or set(rules)-set(LAYERS) or
            any(not isinstance(v,str) or not v.strip() for v in rules.values()) or
            any(not isinstance(v,str) for v in states.values()) or set(stats)!=set(LAYERS) or set(states)!=set(RELATIONS) or
            not set(states.values())<={"linked","coincidence","insufficient","no_match"} or
            set(links)!={k for k,v in states.items() if v=="linked"} or
            not isinstance(model.get("narrative"),str) or not model["narrative"].strip()):
        raise ValueError("incomplete registered template")
    for k,value in stats.items():
        if not isinstance(value,dict) or not isinstance(value.get("duration_frames"),dict):
            raise ValueError("invalid layer stats "+k)
        count=value["duration_frames"].get("count")
        if type(count)!=int or count<0 or (count>0)!=(k in model.get("rules",{})):
            raise ValueError("missing layer evidence "+k)


    for k,row in links.items():
        if (not isinstance(row,dict) or not isinstance(row.get("rule"),str) or
                not row["rule"].strip() or not all(x in rules for x in RELATIONS[k])):
            raise ValueError("invalid linked relation "+k)


def active(model):
    if model is None:
        return []
    check_model(model)
    return [axis for axis,d in AXES.items() if d["kind"]=="story" or
            d["id"] in model["stats"] or d["id"] in model["relations"]]


def guidance(model):
    return {a:AXES[a]["observe"] for a in active(model)}


def repair_hints(findings):
    routes={**AXES,**CHECKS}
    return {a:REPAIRS[routes[a]["repair"]] for f in findings
            if isinstance(a:=f.get("axis"),str) and a in routes}


if __name__=="__main__":
    print(json.dumps(dict(registry=STAMP,special_sha256=CHECK_SHA,special_checks=CHECKS,dimensions=[dict(d,axis=a,repair_hint=REPAIRS[d["repair"]])
          for a,d in AXES.items()]),ensure_ascii=False,indent=2))
