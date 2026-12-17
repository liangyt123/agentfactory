#!/usr/bin/env python3
"""Discover an exact two-part relation in trusted structured evidence and speech.

This narrow language/data adapter selects an executable research rule from
SQLite. It uses no template media or supplied target edit plan and abstains
on unsupported, ungrounded or ambiguous relations.
"""
import argparse
from contextlib import closing
from decimal import Decimal, InvalidOperation
from itertools import combinations
import datetime
import json
from pathlib import Path
import re
import sqlite3
import subprocess
import sys

from replay_relation_contract import (amount_is_corroborated, RMB_UNITS, USD_UNITS, isolated_observation, matched,
                                      nonmonetary, parse, read_recipe, require, sha)

FIRST_PART = re.compile(r"其中|分为|包括|第一部分|一部分")
NEXT_PART = re.compile(r"另外|另一|其余|剩下|余下|第二部分")
ROLE_LABEL = re.compile(r"(?:由|属于|归)([\u4e00-\u9fff]{2,14}?)(?:持有|承担|所有|管理)?[。！？；]?$")


def derive_label(cue, quote, fallback, part):
    if part:
        tail = cue.partition(quote)[2].lstrip("，、： ")
        match = ROLE_LABEL.search(tail)
        if match:
            label=match[1]
            ending = next((suffix for suffix in ("持有","承担","所有","管理") if suffix in tail), "")
            if ending and len(label+ending)<=14:
                label+=ending
            return label
    else:
        text=cue.partition(quote)[0].rsplit("，",1)[-1].strip()
        text=re.sub(r"(?:大约|约为|约|达到|是)$","",text)
        if 2<=len(text)<=14 and re.fullmatch(r"[\u4e00-\u9fff]+",text):
            return text
    return fallback


# Aliases translate exact publisher field labels; this does not choose
# fields or cuts. Unrecognized labels stay neutral rather than invented.
SOURCE_LABEL_ZH = {
    "Total Public Debt Outstanding": "美国国债余额",
    "Debt Held by the Public": "公众持有",
    "Intragovernmental Holdings": "政府内部账户持有",
}


def grounded_labels(meta, fields):
    official=meta.get("labels",{})
    return [SOURCE_LABEL_ZH.get(official.get(k),generic)
            for k,generic in zip(fields,("合计","分项一","分项二"))]


