#!/usr/bin/env python3
"""Offline review-case replay. No render, model, publishing, or production gate."""
import argparse
from collections import Counter
from dataclasses import dataclass
import json
from pathlib import Path
import re

from learn_replay_caption import RESPONSE, apply, digest, encode, make_request
from replay_relation_contract import interval, parse, require, sha
from template_emphasis_trial import ADAPTED, MODE, read_director

SCHEMA = "agentfactory.offline-video-review-cases/v1"
PINS = {
    "raw_voice":"cced3d7aa4ee9a1664aad6035029564eb91f3c3ac3da544c3df7ff8b9584cd8b",
    "corrected_voice":"5ff228cca069efc2e59521bb96693d8435169a528ac61b6113d8097ee0952f68",
    "trial_db":"d811d22e0f113f57173f7f241185bd82e85d4d5bcd1ab1a02312583c35072f50",
    "seam_ab":"0e0f6430575fc9d86bb84223b137cb0328ce28a32b2cb5880f65d5f6ae365121",
    "full_seam":"1674ba32a7599f3cf6298d6a6f703726c03c9dcf31d04eca58ec6908d53453e5",
    "caption_verification":"5dd202832d945e6686156ec954c9298e51e0a32e050bd04e3cdb565837eef26e",
}


@dataclass(frozen=True)
class Label:
    id: str
    family: str
    provenance: str
    decision: str
    cause: str
    note: str


# Human labels on one known clip/target. These are not inputs to the gates.
LABELS = [
    Label("historical-host-flash","handoff","historical_render_receipt","block","intermediate_full_host_flash",
          "Old short preview briefly returned to full host inside continuous evidence."),
    Label("historical-intentional-card-entry","handoff","historical_render_receipt","allow","intentional_verified_card_entry",
          "Revised short preview intentionally enters the verified card. It is not a general hard-cut test."),
    Label("recorded-scope","rule_scope","historical_input_guard_replay","allow","allowed_same_topic_revision",
          "Rerun the scoped reader against the previously used immutable SQLite."),
    Label("wrong-topic","rule_scope","synthetic_mutation","block","trial_scope_mismatch",
          "Replace only the requested topic; no new cross-topic production was run."),
    Label("recorded-caption","caption_polarity","historical_input_guard_replay","allow","preserved_negation",
          "Reconstruct the request envelope from frozen corrected text; do not call a model or claim audio verification."),
    Label("drop-negation","caption_polarity","synthetic_mutation","block","negation_removed",
          "Remove the negative marker from the same utterance."),
    Label("equivalent-negation","caption_polarity","synthetic_mutation","allow","preserved_negation",
          "Equivalent Chinese negation marker; keep object, position and assertion."),
    Label("wrong-negated-object","caption_polarity","synthetic_mutation","block","negated_object_changed",
          "Keep the marker but negate the very partition the dated chart actually shows."),
]


def bytes_pinned(path,key):
    path=Path(path)
    require(path.is_file() and path.stat().st_size<=256*1024,f"invalid offline asset: {key}")
    raw=path.read_bytes()
    require(digest(raw)==PINS[key],f"unexpected offline asset digest: {key}")
    return raw


def verdict(decision,cause,**witness):
    return dict(decision=decision,cause=cause,witness=witness)


def score(label,actual):
    """A wrong rejection reason is distinct from an erroneous accept/block."""
    if actual["decision"]=="abstain":
        kind="abstained"
    elif actual["decision"]!=label.decision:
        kind="false_block" if actual["decision"]=="block" else "missed_defect"
    elif actual["cause"]!=label.cause:
        kind="wrong_cause"
    else:
        kind="exact_match"
    return dict(id=label.id,family=label.family,provenance=label.provenance,
                expected=dict(decision=label.decision,cause=label.cause),observed=actual,
                result=kind,note=label.note)


def historical_seam(ab,full,variant):
    require(ab["schema"]=="agentfactory.containment-seam-ab/v1" and
            full["schema"]=="agentfactory.full-containment-seam-proof/v1" and
            ab["isolation_asserted"] is True and full["input_hashes_unchanged"] is True and
            full["reference_not_available"] is True,
            "historical seam receipts are not comparable")
    first,stop=ab["transition_target_frames"]
    require([first,stop]==[full["transition"]["first"],full["transition"]["stop"]] and
            ab["same_stable_card_from_frame"]==stop==full["unchanged_stable_document_start_frame"],
            "historical seam windows differ")
    samples={r["frame"]:r for r in ab["compared_decoded_frame_mae"]}
    frames=[first-4,first-2]
    distances=[samples[f][variant+"_vs_host"] for f in frames]
    require(all(interval(v,0,255) for v in distances),"invalid stored frame evidence")
    witness=dict(frames=frames,host_mae=distances,render_receipt_only=True,
                 stable_card_frame=stop,same_card_endpoint_mae=samples[stop]["new_vs_previous_render"])
    # These bands replay the historical A/B checks. There are only two gap
    # witnesses here; they cannot be used to infer coverage or recall.
    if witness["same_card_endpoint_mae"]>=3:
        return verdict("abstain","unmatched_card_endpoint",**witness)
    if max(distances)<3:
        return verdict("block","intermediate_full_host_flash",**witness)
    if min(distances)>15 and full["transition"]["policy"]=="retain_backing_until_first_verified_card":
        return verdict("allow","intentional_verified_card_entry",**witness)
    return verdict("abstain","ambiguous_gap_evidence",**witness)


