#!/usr/bin/env python3
"""Require full text correction before the existing reference-free render."""
import argparse
from pathlib import Path
import re
import subprocess
import sys

from replay_relation_contract import require, sha

HERE=Path(__file__).resolve().parent
CODES=("infer_replay_relation.py","replay_relation.py","replay_relation_contract.py",
       "replay_relation_documents.py","select_document_evidence.py","cue_phonetics.py","caption_quality.py")


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("source","voice","evidence","db","out"):
        p.add_argument("--"+k,type=Path,required=True)
    for k in ("request","index","runtime-prefix"):
        p.add_argument("--"+k,type=Path)
    p.add_argument("--publisher",required=True)
    p.add_argument("--dataset",required=True)
    p.add_argument("--deny-sha",action="append",required=True)
    p.add_argument("--document-input",action="append",default=[])
    p.add_argument("--context",default="")
    p.add_argument("--model")
    p.add_argument("--local-timeout",type=int,default=240)
    modes=p.add_mutually_exclusive_group(required=True)
    modes.add_argument("--local-endpoint")
    modes.add_argument("--response",type=Path)
    modes.add_argument("--frozen-response",type=Path)
    p.add_argument("--preview",action="store_true",help="explicitly authorize an audio-unverified caption preview")
    a=p.parse_args()
    try:
        require(a.preview,"caption output is preview-only; independent audio review is still required")
        require(a.out.is_dir() and not any(a.out.iterdir()),"fresh output directory required")
        require(all(re.fullmatch("[a-f0-9]{64}",h) for h in a.deny_sha), "bad forbidden reference hash")
        require(sha(a.source) not in a.deny_sha, "source is the forbidden reference, not the bare narration")
        require((a.index is None)==(not a.document_input),"catalog and document inputs must be supplied together")
        require(not a.local_endpoint or a.model,"local correction requires an explicit model")
        require(not a.response or a.request,
                "an external response requires the exact issued request from prepare")
        cap=a.out/"caption"
        cap.mkdir()
        prep=a.out/"request"
        py=[sys.executable,"-B"]
        tool=py+[str(HERE/"learn_replay_caption.py")]
        flags=["--voice",str(a.voice),"--source",str(a.source)]
        if a.request:
            request=a.request
        else:
            prep.mkdir()
            subprocess.run(tool+["prepare",*flags,"--context",a.context,"--out",str(prep)],check=True)
            request=prep/"request.json"
        flags+=["--request",str(request),"--out",str(cap)]
        if a.local_endpoint:
            cmd=["local",*flags,"--endpoint",a.local_endpoint,"--model",a.model,"--local-timeout",str(a.local_timeout)]
        elif a.frozen_response:
            cmd=["frozen",*flags,"--response",str(a.frozen_response)]
        else:
            cmd=["apply",*flags,"--response",str(a.response)]
        subprocess.run(tool+cmd,check=True)
        cut=a.out/"preview"
        launch=py+[str(HERE/"run_reference_free.py"),"--main","infer_replay_relation.py"]
        if a.runtime_prefix:
            launch+=["--runtime-prefix",str(a.runtime_prefix)]
        for name in CODES:
            launch+=["--code",f"{name}={HERE/name}"]
        for k,v in (("source.mp4",a.source),("voice.json",cap/"voice.json"),
                    ("evidence.json",a.evidence),("recipe.db",a.db)):
            launch+=["--input",f"{k}={v}"]
        for digest in a.deny_sha:launch+=["--deny-sha",digest]
        if a.index:
            launch+=["--input",f"index.json={a.index}"]
        for mapping in a.document_input:launch+=["--input",mapping]
        launch+=["--out",str(cut),"--","--source","/in/source.mp4","--narration","/in/voice.json",
                 "--evidence","/in/evidence.json","--db","/in/recipe.db","--out","/out",
                 "--publisher",a.publisher,"--dataset",a.dataset,"--full","--allow-unverified-caption-preview"]
        if a.index:launch+=["--index","/in/index.json","--documents","/in"]
        subprocess.run(launch,check=True)
    except (ValueError,OSError,subprocess.CalledProcessError) as e:
        p.exit(1,f"reference-free caption preview stopped: {e}\n")


if __name__=="__main__":
    main()
