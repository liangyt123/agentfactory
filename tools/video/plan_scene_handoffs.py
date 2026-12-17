"""Freeze the director's checklist first; check planned transitions before render."""
from pathlib import Path
import json
import math

from check_scene_handoffs import audit, count_frames, fields, load, reconstruct, require, segments, sha

CHECKLIST="agentfactory.frozen-director-checklist/v1"
ENVELOPE="agentfactory.planned-director-lanes/v1"
PREFLIGHT="agentfactory.director-plan-preflight/v1"


def write(path, data):
    with path.open("x",encoding="utf-8") as f:
        json.dump(data,f,ensure_ascii=False,indent=2)
        f.write("\n")


def freeze(proposal_path, output, pins):
    """One immutable checklist from the already authorized target proposal, no extra model."""
    p=load(proposal_path)
    require(p["source_sha256"]==pins["source"] and p["narration_sha256"]==pins["narration"],
            "freeze only for the pinned target and narration")
    n=p["segments"][-1]["frames"][1]
    _,items=segments(p,n)
    d=dict(schema=CHECKLIST,director_kind="deterministic_same_topic_research_adapter",
           source_sha256=pins["source"],narration_sha256=pins["narration"],proposal_sha256=sha(proposal_path),
           target_frame_count=n,scope="research_only",promotion_allowed=False,
           audience_goals=[dict(segment_id=k,audience_goal=s["audience_goal"],claim_ids=s["claim_ids"])
                           for k,s in items.items()],
           must_keep=[dict(stage=b["from"]+"->"+b["to"],frames=b["frames"],claims=b["retain_claim_ids"])
                      for b in p["boundaries"] if b["retain_claim_ids"]],
           permitted_hard_cuts=[dict(stage=b["from"]+"->"+b["to"],frames=b["frames"],reason=b["reason"])
                                for b in p["boundaries"] if b["mode"]=="hard_cut"],
           missing_asset_policy="Keep host only where expressly allowed; required carry or evidence blocks the handoff.",
           proposal=p)
    write(output,d)
    return sha(output)


def select_transition(checklist, expected, containment):
    """Same-topic deterministic director consults target policy; permission is not a mandate."""
    require(sha(checklist)==expected,"director checklist changed before planning")
    policy=load(checklist)
    require(policy["schema"]==CHECKLIST and policy["promotion_allowed"] is False,"unsupported frozen checklist")
    p=policy["proposal"]
    segments(p,policy["target_frame_count"])
    directives=[b for b in p["boundaries"] if b.get("direction")=="end_previous_layer_before_next"]
    applied=containment is not None and containment.plan.get("applied")
    edge=containment.plan["stop"] if applied else None
    matching=[b for b in p["boundaries"] if edge is not None and b["frames"][0]<=edge<b["frames"][1]
              and b["before_state"]=="containment_compare" and b["after_state"]=="document"]
    require(len(matching)<=1,"ambiguous director policy for the verified handoff")
    chosen=matching[0] if matching else None
    require(not directives or (len(directives)==1 and chosen is directives[0]),
            "directed release does not bind to a real same-topic containment edge")
    existing=getattr(containment,"handoff",None)
    decision="leave_preexisting_plan"
    if chosen is not None and chosen.get("direction")=="end_previous_layer_before_next":
        containment.handoff=None
        decision="end_previous_layer_by_explicit_direction"
    elif chosen is not None and chosen["mode"]=="retain":
        decision="preserve_verified_bridge" if existing is not None else "required_bridge_unavailable"
    return dict(checklist_sha256=expected,stage=chosen["from"]+"->"+chosen["to"] if chosen else None,
                editorial_decision=decision,policy_mode=chosen["mode"] if chosen else None,
                previous_verified_bridge=bool(existing),
                selected_verified_bridge=getattr(containment,"handoff",None) is not None)


def ensure_box(box,w,h,caption_top=None):
    require(type(box) in (list,tuple) and len(box)==4 and
            all(type(x) in (int,float) and math.isfinite(x) for x in box),"unclear layout geometry")
    a,b,d,e=box
    multiplier=0.001 if w==h==1 else 0
    require(0<=a<w and 0<=b<h and d>0 and e>0 and
            a+d<=w+multiplier and b+e<=(caption_top or h)+multiplier,"layout leaves its allowed canvas/band")