def scoped_recipe(db,topic):
    try:
        result=read_director(db,PINS["trial_db"],MODE,"rabbit_debt_explainer","r1",topic,ADAPTED)
    except ValueError as ex:
        error=str(ex)
        return verdict("block","trial_scope_mismatch" if error=="trial scope mismatch" else "other_reader_rejection",
                       gate_reason=error)
    require(result["promotion_allowed"] is False,"reader returned promotion authorization")
    return verdict("allow","allowed_same_topic_revision",db_sha256=PINS["trial_db"],
                   mode=MODE,target_intent=result["authorized_target_intent"])


def caption_replays(raw,fixed,verification):
    original,corrected=parse(raw),parse(fixed)
    require(verification["schema"]=="agentfactory.replay-caption-bare-verification/v1" and
            verification["route"]=="offline_frozen_model_result" and verification["publishable"] is False and
            verification["corrected_voice_sha256"]==digest(fixed) and
            verification["input_sha256"]==original["source_sha256"]==corrected["source_sha256"],
            "frozen corrected captions are not bound to this same input")
    req=make_request(raw)
    q=encode(req)
    stable=[t["text"] for t in corrected["utterances"]]
    witness=[i for i,t in enumerate(stable) if "不是国内和国外各占多少" in t]
    require(len(witness)==1 and len(stable)==len(req["cues"]),"missing unique preserved negative")
    i=witness[0]
    frozen=stable[i]

    def run(replacement):
        texts=stable.copy()
        texts[i]=replacement
        rows=[dict(cue_id=c["cue_id"],text=t,confidence="medium",
                   reason="offline envelope from frozen review or labeled mutation") for c,t in zip(req["cues"],texts)]
        response=encode(dict(schema=RESPONSE,request_sha256=digest(q),result=rows))
        try:
            final,receipt=apply(q,response,raw,"offline_review_case_envelope")
        except ValueError as ex:
            msg=str(ex)
            m=re.fullmatch(r"(q\d{4}): (.+)",msg)
            cause="other_caption_rejection"
            # Existing gate reports a coarse rule group. Because only one
            # supported negation token can differ in these cases, this
            # classification does not claim a generic semantic diagnosis.
            a=frozen.count("不是")+frozen.count("并非")
            b=replacement.count("不是")+replacement.count("并非")
            if m and m[1]==req["cues"][i]["cue_id"]:
                if m[2]=="changed negation, limit or comparison":
                    cause="negation_removed" if b<a else "lexical_negation_mismatch"
                elif m[2]=="changed the dual-read negated object":
                    cause="negated_object_changed"
            return verdict("block",cause,cue_id=m[1] if m else None,
                           gate_reason=m[2] if m else msg)
        require(receipt["audio_verified"] is False and receipt["publishable"] is False,
                "caption guard review promoted a text-only result")
        if replacement==frozen:
            require(encode(final)==fixed,"historical corrected voice replay differs")
        return verdict("allow","preserved_negation" if replacement in (frozen,frozen.replace("不是","并非",1))
                       else "accepted_surface_form",cue_id=req["cues"][i]["cue_id"],
                       full_cues=receipt["cue_count"],audio_verified=False)

    return [
        run(frozen),
        run(frozen.replace("不是","是",1)),
        run(frozen.replace("不是","并非",1)),
        run(frozen.replace("国内和国外","公众和政府内部账户",1)),
    ]


def summarize(results):
    counts=Counter(r["result"] for r in results)
    keys=("exact_match","false_block","missed_defect","wrong_cause","abstained")
    return {"cases":len(results),**{k:counts[k] for k in keys}}


def run(live,unpacked):
    raw=bytes_pinned(live/"raw/voice.json","raw_voice")
    fixed=bytes_pinned(live/"voice.json","corrected_voice")
    db=live/"style.trial.sqlite"
    require(db.is_file() and db.stat().st_size<=256*1024 and sha(db)==PINS["trial_db"],
            "trial snapshot must match the independently pinned SQLite")
    ab=parse(bytes_pinned(unpacked/"7/seam-ab.json","seam_ab"))
    full=parse(bytes_pinned(unpacked/"7/full-seam-verification.json","full_seam"))
    cv=parse(bytes_pinned(unpacked/"1/verification-frozen-full.json","caption_verification"))
    v=[historical_seam(ab,full,"old"),historical_seam(ab,full,"new"),
       scoped_recipe(db,"us_debt_holder_structure"),scoped_recipe(db,"semiconductor_market"),
       *caption_replays(raw,fixed,cv)]
    results=[score(l,r) for l,r in zip(LABELS,v,strict=True)]
    return dict(schema=SCHEMA,role="offline_diagnostic_only",corpus="single_known_synthetic_narration_clip",
                inputs_sha256=PINS,independent_video_or_topic_holdout=False,new_video_tests_run=0,
                production_gate=False,promotion_allowed=False,overall=summarize(results),
                by_provenance={p:summarize([r for r in results if r["provenance"]==p])
                               for p in dict.fromkeys(r["provenance"] for r in results)},
                by_family={p:summarize([r for r in results if r["family"]==p])
                           for p in dict.fromkeys(r["family"] for r in results)},
                results=results)


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--live-inputs",type=Path,required=True,help="restored hashes; never original media")
    p.add_argument("--unpacked-evidence",type=Path,required=True,help="restored small receipts")
    opt=p.parse_args()
    try:
        result=run(opt.live_inputs,opt.unpacked_evidence)
    except (ValueError,KeyError,TypeError,OSError) as ex:
        p.exit(2,"offline review replay could not attest inputs: "+str(ex)+"\n")
    print(json.dumps(result,ensure_ascii=False,indent=2,sort_keys=True))


if __name__=="__main__":
    main()
