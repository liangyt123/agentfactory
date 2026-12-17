#!/usr/bin/env python3
"""Audit a bound research director proposal against planned or executed picture lanes."""
import argparse
import hashlib
import json
import math
from pathlib import Path

from check_directing_plan import digest, fields, identifier, require, strict_json

FPS = 30
SCHEMA = "agentfactory.segment-handoff-proposal/v1"
REPORT = "agentfactory.segment-handoff-preflight/v1"
COUNT_LABELS = {
    "opening": "visible_opening_frames", "chart": "visible_action_frames",
    "document": "visible_document_frames", "containment": "visible_containment_frames",
    "containment_compare": "visible_containment_frames", "host": "keep_host_frames",
}


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def load(path):
    require(path.stat().st_size <= 4 * 1024 * 1024, "oversized preflight input")
    return strict_json(path.read_text(encoding="utf-8"))


def frame(seconds):
    require(type(seconds) in (int, float) and math.isfinite(seconds) and seconds >= 0, "invalid scene clock")
    return math.ceil(seconds * FPS - 1e-8)


def span(a, b, limit):
    require(type(a) is int and type(b) is int and 0 <= a < b <= limit, "invalid half-open frame interval")
    return a, b


def ids(seq, section):
    require(type(seq) is list and all(identifier(x) for x in seq) and len(seq) == len(set(seq)),
            "invalid " + section)
    return set(seq)


def segments(proposal, limit):
    fields(proposal, "schema source_sha256 narration_sha256 segments claims boundaries", "proposal")
    require(proposal["schema"] == SCHEMA and digest(proposal["source_sha256"]) and
            digest(proposal["narration_sha256"]), "proposal digest or schema invalid")
    require(type(proposal["claims"]) is list and type(proposal["segments"]) is list and
            type(proposal["boundaries"]) is list and proposal["segments"], "proposal missing segments or bindings")
    known, items = {}, {}
    for c in proposal["claims"]:
        fields(c, "id cue phrase asset_sha256 claim_states", "claim")
        key = c["id"]
        require(identifier(key) and key not in known and type(c["cue"]) is int and c["cue"] >= 0
                and type(c["phrase"]) is str and c["phrase"].strip(), "invalid claim identity")
        states = ids(c["claim_states"], "claim states")
        require(type(c["asset_sha256"]) is list and all(digest(x) for x in c["asset_sha256"])
                and (not states or c["asset_sha256"]), "visual claim missing bindable assets")
        known[key] = c
    end = 0
    for i in proposal["segments"]:
        fields(i, "id frames audience_goal claim_ids proposed_beat_boundaries", "segment")
        a,b=span(*i["frames"],limit)
        beats=i["proposed_beat_boundaries"]
        require(a == end and identifier(i["id"]) and i["id"] not in items
                and type(i["audience_goal"]) is str and i["audience_goal"].strip()
                and ids(i["claim_ids"],"segment claims") <= known.keys()
                and type(beats) is list and len(beats) >= 2 and all(type(x) is int for x in beats)
                and beats==sorted(set(beats)) and beats[0]==a and beats[-1]==b,"invalid segment or beat bounds")
        items[i["id"]]=i
        end=b
    require(end==limit and len(proposal["boundaries"])==len(items)-1,"incomplete director boundaries")
    pairs=list(zip(items,list(items)[1:]))
    for bb,pair in zip(proposal["boundaries"],pairs):
        optional=" direction" if "direction" in bb else ""
        fields(bb,"from to mode reason frames retain_claim_ids enter_claim_ids exit_claim_ids before_state after_state"+optional,
               "boundary")
        a,b=span(*bb["frames"],limit); l,r=(items[k] for k in pair)
        require((bb["from"],bb["to"])==pair and a>0 and b<limit and a<=l["frames"][1]<=b
                and type(bb["reason"]) is str and bb["reason"].strip()
                and bb["mode"] in ("retain","enter","exit","hard_cut"),"unexplained or misplaced handoff")
        keep=ids(bb["retain_claim_ids"],"retain claims")
        enter=ids(bb["enter_claim_ids"],"enter claims")
        release=ids(bb["exit_claim_ids"],"exit claims")
        old,new=bb["before_state"],bb["after_state"]
        require(old in COUNT_LABELS and new in COUNT_LABELS and
                (bb["mode"]!="retain" or ("host" not in (old,new) and keep)) and
                (bb["mode"]!="exit" or (old!="host" and new=="host")) and
                (bb["mode"]!="enter" or (old=="host" and new!="host")) and
                keep<=set(l["claim_ids"]) & set(r["claim_ids"]) and not keep & release
                and enter<=set(r["claim_ids"]) and release<=set(l["claim_ids"]),"handoff contradicts segment policy")
        require(not optional or
                (bb["direction"]=="end_previous_layer_before_next" and bb["mode"]=="hard_cut" and not keep
                 and old=="containment_compare" and new=="document"),
                "directed release requires an actual compare-to-document hard cut without retained claim")
    return known,items