def find_relation(voice, evidence, publisher, dataset, hashes, document_scope=False):
    require(voice.get("source_sha256")==hashes["source"],"narration is not bound to bare media")
    require(voice.get("schema") in ("agentfactory.approved-synthetic-narration/v1", "agentfactory.dual-asr-observed-narration/v1"),"unsupported narration receipt")
    items=voice.get("utterances")
    require(type(items) is list and (1 if document_scope else 5)<=len(items)<=512 and all(
        isinstance(i,dict) and type(i.get("text")) is str for i in items),"invalid narration cues")
    cues=[{"text":i["text"]} for i in items]
    meta=evidence["meta"]
    types=meta["dataTypes"]
    formats=meta.get("dataFormats",{})
    dates=[k for k,v in types.items() if v=="DATE"]
    rows=evidence["data"]
    require(len(dates)==1 and type(rows) is list and len(rows)==1 and type(rows[0]) is dict,
            "expected one date field and one trusted evidence row")
    date_key=dates[0]
    day=datetime.date.fromisoformat(rows[0][date_key]).isoformat()
    fields={}
    for name, kind in types.items():
        if kind!="CURRENCY" or name not in rows[0]:
            continue
        val=Decimal(str(rows[0][name]))
        if val.is_finite() and 0<val<Decimal(10**21):
            fields[name]=val
    require(3<=len(fields)<=40,"expected 3–40 positive comparable currency fields")
    if document_scope and nonmonetary(voice):
        # This is NOT a keep-host decision. The second operator still has
        # to validate its source catalog, checksums, intent and applicability.
        return dict(schema="relation-document-scope/v1", relation="none",
                    **{k+"_sha256": v for k,v in hashes.items()}), dict(
                    cue_ordinals=[], source_columns=[], decision="evaluate_documents",
                    cue_guard="no monetary observation")
    possible=[]
    details=[]
    for trio in combinations(fields,3):
        total,*parts=sorted(trio,key=lambda name:(-fields[name],name))
        if fields[total] != fields[parts[0]]+fields[parts[1]]:
            continue
        fmt=[str(formats.get(x,"")) for x in (total,*parts)]
        units=USD_UNITS if all(x.startswith("$") for x in fmt) else (
                    RMB_UNITS if all(x.startswith(("¥","￥")) for x in fmt) else ())
        for unit,scale in units:
            found={}
            for name in (total,*parts):
                try:
                    hit=matched(cues,fields[name]/scale,unit)
                    if not amount_is_corroborated(voice, hit[0], hit[1]):
                        break
                    found[name]=hit
                except (ValueError,InvalidOperation):
                    break
            if len(found)!=3:
                continue
            part_order=sorted(parts,key=lambda name:found[name][0])
            ordered=[total,*part_order]
            index=[found[n][0] for n in ordered]
            a=index[0]
            if not (1<=a and a+3<len(cues) and index==list(range(a,a+3))):
                continue
            # Mere consecutive numbers do not qualify: explicit inclusion and
            # a contrasting second part must accompany the exact source equation.
            if not FIRST_PART.search(cues[index[1]]["text"]) or not NEXT_PART.search(cues[index[2]]["text"]):
                continue
            labels=[derive_label(cues[i]["text"],found[n][2],fallback,j>0)
                    for j,(n,i,fallback) in enumerate(zip(
                        ordered,index,("合计","分项一","分项二")))]
            if voice.get("schema") == "agentfactory.dual-asr-observed-narration/v1":
                labels=grounded_labels(meta, ordered)  # Source labels, not unverified spoken names.
            require(len(set(labels))==3,"ambiguous caption labels")
            chosen=[dict(field=k,label=v) for k,v in zip(ordered,labels)]
            possible.append(dict(schema="relation-facts/v1",
                **{k+"_sha256":v for k,v in hashes.items()},publisher=publisher,dataset=dataset,
                date_field=date_key,as_of=day,relation="part_whole",scale=scale,unit=unit,
                total=chosen[0],parts=chosen[1:]))
            details.append(dict(cue_ordinals=index,source_columns=ordered,currency_unit=unit,
                cue_guard="exact source equation with spoken inclusion and contrast"))
    if not possible:
        single = isolated_observation(voice, evidence)
        if single is not None:
            facts = dict(schema="relation-keep-host/v1", relation="none", observed=single,
                         **{k+"_sha256": v for k,v in hashes.items()})
            return facts, dict(cue_ordinals=[single["cue"]], source_columns=[single["field"]],
                               cue_guard="one sourced monetary mention, no relational language",
                               decision="keep_host")
    require(len(possible)==1,
            "no uniquely supported relation (retain host or hand off for review)")
    return possible[0],details[0]


