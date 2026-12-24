"""Direct host functions for AI screening. No approval or playback credentials."""
import json
import secrets
from pathlib import Path
from final_pull import private_write
from release_verified import checksum
from review_scope import scope


class Precheck:
    def __init__(self, root, cfg):
        self.root = Path(root).resolve(strict=True)
        if self.root.name != "run" or self.root.parent.parent != Path(cfg["private"]).resolve():
            raise ValueError("unknown trial")
        self.cfg = cfg

    def call(self, name, args):
        root = self.root
        state = json.loads((root/"trial.json").read_bytes())
        if state["status"] != "pending_review":
            raise ValueError("not pending")
        pin = checksum(root/"review.mp4")
        if self.cfg["reference_sha256"] != state["reference_sha256"]:
            raise ValueError("wrong template")
        data = json.loads((root/"scope.json").read_bytes())
        rows = scope(root, dict(sha=pin, ms=data["shots"][-1][1]))
        ticket = root/"precheck-request.json"
        report = root/"precheck-result.json"
        from template_direction import review_plan, validate_notes, AXES
        plan = review_plan(data, self.cfg)
        bound = dict(sha256=pin, scope_sha256=state["scope_sha256"],
                     reference_sha256=state["reference_sha256"])
        if name == "video_precheck_next" and not ticket.exists():
            try:
                private_write(ticket, dict(**bound, nonce=secrets.token_hex(24)))
            except FileExistsError:
                pass
        req = json.loads(ticket.read_bytes())
        if any(req[k]!=v for k,v in bound.items()):
            raise ValueError("stale request")
        if name == "video_precheck_next":
            if report.exists():
                result = json.loads(report.read_bytes())
                if result["request"] != req:
                    raise ValueError("stale report")
                return result
            if plan:
                return dict(status="precheck",request=req,shots=rows["shots"],captions=rows["semantics"],
                            direction=plan, axes=AXES)
            return dict(status="precheck", request=req, shots=rows["shots"], captions=rows["semantics"])
        if name != "video_precheck_submit" or args["nonce"] != req["nonce"]:
            raise ValueError("unknown or stale call")
        findings = args["findings"]
        if not isinstance(findings,list):
            raise ValueError("invalid findings")
        notes = args.get("observations", {})
        comparisons = args.get("comparisons", {})
        if plan:
            findings = findings + validate_notes(plan, comparisons)
        if not findings:
            required = {r["id"] for r in rows["shots"]+rows["semantics"]} | {"template","audio","transitions"}
            if (not isinstance(notes,dict) or set(notes)!=required or
                    not all(isinstance(v,str) and v.strip() for v in notes.values())):
                raise ValueError("incomplete observations")
        for f in findings:
            if (type(f["ms"]) is not int or not 0 <= f["ms"] < rows["shots"][-1]["end"]
                    or not all(isinstance(f[k],str) and f[k].strip() for k in ("observed","fix"))):
                raise ValueError("invalid finding")
        result = dict(request=req,comparisons=comparisons,status="needs_revision" if findings else "pending_full_review",observations=notes,evidence="sampled_av",findings=findings)
        private_write(report,result)
        return result
