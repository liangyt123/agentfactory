"""Pull-only final review. The private spool belongs to the authorized player."""
import hashlib
import json
import secrets
from pathlib import Path
from release_verified import checksum


class Waiting(Exception):
    pass


def private_write(path, data):
    import os
    import tempfile
    with tempfile.TemporaryDirectory(dir=path.parent) as tmp:
        f = Path(tmp) / "record"
        f.write_text(json.dumps(data, ensure_ascii=False))
        if os.name == "nt":
            os.rename(f, path)  # Windows rename refuses an existing destination.
        else:
            os.link(f, path)


def advance(host, jid, name, args):
    job = host.jobs[jid]
    pending = job.get("pending_av")
    if name != "video_final_next":
        if not pending or pending["nonce"] != args["nonce"]:
            raise ValueError("stale AV request")
        if host.playback_root is None:
            return dict(status="blocked", reason="private_player_required")
        spool = host.playback_root
        if name == "video_final_evidence":
            key = args["media"]
            if key not in pending["media"]:
                raise ValueError("out of scope")
            path = Path(pending["files"][key])
            stream = pending["media"][key]
            if checksum(path) != stream["sha"]:
                raise ValueError("changed media")
            handles = job["av_handles"]
            if key not in handles:
                handle = secrets.token_hex(32)
                private_write(spool / (handle + ".json"),
                              dict(job=jid, nonce=pending["nonce"], role=pending["role"],
                                   media=key, path=str(path), **stream))
                handles[key] = handle
            return dict(status="media", handle=handles[key], **stream)
        if set(job["av_handles"]) != set(pending["media"]):
            raise ValueError("missing full media")
        contexts = set()
        for key, handle in job["av_handles"].items():
            f = spool / (handle + ".played.json")
            if f.is_symlink() or not f.is_file():
                raise ValueError("no trusted playback receipt")
            receipt = json.loads(f.read_bytes())
            stream = pending["media"][key]
            context = receipt.pop("context")
            if not isinstance(context, str) or not context.strip():
                raise ValueError("missing independent context")
            contexts.add(context)
            expected = dict(handle=handle, nonce=pending["nonce"], sha=stream["sha"],
                            video_ms=stream["ms"], audio=True, continuous=True)
            if json.dumps(receipt, sort_keys=True) != json.dumps(expected, sort_keys=True):
                raise ValueError("invalid playback receipt")
        if len(contexts) != 1 or contexts & job.get("av_contexts", set()):
            raise ValueError("each role requires a fresh context")
        context_hash = hashlib.sha256(next(iter(contexts)).encode()).hexdigest()
        binding = spool / ("context-" + context_hash + ".json")
        scope = dict(job=jid, nonce=pending["nonce"])
        try:
            private_write(binding, scope)
        except FileExistsError:
            if binding.is_symlink() or json.loads(binding.read_bytes()) != scope:
                raise ValueError("context already used for another review")
        answer = json.loads(args["answer_json"])
        from audience import validate
        validate(pending, answer)
        answer["playback_handles"] = dict(job["av_handles"])
        answer["context_sha256"] = context_hash

    submitted = False

    def request(purpose, prompt, images):
        nonlocal submitted
        req = json.loads(prompt)
        if name == "video_final_submit" and not submitted:
            if req != pending:
                raise ValueError("review changed")
            submitted = True
            return answer
        raise Waiting(req)

    previous = job.setdefault("av_previous", set())
    try:
        fixes = host.finalize(jid, request, previous)
    except Waiting as wait:
        req = wait.args[0]
        if submitted:
            job.setdefault("av_contexts", set()).update(contexts)
        if pending != req:
            job.update(pending_av=req, av_handles={})
        if submitted:
            return dict(status="next_role", fresh_context=True, job_id=jid)
        return dict(status="review", fresh_context=True,
                    request={k: v for k, v in req.items() if k != "files"})
    job.pop("pending_av", None)
    if not fixes:
        return dict(status="completed", job_id=jid)
    uid, template, script = job["key"]
    child = host.retry(jid, dict(upload_id=uid, template_id=template, script_id=script))
    host.jobs[child].update(av_previous=previous, av_feedback=job.get("av_feedback", []) + fixes)
    return dict(status="reworking", job_id=child)