def select_compatible_rule(db_path, relation):
    with closing(sqlite3.connect(db_path.resolve(strict=True).as_uri()+"?mode=ro&immutable=1",uri=True)) as db:
        db.execute("PRAGMA trusted_schema=OFF")
        db.execute("PRAGMA query_only=ON")
        require(db.execute("SELECT type FROM sqlite_schema WHERE name='learned_recipe'").fetchall()
                == [("table",)],"missing learned recipe table")
        ids=db.execute("SELECT id FROM learned_recipe ORDER BY id LIMIT 100").fetchall()
    require(len(ids)<100,"too many candidate rules")
    valid=[]
    for (key,) in ids:
        # Validate only implemented operators; never run an arbitrary SQLite action.
        if key!="compare_full":
            continue
        rec,h=read_recipe(db_path,key)
        if relation in rec["condition"]["relations"]:
            valid.append((key,h))
    require(len(valid)==1,"no unique validated recipe matches the inferred relation")
    return valid[0]


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("source","narration","evidence","db","out"):
        p.add_argument("--"+k,required=True,type=Path)
    p.add_argument("--publisher",required=True)
    p.add_argument("--allow-unverified-caption-preview",action="store_true")
    p.add_argument("--index", type=Path, help="optional verified source-document catalog")
    p.add_argument("--documents", type=Path, help="digest-addressed source files")
    p.add_argument("--research-opening-assets", type=Path)
    p.add_argument("--research-opening-dir", type=Path)
    p.add_argument("--research-target-words", type=Path)
    p.add_argument("--research-containment",action="store_true")
    p.add_argument("--research-handoff-proposal",type=Path,
                   help="opt-in target checklist frozen before same-topic planning")
    p.add_argument("--research-handoff-asset",action="append",type=Path,default=[])
    p.add_argument("--research-handoff-plan-only",action="store_true")
    p.add_argument("--research-emphasis-db", type=Path)
    p.add_argument("--research-emphasis-db-sha")
    p.add_argument("--research-emphasis-scope",help="MODE:TEMPLATE:REVISION:TOPIC; research only")
    p.add_argument("--dataset",required=True)
    scope = p.add_mutually_exclusive_group()
    scope.add_argument("--pilot",action="store_true")
    scope.add_argument("--full",action="store_true")
    scope.add_argument("--review-frames", help="source START:STOP, applies after automatic planning")
    a=p.parse_args()
    try:
        require(a.out.is_dir() and not any(a.out.iterdir()), "fresh isolated output directory required")
        require((a.index is None) == (a.documents is None), "index and sources must be supplied together")
        hashes={k:sha(getattr(a,k)) for k in ("source","narration","evidence")}
        voice=parse(a.narration.read_bytes())
        from caption_quality import preview_allowed
        preview_allowed(voice,a.allow_unverified_caption_preview)
        checklist,checklist_sha=None,None
        require(a.research_handoff_proposal is not None or not (a.research_handoff_asset or a.research_handoff_plan_only),
                "asset pins require a research checklist")
        if a.research_handoff_proposal is not None:
            from plan_scene_handoffs import failed, freeze
            checklist=a.out/"director-checklist.json"
            try:
                checklist_sha=freeze(a.research_handoff_proposal,checklist,hashes)
            except (ValueError,KeyError,TypeError,IndexError,OSError) as exc:
                failed(a.out,"director_checklist_unbound",str(exc))
                return 2
        facts,trace=find_relation(voice,parse(a.evidence.read_bytes()),
                                  a.publisher,a.dataset,hashes,document_scope=a.index is not None)
        # A no-op is a decision by a present rule, not a missing rule.
        expected = "part_whole" if facts["relation"] == "none" else facts["relation"]
        key,h=select_compatible_rule(a.db,expected)
        factfile=a.out/"inferred-facts.json"
        factfile.write_text(json.dumps(facts,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
        trace.update(schema="agentfactory.replay-relation-inference/v1",mode="automatic_narrow_adapter",
                     source_inputs_sha256=hashes,sqlite_sha256=sha(a.db),recipe_id=key,
                     recipe_sha256=h,inferred_facts_sha256=sha(factfile),
                     limitation="language guards and arithmetic matcher are adapter code; no ASR certification or style approval")
        if checklist is not None:
            trace.update(director_checklist_sha256=checklist_sha,checklist_frozen_before_inference=True,
                         director_kind="deterministic_same_topic_research_adapter")
        (a.out/"inference.json").write_text(json.dumps(trace,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
        render_dir = a.out/"render"
        render_dir.mkdir()
        cmd=[sys.executable,"-B",str(Path(__file__).with_name("replay_relation.py"))]
        for k,v in (("source",a.source),("narration",a.narration),("evidence",a.evidence),("facts",factfile),
                    ("db",a.db),("id",key),("out",render_dir)):
            cmd+=["--"+k,str(v)]
        if a.allow_unverified_caption_preview:
            cmd.append("--allow-unverified-caption-preview")
        if a.index is not None:
            cmd += ["--index", str(a.index), "--documents", str(a.documents)]
        for k in ("research-opening-assets","research-opening-dir","research-target-words",
                  "research-emphasis-db","research-emphasis-db-sha","research-emphasis-scope"):
            x=getattr(a,k.replace("-","_"))
            if x is not None:
                cmd += ["--"+k,str(x)]
        if a.research_containment:
            cmd += ["--research-containment"]
        if checklist is not None:
            cmd += ["--research-handoff-checklist",str(checklist),
                    "--research-handoff-checklist-sha",checklist_sha]
            for path in a.research_handoff_asset:
                cmd += ["--research-handoff-asset",str(path)]
            if a.research_handoff_plan_only:
                cmd += ["--research-handoff-plan-only"]
        if a.review_frames is not None:
            cmd += ["--review-frames", a.review_frames]
        elif a.full:
            cmd.append("--full")
        elif a.pilot:
            cmd.append("--pilot")
        return subprocess.call(cmd)
    except (ValueError,KeyError,TypeError,OSError,sqlite3.Error,InvalidOperation) as exc:
        p.exit(1,f"automatic relation not approved: {exc}\n")


if __name__=="__main__":
    raise SystemExit(main())