def reconstruct(obj,limit,execution=True):
    """Compute effective occupancy and the explicit carry-through of the first doc fade."""
    lanes=[]
    def add(mode,a,b,proof=(),retained=""):
        if a!=b:
            lanes.append(dict(state=mode,frames=list(span(a,b,limit)),evidence_sha256=list(proof),retained=retained))
    opening=(obj.get("research_combination") or {}).get("opening",{})
    pic=opening.get("asset")
    if pic:
        for shot in opening["shots"]:
            if shot["op"] in ("illustrative_backdrop","live_host_over_same_backdrop"):
                require(shot["asset"]["sha256"]==pic["sha256"],"opening state changes its approved backdrop")
                add("opening",shot["start"],shot["end"],(pic["sha256"],))
    number_src=obj["sources"]["evidence"]
    if obj.get("values"):
        add("chart",frame(obj["plan"]["enter"][0]),frame(obj["plan"]["leave"][1]),(number_src,))
    contain=obj.get("containment_research") or {}
    bridge=contain.get("document_handoff")
    if contain.get("applied"):
        backing=(number_src,contain["provenance"]["definition"]["sha256"],contain["provenance"]["holder_scope"]["sha256"])
        a,b,cmp=(contain[k] for k in ("first","stop","comparison_basis_frame"))
        require(cmp is None or a<cmp<=b,"containment pivot is outside its protected interval")
        add("containment",a,b if cmp is None else cmp,backing)
        if cmp is not None:
            add("containment_compare",cmp,b,backing)
        if bridge:
            require(cmp is not None and bridge["from_state"]=="compare" and b<=bridge["first"]<bridge["stop"]
                    and bridge["policy"]=="retain_backing_until_first_verified_card" and
                    (not execution or contain["frames_by_stage"]["hold_for_document"]==bridge["first"]-b),
                    "containment bridge proof does not agree with prepared scope")
            add("containment_compare",b,bridge["first"],backing)
    matched_bridge=False
    for group in (obj.get("documents") or {}).get("groups",[]):
        changes,members=group["changes"],group["members"]
        require(len(changes)==len(members)>0,"invalid document transitions")
        starts=[frame(v[0]) for v in changes]
        for i,m in enumerate(members):
            a,b=starts[i],starts[i+1] if i+1<len(starts) else frame(group["leave"][1])
            pin=m["document_sha256"]
            if i==0 and bridge and a==bridge["first"]:
                require(not matched_bridge and pin==bridge["to_document_sha256"] and
                        bridge["stop"]==frame(changes[0][1])<=b,"next verified document does not match bridge")
                add("document",a,bridge["stop"],(pin,*backing),"containment_compare")
                a=bridge["stop"]
                matched_bridge=True
            add("document",a,b,(pin,))
    require(not bridge or matched_bridge,"planned carry never reaches the intended first document")
    timeline=[("host",)]*limit
    proof=[frozenset()]*limit
    for lane in lanes:
        for i in range(*lane["frames"]):
            require(timeline[i]==("host",),f"overlap between visual lanes at {i}")
            k=lane["state"]
            timeline[i]=(k,lane["retained"]) if lane["retained"] else (k,)
            proof[i]=frozenset(lane["evidence_sha256"])
    counts=count_frames(timeline)
    if execution:
        require(all(obj.get(k,0)==v for k,v in counts.items()),"receipt visibility counts do not match computed lanes")
    return lanes,timeline,proof,counts


def count_frames(timeline):
    out=dict.fromkeys(COUNT_LABELS.values(),0)
    for state,*_ in timeline:
        out[COUNT_LABELS[state]]+=1
    return out


def runs(seq):
    out=[]
    for f in seq:
        if out and out[-1][1]==f:
            out[-1][1]=f+1
        else:
            out.append([f,f+1])
    return out


