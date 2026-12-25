"""Private, byte-preserving export of one completed video_result. No render fallback."""

from pathlib import Path
import hashlib, json, os, re, shutil, tempfile
from delivery_gate import validate_delivery


def checksum(file):
    if file.is_symlink() or not file.is_file():
        raise ValueError("missing or linked evidence")
    with file.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def verify_batches(root, verdict, visual):
    if verdict["manifest"] != checksum(root / "visual.json"):
        raise ValueError("manifest changed")
    for n, (batch, receipt) in enumerate(
        zip(verdict["batches"], verdict["receipts"], strict=True)
    ):
        identifier = receipt["decision_id"]
        if not re.fullmatch(r"[0-9]+-auto-visual-review", identifier):
            raise ValueError("invalid review identifier")
        folder = root / "decisions" / identifier
        if (
            folder.is_symlink()
            or folder.resolve().parent != root.resolve() / "decisions"
        ):
            raise ValueError("unauthorized decision path")
        for key in ("request", "response"):
            if checksum(folder / (key + ".json")) != receipt[key + "_sha256"]:
                raise ValueError("changed review packet")
        request = json.loads((folder / "request.json").read_bytes())
        response = json.loads((folder / "response.json").read_bytes())
        expected = visual["sheets"][15 * n : 15 * n + 16]
        if (
            request["id"] != identifier
            or request["purpose"] != "auto-visual-review"
            or "manifest " + verdict["manifest"] + "." not in request["prompt"]
            or [x["sha256"] for x in request["attachments"]] != expected
            or response["request_sha256"] != receipt["request_sha256"]
            or response["result"] != batch
            or response["reviewer"] != receipt["reviewer"]
            or receipt["replayed"]
            or batch["status"] != "accept"
        ):
            raise ValueError("unbound visual verdict")


def verify_frozen(root,pin,profile_digest):
    import sqlite3
    from contextlib import closing
    from portrait_recut import template
    from template_direction import digest
    dbfile=root/"portrait.sqlite"
    file=root/"portrait.json"
    if not file.is_file() or not dbfile.is_file() or file.is_symlink() or dbfile.is_symlink():
        raise ValueError("missing frozen template")
    profile,_=template(dict(profile=str(file),portrait_db=str(dbfile),reference_sha256=pin))
    verdict=profile.get("verification",{})
    if digest(profile)!=profile_digest or verdict.get("ok") is not True:
        raise ValueError("unverified portrait template")
    with closing(sqlite3.connect(dbfile.as_uri()+"?mode=ro",uri=True)) as db:
        bound=db.execute("select profile_digest from learned_profile where pin=?",(pin,)).fetchone()
        records=db.execute("select result from decisions where purpose='template_learning_verify'").fetchall()
        if bound!=(profile_digest,) or not any(json.loads(row[0])==verdict for row in records):
            raise ValueError("missing independent template verification")


def check_portrait(movie,result,formal):
    scope=movie.parent/"scope.json"
    if not scope.exists():
        scope=movie.with_suffix(".scope.json")
    if not scope.exists():
        return
    data=json.loads(scope.read_bytes())
    plan=data.get("portrait")
    if plan is None:
        return
    if "draft" in plan or plan.get("release") is False or data["sha256"]!=checksum(movie):
        raise ValueError("draft portrait cannot be exported")
    if formal:
        from portrait_learning import learning_root
        pin=plan["pin"]
        if result.get("reference_sha256")!=pin or result.get("scope_sha256")!=checksum(scope):
            raise ValueError("unbound portrait scope")
        verify_frozen(learning_root(movie.resolve().parents[2],pin),pin,plan["profile"])


def check_candidate(movie, result):
    check_portrait(movie,result,True)
    root = movie.parent

    def read(name):
        path = root / name
        if path.is_symlink():
            raise ValueError("linked proof")
        return json.loads(path.read_bytes())

    if (
        movie.name != "review.mp4"
        or result["filename"] != movie.name
        or root.name != "run"
        or root.parent.name != result["artifact_id"]
    ):
        raise ValueError("only the requested production master may be exported")
    run = read("run.json")
    if run.get("stage") != "auto" or run.get("status") != "candidate":
        raise ValueError("production incomplete")
    review = read("editorial.json")
    if (
        review["status"] != "sampled_visual_accept"
        or result["sha256"] != review["sha"]
        or movie.stat().st_size != result["bytes"]
        or checksum(movie) != result["sha256"]
    ):
        raise ValueError("substituted master")
    visual = read("visual.json")
    if "narrative.yaml" not in visual["identity"] or not visual.get("quality"):
        raise ValueError("unqualified legacy master")
    validate_delivery(root, review["receipt"], result["sha256"])
    verify_batches(root, review["receipt"], visual)


