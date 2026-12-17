"""Build a research narration receipt from two observed recognitions, not a script.
Never add a number or reconstruct prose. Do not certify captions.
"""
from decimal import Decimal, InvalidOperation
import argparse
import json
from pathlib import Path
import re

from replay_relation_contract import sha, require

SCHEMA = "agentfactory.dual-asr-observed-narration/v1"
NUMBER = re.compile(r"[0-9]+(?:\.[0-9]+)?")
AMOUNT = re.compile(r"([0-9]+(?:\.[0-9]+)?)(?:万亿|亿|万)?(?:美元|元)|([0-9]+(?:\.[0-9]+)?)万亿(?=[，。；！？、])")


def normalized(text):
    # Separate an omitted currency unit from a following voiced particle.
    # No letters or numeric tokens are altered.
    return re.sub(r"(?<=万亿)(?=[油由])", "，", text.strip())


def values(expr, text):
    result = set()
    for match in expr.finditer(text):
        if re.search(r"(?:[-−+＋负百千万亿兆点.]|[0-9][,，]|百分之)\s*$",text[:match.start()]):
            continue
        try:
            result.add(Decimal(next(x for x in match.groups() if x is not None)
                               if match.groups() else match[0]))
        except InvalidOperation:
            continue
    return result


def reconcile(first, second, source):
    rows, audit = [], []
    require(first["source_sha256"] == second["source_sha256"] == source, "source mismatch")
    a,b=first["segments"],second["segments"]
    require(len(a)==len(b) and 1<=len(a)<=512,"different cue coverage")
    prior = 0
    for i,(x,y) in enumerate(zip(a,b)):
        require(max(abs(x[k]-y[k]) for k in ("start","end"))<=.001 and
                y.get("whisper")==x["text"],"raw audio cue boundaries disagree")
        a0,b0=[round(x[k]*16000) for k in ("start","end")]
        require(prior <= a0 < b0,"overlapping or nonpositive cue")
        prior=b0
        left,right=map(normalized,(x["text"],y["text"]))
        consensus=values(NUMBER,left)&values(NUMBER,right)
        ranks=[len(values(AMOUNT,t)&consensus) for t in (left,right)]
        choose=0 if ranks[0]>ranks[1] else 1
        text=(left,right)[choose]
        rows.append(dict(text=text,voice_start_sample=a0,voice_end_sample=b0))
        audit.append(dict(cue=i,selected=["primary","alternate"][choose],
            numerals_present_in_both=sorted(str(v) for v in consensus),
            monetary_matches=ranks,caption_status="unverified"))
    return rows,audit


def main():
    p=argparse.ArgumentParser(description=__doc__)
    for k in ("source","primary","alternate","out"):
        p.add_argument("--"+k,type=Path,required=True)
    a=p.parse_args()
    try:
        require(a.out.is_dir() and not any(a.out.iterdir()),"fresh output directory required")
        h=sha(a.source)
        rows,trace=reconcile(json.loads(a.primary.read_bytes()),json.loads(a.alternate.read_bytes()),h)
        receipt=dict(schema=SCHEMA,source_sha256=h,raw_asr_sha256=sha(a.primary),
                     sample_rate=16000,utterances=rows,
                     numeric_consensus=[c['numerals_present_in_both'] for c in trace],
                     asr_readings=[[x["text"],y["text"]] for x,y in
                                   zip(json.loads(a.primary.read_bytes())["segments"],
                                       json.loads(a.alternate.read_bytes())["segments"])])
        (a.out/"voice.json").write_text(json.dumps(receipt,ensure_ascii=False,indent=2)+"\n")
        (a.out/"dual-asr-audit.json").write_text(json.dumps(dict(source=h,primary_sha256=sha(a.primary),
            alternate_sha256=sha(a.alternate),limitations="No manually supplied script. Lexical errors may remain.",
            cues=trace),ensure_ascii=False,indent=2)+"\n")
    except (ValueError,KeyError,TypeError,OSError) as e:
        p.exit(1,f"observations refused: {e}\n")


if __name__=="__main__":
    main()
