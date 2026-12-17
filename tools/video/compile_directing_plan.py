#!/usr/bin/env python3
"""Compile supplied semantic cues and a SQLite rulebook into a storyboard.

This creates an offline proposal. It does not infer semantic cues from speech,
select an image based on its content, or approve a candidate for production.
"""
import argparse
import json
from pathlib import Path
import sqlite3

from check_directing_plan import (
    PURPOSES, check_plan, fields, identifier, load_rulebook, require, simple_ids,
    strict_json,
)


def compile_plan(request, rules):
    fields(request, "schema template_sha256 input_sha256 duration_frames cues assets beats", "request")
    require(request["schema"] == "agentfactory.semantic-beats/v1", "unsupported request schema")
    require(type(request["assets"]) is list and type(request["beats"]) is list and request["beats"],
            "assets and beats must be lists with at least one beat")
    declared = set()
    for a in request["assets"]:
        fields(a, "id kind sha256", "asset")
        require(identifier(a["id"]) and a["id"] not in declared, "invalid or duplicate asset ID")
        declared.add(a["id"])
    prev_obj, prev_layers = "", {}
    # Independently track the identity of a story object for its entire
    # appearance, even if an intervening shot returns to the presenter.
    identities = {}
    shots, asset_requests = [], []
    for beat in request["beats"]:
        fields(beat, "start end cue purpose explains object primary_asset change retire", "beat")
        a, b, cue, purpose, why, obj, primary, delta, retire = (beat[k] for k in (
            "start","end","cue","purpose","explains","object","primary_asset","change","retire"))
        for text in (purpose,why,obj,primary):
            require(type(text) is str, "beat description or identity is not a string")
        require(type(delta) is dict and all(identifier(k) and identifier(v) for k,v in delta.items()),
                "invalid layer changes")
        retire = simple_ids(retire,"retire")
        require(not (retire & delta.keys()) and "identity" not in retire,
                "cannot retire and set the same layer or drop identity mid-object")
        out=dict(start=a,end=b,cue=cue,mode="keep_host",purpose="",explains="",object="",
                 keep=[],update={},asset_id="")
        if purpose == "none":
            require(not (why or obj or primary or delta or retire), "host cue cannot hide storyboard changes")
            prev_obj, prev_layers = "", {}
            shots.append(out)
            continue
        require(purpose in PURPOSES and why.strip() and identifier(obj),
                "evidence beat must state a supported explanatory purpose and object")
        out.update(mode="show",purpose=purpose,explains=why,object=obj)
        known_identity = identities.get(obj)
        if "identity" in delta:
            require(known_identity is None or known_identity==delta["identity"],
                    "story object identity changed without a new object ID")
            identities[obj]=delta["identity"]
        desired_identity = identities.get(obj)
        requested = set(delta.values()) | ({primary} if primary else set())
        if desired_identity is not None:
            requested.add(desired_identity)
        if not primary or requested-declared:
            missing = sorted(requested-declared)
            asset_requests.append(dict(cue=cue,object=obj,purpose=purpose,explains=why,
                                missing_asset_ids=missing, needs_primary_assignment=not bool(primary)))
            out["mode"]="source_missing"
            prev_obj,prev_layers="",{}
            shots.append(out)
            continue
        if obj != prev_obj:
            require(not retire,"cannot retire a layer from a different or absent object")
            delta=delta.copy()
            if known_identity is not None:
                delta.setdefault("identity",known_identity)
            require("identity" in delta,"new object requires an identity layer")
            active={}
        else:
            require("identity" not in delta and retire <= prev_layers.keys(),
                    "same object cannot replace identity or retire an absent layer")
            active={k:v for k,v in prev_layers.items() if k not in retire and k not in delta}
        out.update(keep=sorted(active),update=delta,asset_id=primary)
        prev_obj,prev_layers=obj,active|delta
        shots.append(out)
    plan={k:request[k] for k in ("template_sha256","input_sha256","duration_frames","cues","assets")}
    plan.update(schema="agentfactory.directing-plan/v1",rule_digests=rules,shots=shots)
    result=check_plan(plan,rules)
    return plan, dict(result,asset_requests=asset_requests)


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--db",required=True,type=Path)
    p.add_argument("--beats",required=True,type=Path)
    p.add_argument("--out",required=True,type=Path)
    a=p.parse_args()
    try:
        for item in (a.db,a.beats):
            require(item.resolve()!=a.out.resolve() and not (a.out.exists() and item.samefile(a.out)),
                    "output must not overwrite an input")
        req=strict_json(a.beats.read_text(encoding="utf-8"))
        require(type(req) is dict,"request must be an object")
        with sqlite3.connect(a.db.resolve().as_uri()+"?mode=ro",uri=True) as c:
            rules=load_rulebook(c,req.get("template_sha256"))
        plan,result=compile_plan(req,rules)
        a.out.write_text(json.dumps(plan,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
        print(json.dumps(result,ensure_ascii=False,sort_keys=True))
        return 2 if result["blocked"] else 0
    except (ValueError,OSError,sqlite3.Error) as e:
        p.exit(1,f"rejected: {e}\n")


if __name__=="__main__":
    raise SystemExit(main())