def audit(proposal, voice, captions, lanes, timeline, lane_proof, allowed):
    claims, sec=segments(proposal,len(timeline))
    findings=[]
    def report(code, stage, *, interval=None, claim=None, action, cause):
        findings.append(dict(severity="block",code=code,stage=stage,
                             frames=interval,claim_id=claim,root_cause=cause,director_action=action))
    for lane in lanes:
        missing=sorted(set(lane["evidence_sha256"])-allowed)
        if missing:
            report("unbound_lane_asset",lane["state"],interval=[lane["frames"]],
                   cause="The planned picture refers to unavailable or mismatched evidence.",
                   action="Bind the exact asset receipts or explicitly plan an allowed fallback.")
    for k,c in claims.items():
        i=c["cue"]; spoken=voice["utterances"][i]; cap=captions[i]; rate=voice["sample_rate"]
        check=(c["phrase"] in spoken["text"] and c["phrase"] in cap.get("display_text",cap["text"])
               and all(abs(cap[edge]-spoken["voice_"+edge+"_sample"]/rate)<=1/FPS for edge in ("start","end")))
        if not check or set(c["asset_sha256"])-allowed:
            report("unbound_claim","claim_binding",claim=k,cause="Cue/phrase or its evidence does not match the target.",
                   action="Pin the corrected target cue and candidate evidence; do not invent a substitute.")
    reviews=[]
    for p in proposal["boundaries"]:
        a,b=p["frames"]; sign=p["from"]+"->"+p["to"]
        old,new=timeline[a-1][0],timeline[b][0]
        before=len(findings)
        if (old,new)!=(p["before_state"],p["after_state"]):
            report("unexpected_state_change",sign,interval=[[a,b]],cause=f"Actual scheduled roles are {old} then {new}.",
                   action="Choose the required enter/exit beats or record an intentional cut.")
        if p["mode"]=="retain" or any(claims[k]["claim_states"] for k in p["retain_claim_ids"]):
            gap=runs(i for i in range(a,b) if timeline[i]==("host",))
            if gap:
                report("unplanned_host_fallback",sign,interval=gap,cause="No evidence or carry plate covers the planned handoff.",
                       action="Hold the previous grounded plate until the verified next card enters.")
            for k in p["retain_claim_ids"]:
                c=claims[k]; v=set(c["claim_states"]); want=set(c["asset_sha256"])
                missed=runs(i for i in range(a,b) if v and (not v.intersection(timeline[i]) or not want<=lane_proof[i]))
                if missed:
                    report("previous_fact_not_retained",sign,interval=missed,claim=k,
                           cause="The next beat still depends on this fact, but its supporting layer is absent.",
                           action="Carry the prior fact across the transition or explicitly end that dependency.")
        reviews.append(dict(stage=sign, frames=[a,b], intended=p["mode"], observed_roles=[old,new],
                            result="review_required" if len(findings)>before else "matches",
                            audience_goal=sec[p["to"]]["audience_goal"]))
    return reviews,findings


def verify(proposal,r,voice,proof,assets,receipt_hash,voice_hash):
    require(r["schema"]=="relation-trial/v1" and r["mode"]=="full" and r["promotion_allowed"] is False
            and proof["exit_code"]==0 and proof["isolation_asserted"] is True and proof["read_only_mounts_unchanged"] is True,
            "needs a verified full research execution receipt")
    pins=proof["declared_sha256"]["inputs"]
    require(proof["outputs_sha256"]["render/relation.json"]==receipt_hash and
            proof["outputs_sha256"]["render/relation.mp4"]==r["output_sha256"] and
            proposal["source_sha256"]==r["sources"]["source"]==pins["source.mp4"]==voice["source_sha256"] and
            proposal["narration_sha256"]==r["sources"]["narration"]==pins["voice.json"]==voice_hash,
            "proposal is not bound to the actual rendered source, narration and receipt")
    n=int(r["output"][0]["nb_frames"])
    require(r["output"][0]["avg_frame_rate"]=="30/1" and r["plan"]["first"]==0 and r["plan"]["stop"]==n,
            "scope does not match full target receipt")
    lanes,t,p,counts=reconstruct(r,n)
    bound=set(pins.values())&set(assets)
    edges,findings=audit(proposal,voice,r["captions"],lanes,t,p,bound)
    return dict(schema=REPORT,kind="verified_execution_receipt_review",promotion_allowed=False,
                status="review_required" if findings else "matched_bound_execution",
                receipt_sha256=receipt_hash,narration_sha256=voice_hash,stage_frame_counts=counts,
                segments=proposal["segments"],boundaries=edges,findings=findings)


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("proposal","receipt","narration","isolation"):
        p.add_argument("--"+k,type=Path,required=True)
    p.add_argument("--asset",type=Path,action="append",default=[])
    a=p.parse_args()
    try:
        r=verify(load(a.proposal),load(a.receipt),load(a.narration),load(a.isolation),
                 {sha(value) for value in a.asset},sha(a.receipt),sha(a.narration))
    except (ValueError,KeyError,IndexError,TypeError,OSError) as exc:
        r=dict(schema=REPORT,kind="verified_execution_receipt_review",promotion_allowed=False,status="unverified",
               findings=[dict(code="receipt_or_proposal_unbound",detail=str(exc))])
    print(json.dumps(r,ensure_ascii=False,indent=2))
    return {"matched_bound_execution":0,"review_required":2,"unverified":3}[r["status"]]


if __name__=="__main__":
    raise SystemExit(main())