def check_release(movie, result):
    check_candidate(movie, result)
    check_audience(movie, result)


def check_audience(movie, result):
    check_portrait(movie,result,False)
    from audience import AXES, validate, review_seams
    if checksum(movie) != result["sha256"]:
        raise ValueError("changed review media")
    receipt = movie.parent / "audience.json"
    if checksum(receipt) != result.get("audience_sha256"):
        raise ValueError("unapproved final review")
    reports = json.loads(receipt.read_bytes())
    if set(reports) != set(AXES):
        raise ValueError("incomplete dual review")
    template = reports["template"]["request"]
    viewer = reports["viewer"]["request"]
    ref = Path(template["files"]["reference"])
    if (set(template["media"]) != {"candidate","reference"}
            or set(viewer["media"]) != {"candidate"}
            or template["media"]["candidate"] != viewer["media"]["candidate"]
            or template["nonce"] == viewer["nonce"]
            or template["reference_pin"] != viewer["reference_pin"]
            or template["reference_pin"] != template["media"]["reference"]["sha"]
            or template["reference_pin"] != checksum(ref)
            or template["reference_pin"] == result["sha256"]
            or template["reference_pin"] != result.get("reference_sha256", template["reference_pin"])):
        raise ValueError("review media or reference mismatch")
    from review_scope import VERSION, FIELDS, RULES, scope
    candidate = template["media"]["candidate"]
    inventory = scope(movie.parent,candidate)
    if len({v["request"]["nonce"] for v in reports.values()}) != len(AXES):
        raise ValueError("reused request")
    for role in AXES:
        req = reports[role]["request"]
        if (req.get("version")!=VERSION or req.get("instruction")!=RULES[role]
                or req.get("scope")!=inventory.get(role,[]) or req.get("required_fields")!=FIELDS.get(role,[])
                or req["reference_pin"]!=template["reference_pin"]
                or req["media"]["candidate"]!=candidate
                or role!="template" and (set(req["media"])!={"candidate"} or set(req["files"])!={"candidate"})):
            raise ValueError("changed review scope")
        if (req["job"] != movie.parent.parent.name or req["axes"] != AXES[role]
                or Path(req["files"]["candidate"]).resolve() != movie.resolve()):
            raise ValueError("review scope mismatch")
        if role=="viewer" and req.get("listen_ms",[]) != review_seams(movie.parent):
            raise ValueError("incomplete speech review scope")
        if (req["role"] != role or req["media"]["candidate"]["sha"] != result["sha256"]
                or not validate(req, reports[role]["answer"])):
            raise ValueError("final review rejected")


def export_verified(host, job_id, destination, *, human_review=None):
    result = host.call("video_result", dict(job_id=job_id))
    movie = host.artifact(result["artifact_id"])
    return copy_verified(movie, result, destination, human_review=human_review)


def copy_verified(movie, result, destination, *, human_review=None):
    if result.get("status") not in {"reviewed_trial", "pending_human_review"}:
        raise ValueError("AI review incomplete or rejected")
    dest = Path(destination)
    if result.get("status") == "reviewed_trial":
        if not dest.name.endswith(".preview.mp4") or not result.get("reference_sha256"):
            raise ValueError("pinned trial and preview destination required")
        check_audience(movie, result)
    else:
        check_release(movie, result)
        if not dest.name.endswith(".preview.mp4"):
            # Only the trusted host can inject this lookup. Never accept model flags.
            if not callable(human_review):
                raise ValueError("human review required")
            key = (result["artifact_id"], result["sha256"], result["audience_sha256"])
            receipt = human_review(*key)
            if receipt != dict(job_id=key[0], sha256=key[1], audience_sha256=key[2],
                               decision="approve"):
                raise ValueError("missing or stale human approval")
            check_release(movie, result)
    if dest.suffix != ".mp4" or dest.exists() or dest.is_symlink():
        raise ValueError("new MP4 destination required")
    with tempfile.TemporaryDirectory(dir=dest.parent) as temp:
        staging = Path(temp) / "approved.mp4"
        shutil.copyfile(movie, staging)
        if checksum(staging) != result["sha256"]:
            raise ValueError("export content changed")
        from motion_source import credits
        records=credits(movie)
        if records:
            note=Path(temp)/"credits.json"
            note.write_text(json.dumps(records,ensure_ascii=False,indent=2))
            (os.rename if os.name == "nt" else os.link)(note,dest.with_suffix(".credits.json"))
        (os.rename if os.name == "nt" else os.link)(staging, dest)
    return result
