#!/usr/bin/env python3
"""Select relevant sourced documents for a source-bound narration, not a cut plan."""
import argparse
import hashlib
from html.parser import HTMLParser
import json
from pathlib import Path
import re
import subprocess

from replay_relation_contract import parse, require, sha

ID = re.compile(r"[a-z0-9][a-z0-9_-]{0,47}")
H = re.compile(r"[a-f0-9]{64}")


class TextMarkup(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.parts=[]
        self.blocked=[]
    def handle_starttag(self, tag, attrs):
        if tag in {"style","script","noscript"}:self.blocked.append(tag)
    def handle_endtag(self, tag):
        if self.blocked and self.blocked[-1]==tag:self.blocked.pop()
    def handle_data(self,text):
        if not self.blocked:self.parts.append(text)


def sources_text(data, purpose):
    if purpose=="text/html":
        p=TextMarkup()
        p.feed(data.decode("utf-8"))
        text=" ".join(p.parts)
    elif purpose=="application/pdf":
        require(data.startswith(b"%PDF-"),"not a PDF document")
        text=subprocess.check_output(["pdftotext","-f","2","-l","2","-","-"], input=data, timeout=8).decode()
    else:
        raise ValueError("unsupported evidence type")
    return " ".join(text.casefold().split())


def verified_catalog(catalog, root):
    require(catalog.get("schema")=="agentfactory.source-document-index/v1","unsupported document catalog")
    values=catalog["documents"]
    require(type(values) is list and 1<=len(values)<=100,"empty or large source catalog")
    found={}
    for doc in values:
        z=doc["id"]
        require(type(z) is str and ID.fullmatch(z) and z not in found,"invalid or duplicate asset ID")
        h=doc["sha256"]
        require(type(h) is str and H.fullmatch(h),"invalid document digest")
        require(type(doc["url"]) is str and doc["url"].startswith("https://"),"missing source URL")
        require(type(doc["label"]) is str and 1<=len(doc["label"])<=48 and doc["label"].isprintable() and
                type(doc["display_fields"]) is list and 1<=len(doc["display_fields"])<=8 and all(
                type(value) is str and 1<=len(value)<=64 and value.isprintable()
                for value in doc["display_fields"]),"invalid evidence presentation text")
        path=(root/h).resolve(strict=True)
        require(path.is_relative_to(root.resolve()) and path.stat().st_size<=8*1024*1024,
                "unsafe document reference")
        raw=path.read_bytes()
        require(hashlib.sha256(raw).hexdigest()==h,"source document digest mismatch")
        normalized=sources_text(raw,doc["type"])
        require(type(doc["witnesses"]) is list and len(doc["witnesses"])>=2 and all(
                type(w) is str and w.strip() and " ".join(w.casefold().split()) in normalized
                for w in doc["witnesses"]),"document excerpt has no authenticated witness")
        for optional in ("collection","publisher"):
            if optional in catalog or optional in doc:
                metadata=doc.get(optional)
                require(type(metadata) is str and 1<=len(metadata)<=48 and metadata.isprintable() and
                        catalog.get(optional)==metadata,"document group identity mismatch")
        groups=doc["concept_groups"]
        require(type(groups) is list and len(groups)>=2 and all(
            type(g) is list and g and all(type(term) is str and len(term.strip())>=2 for term in g) for g in groups),
            "document needs independent search terms")
        require(not any(set(a)&set(b) for i,a in enumerate(groups) for b in groups[i+1:]),
                "one term cannot fulfill two concept groups")
        found[z]=doc
    return found


def select(cues, catalog):
    matches=[]
    for index, cue in enumerate(cues):
        raw=cue["text"]
        current=re.sub(r"\s+","",raw.casefold())
        candidates=[]
        readings=cue.get("asr_readings")
        for key,doc in catalog.items():
            groups=[sorted(t for t in group if t.casefold() in current) for group in doc["concept_groups"]]
            mode="exact_text"
            if not all(groups) and readings is not None:
                from cue_phonetics import keys_match
                groups=[sorted(t for t in group if keys_match(t,readings)) for group in doc["concept_groups"]]
                mode="dual_audio_phonetic"
            if all(groups):
                candidates.append((key,groups,mode))
        if len(candidates)>1:
            matches.append({"cue":index,"status":"ambiguous","candidate_docs":[key for key,_,_ in candidates]})
        elif candidates:
            k,terms,mode=candidates[0]
            doc=catalog[k]
            matches.append(dict(cue=index,status="verified_document_candidate",document_id=k,
                     source_url=doc["url"],document_sha256=doc["sha256"], matched_terms=terms, match_mode=mode,
                     label=doc["label"], display_fields=doc["display_fields"],
                     **{k:doc[k] for k in ("collection","publisher") if k in doc}))
    return matches


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("source","voice","index","documents","out"):
        p.add_argument("--"+k,required=True,type=Path)
    a=p.parse_args()
    try:
        output=a.out.resolve()
        require(not output.is_relative_to(a.documents.resolve()) and all(
                output!=path.resolve() and not (output.exists() and output.samefile(path))
                for path in (a.source,a.voice,a.index)),"output must not overwrite input evidence")
        src=sha(a.source)
        voice=parse(a.voice.read_bytes())
        require(voice.get("source_sha256")==src and
                voice.get("schema")=="agentfactory.approved-synthetic-narration/v1","unbound narration")
        catalog=verified_catalog(parse(a.index.read_bytes()),a.documents)
        result=dict(schema="agentfactory.selected-document-evidence/v1",source_sha256=src,
                    voice_sha256=sha(a.voice),catalog_sha256=sha(a.index),
                    selection=select(voice["utterances"],catalog),
                    scope="source retrieval suggestions, not cue timing, a layout or cut instructions")
        a.out.write_text(json.dumps(result,ensure_ascii=False,indent=2)+"\n",encoding="utf-8")
    except (ValueError,TypeError,KeyError,OSError,subprocess.SubprocessError) as e:
        p.exit(1,f"evidence not selected: {e}\n")


if __name__=="__main__":
    main()
