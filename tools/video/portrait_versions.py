"""Only source-reviewed versions may affect production. Never load user-supplied catalogs."""
import json
import re
from pathlib import Path
from portrait_dimensions import STAMP, AXES, unique
from skillopt_host_decision import digest

CATALOG=Path(__file__).with_name("portrait-versions.json")
# Only deterministic structural failures can propose a reusable director change.
ROUTES={"plan must cover all captions":"layer_subtitle","unbound word emphasis":"sync_voice_subtitle",
        "invalid title":"layer_layout","unsupported layout":"layer_layout"}


def sha(text):
    return digest(text.encode())


def check(value):
    if not isinstance(value,str) or not re.fullmatch("[a-f0-9]{64}",value):
        raise ValueError("invalid version digest")
    return value


def validate(row,parent):
    axis=row["axis"]
    text=row["addition"]
    if (axis not in ROUTES.values() or axis not in AXES or row["registry"]!=STAMP
            or row["parent"]!=sha(parent) or not isinstance(text,str) or text!=text.strip()
            or not 5<=len(text)<=800 or re.search(r"(?m)^\s*---|https?://|[<>`]",text)):
        raise ValueError("invalid dimension version")
    candidate=parent+"\n\n"+text+"\n"
    if sha(candidate)!=row["candidate"] or sha(candidate.strip())!=row["version"]:
        raise ValueError("candidate differs from reviewed version")
    check(row["reference"])
    check(row["job"])
    if not isinstance(row["reviewer"],str) or not row["reviewer"].strip():
        raise ValueError("independent review required")
    cases=row["evidence"]
    if set(cases)!={"failure","good","nontrigger","holdout"}:
        raise ValueError("missing validation controls")
    inputs={row["reference"]}
    receipts=set()
    for kind,r in cases.items():
        source=check(r["input"])
        if (source in inputs or r["baseline_ok"] is not (kind!="failure") or r["candidate_ok"] is not True
                or r["regressions"]!=[] or type(r["elapsed_ms"])!=int or r["elapsed_ms"]<=0
                or (r["tokens"] is not None and (type(r["tokens"])!=int or r["tokens"]<0))):
            raise ValueError("invalid validation result")
        inputs.add(source)
        receipts.add(check(r["receipt"]))
    media=cases["holdout"]
    receipts.update(check(media[k]) for k in ("movie","acceptance"))
    if len(receipts)!=6 or receipts & inputs:
        raise ValueError("reused validation evidence")
    return candidate.strip()


def resolve(base,reference):
    doc=json.loads(CATALOG.read_bytes(),object_pairs_hook=unique)
    if doc["schema"]!=1 or not isinstance(doc["active"],dict) or not isinstance(doc["versions"],list):
        raise ValueError("invalid approved versions")
    versions={}
    for row in doc["versions"]:
        pin=row["reference"]
        chain=versions.setdefault(pin,{sha(base):base})
        if row["parent"] not in chain:
            raise ValueError("unknown rollback target")
        skill=validate(row,chain[row["parent"]])
        if sha(skill) in chain:
            raise ValueError("duplicate version")
        chain[sha(skill)]=skill
    for pin,version in doc["active"].items():
        if version not in versions.get(pin,{}):
            raise ValueError("unapproved director selection")
    if reference not in doc["active"]:
        return base
    return versions[reference][doc["active"][reference]]


def draft(root):
    """Prepare a non-active review record from a completed private SkillOpt job."""
    from skillopt_host_decision import read_packet
    from template_direction import digest as key
    root=Path(root).resolve(strict=True)
    marker=json.loads(read_packet(root/"failure.json"))
    receipt=json.loads(read_packet(root/"outcome.json"))
    base=read_packet(root/"baseline.md").decode()
    proposal=read_packet(root/"candidate.md").decode()
    pin=check(marker["reference_sha256"])
    current=resolve(CATALOG.with_name("portrait-director.md").read_text().strip(),pin)
    if (marker["schema"]!="portrait-plan-rejection/v2" or marker["registry"]!=STAMP
            or key(marker)!=root.name or marker["axis"]!=ROUTES[marker["error"]]
            or marker["baseline_sha256"]!=sha(base) or base!=current
            or receipt["status"]!="awaiting_independent_validation"
            or receipt["candidate_sha256"]!=sha(proposal) or not proposal.startswith(base+"\n\n")
            or any(receipt[k+"_sha256"]!=digest(read_packet(root/"reflection"/(k+".json")))
                   for k in ("request","response"))):
        raise ValueError("stale candidate evidence")
    return dict(reference=pin,axis=marker["axis"],job=root.name,registry=STAMP,
                parent=sha(base),candidate=sha(proposal),version=sha(proposal.strip()),addition=proposal[len(base):].strip(),
                reviewer=None,evidence={k:None for k in ("failure","good","nontrigger","holdout")})


if __name__=="__main__":
    import argparse
    parser=argparse.ArgumentParser()
    parser.add_argument("--draft",type=Path)
    args=parser.parse_args()
    if args.draft:
        print(json.dumps(draft(args.draft),ensure_ascii=False,indent=2))
    else:
        resolve(CATALOG.with_name("portrait-director.md").read_text().strip(),None)
        print("Director version catalog validated")
