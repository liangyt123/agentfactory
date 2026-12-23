"""One private host wake. The host timer owns scheduling, produce owns retries."""
import fcntl
import json
import os
import sys
import tempfile
from pathlib import Path
from produce_auto import produce, VideoFunctions
from release_verified import checksum, export_verified


def atomic(path, value):
    with tempfile.NamedTemporaryFile(mode="w",dir=path.parent,delete=False) as f:
        json.dump(value,f,ensure_ascii=False)
        f.flush()
        os.fsync(f.fileno())
    os.replace(f.name,path)


class Pending(Exception):
    pass


def wake(config):
    cfg = json.loads(Path(config).read_bytes())
    start = cfg.pop("start")
    resume = cfg.pop("resume")
    dest = Path(cfg.pop("destination")).absolute()
    root = Path(cfg["root"]).resolve(strict=True)
    job = resume["job_id"]
    if len(job)!=32 or not all(c in "0123456789abcdef" for c in job):
        raise ValueError("invalid job")
    state = root/("wake-"+job)
    state.mkdir(exist_ok=True,mode=0o700)
    if state.is_symlink():
        raise ValueError("linked wake state")
    with (state/"lock").open("a") as lock:
        try:
            fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
        except BlockingIOError:
            return dict(status="busy")
        record = state/"status.json"
        def report(status,**details):
            payload=dict(status=status,**details)
            atomic(record,payload)
            return payload
        if record.exists():
            last=json.loads(record.read_bytes())
            if last["status"]=="delivered":
                if last["destination"]!=str(dest) or checksum(dest)!=last["sha256"]:
                    raise ValueError("changed delivery")
                return last
        host=VideoFunctions(**cfg)
        def pull(purpose,prompt,images):
            if purpose not in ("auto-viewer-av","auto-template-av"):
                raise RuntimeError("live host required for production decisions")
            req=json.loads(prompt)
            token=req["nonce"]
            request=state/(token+".request.json")
            answer=state/(token+".answer.json")
            if request.exists() and json.loads(request.read_bytes())!=req:
                raise ValueError("stale request")
            if not request.exists():
                atomic(request,req)
            if not answer.exists():
                raise Pending(request.name)
            if answer.is_symlink():
                raise ValueError("linked review")
            return json.loads(answer.read_bytes())
        report("running")
        try:
            result=produce(host,start,None if host.model_review else pull,resume=resume)
            if dest.exists():
                if checksum(dest)!=result["sha256"]:
                    raise ValueError("destination occupied")
            else:
                export_verified(host,result["artifact_id"],dest)
            return report("delivered",destination=str(dest),sha256=result["sha256"])
        except Pending as pending:
            return report("waiting_for_review",request=str(pending))
        except Exception as exc:
            report("blocked",error=type(exc).__name__)
            raise


if __name__=="__main__":
    print(json.dumps(wake(sys.argv[1])))