def geometry(scene,research,canvas,safe_top):
    w,h=canvas
    require(type(w) is int and type(h) is int and type(safe_top) is int and 0<safe_top<h and w>0,
            "invalid render canvas")
    g=dict(canvas=[w,h],caption_safe_top=safe_top)
    if scene.values:
        g["chart_paper_and_zoom"]={k:scene.a[k] for k in ("box","paper_box","zoom_box")}
        for box in g["chart_paper_and_zoom"].values(): ensure_box(box,1,1)
    if scene.documents is not None and scene.documents.receipt["groups"]:
        d=scene.documents.receipt
        g["document"]={k:d[k] for k in ("slot_px","context_px")}
        for box in g["document"].values(): ensure_box(box,w,h,safe_top)
    if research is not None and research.plan.get("asset"):
        m=research.plan["shots"][2]["overlay"]["xywh"]
        ensure_box(m,1,1)
        a,b,d,e=(round(x*s) for x,s in zip(m,(w,h,w,h)))
        require(abs(e-d)<=1,"inset aspect does not create a circle")
        ensure_box([a,b,d,e],w,h,safe_top)
        g["opening_inset_native_xywh"]=[a,b,d,e]
    if research is not None and research.trial["accepted"]:
        o=research.trial["director_receipt"]["operation"]
        for r in o["rails"]:
            ensure_box(r["box"],1,1)
            require(round((r["box"][1]+r["box"][3])*h)<=safe_top,
                    "emphasis crosses into the regular-caption band")
        require(0<round(o["anchor_y"]*h)<safe_top,"emphasis anchor outside its safe zone")
        g["emphasis_rails"]=[r["box"] for r in o["rails"]]
    return g


def failed(out, code, detail, *, freeze_digest=None):
    result=dict(schema=PREFLIGHT,scope="planned not executed",status="blocked",promotion_allowed=False,
                render_started=False,director_checklist_sha256=freeze_digest,
                findings=[dict(stage="input_or_plan_binding",frames=None,root_cause=detail,
                               director_action="Verify the input and preserve intended states before rendering.",
                               code=code,severity="block")])
    write(out/"director-preflight.json",result)
    return None,result


def prepare(*,out,checklist,expected,source_hashes,source_paths,voice,cues,scene,research,containment,
            source_frames,asset_paths,canvas,safe_top,director_choice):
    try:
        require(expected==sha(checklist)==director_choice["checklist_sha256"],
                "director checklist hash changed before preflight")
        draft=load(checklist)
        require(draft["schema"]==CHECKLIST and draft["promotion_allowed"] is False
                and draft["source_sha256"]==source_hashes["source"]==voice["source_sha256"]
                and draft["narration_sha256"]==source_hashes["narration"]
                and draft["target_frame_count"]==source_frames,"prepared director target does not match frozen checklist")
        proposal=draft["proposal"]
        fields(proposal,"schema source_sha256 narration_sha256 segments claims boundaries","proposal")
        require(proposal["source_sha256"]==draft["source_sha256"]
                and proposal["narration_sha256"]==draft["narration_sha256"],"embedded proposal changed its target")
        require(all(sha(source_paths[k])==v for k,v in source_hashes.items()),"prepared input changed")
        assets={sha(p) for p in asset_paths if p.is_file() and not p.is_symlink()}
        g=geometry(scene,research,canvas,safe_top)
        ct=None
        if containment is not None and containment.plan["applied"]:
            ct=containment.plan.copy()
            handoff=getattr(containment,"handoff",None)
            if handoff is not None:
                ct["document_handoff"]=handoff
        obj=dict(sources=source_hashes,plan=scene.plan,values=scene.values,
                 documents=scene.documents.receipt if scene.documents is not None else None,
                 research_combination=research.receipt if research is not None else {},
                 containment_research=ct)
        lanes,clock,proof,n=reconstruct(obj,source_frames,execution=False)
        a,b=(scene.plan[k] for k in ("first","stop"))
        require(type(a) is int and type(b) is int and 0<=a<b<=source_frames,"selection outside prepared source")
        planned=dict(schema=ENVELOPE,kind="planned_only",render_started=False,promotion_allowed=False,
                     director_checklist_sha256=expected,director_choice=director_choice,source_hashes=source_hashes,
                     bound_assets_sha256=sorted(assets),selected_output_frames=[a,b],
                     planned_source_lanes=lanes,planned_full_lane_counts=n,
                     planned_output_lane_counts=count_frames(clock[a:b]),geometry=g)
        write(out/"director-plan.json",planned)
        checked,findings=audit(proposal,voice,cues,lanes,clock,proof,assets)
        result=dict(schema=PREFLIGHT,status="blocked" if findings else "allow_research_render",
                    scope="planned not executed",render_started=False,promotion_allowed=False,
                    planned_envelope_sha256=sha(out/"director-plan.json"),director_checklist_sha256=expected,
                    findings=findings,boundaries=checked,
                    pending_visual_review=["rendered image readability and subjective rhythm are not checked before encoding"])
    except (ValueError,KeyError,IndexError,TypeError,OSError) as exc:
        return failed(out,"unbound_checklist_plan_or_geometry",str(exc),freeze_digest=expected)
    write(out/"director-preflight.json",result)
    return planned,result
