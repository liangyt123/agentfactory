"""Evidence tools for trusted portrait hosts. A decoder alone cannot sign a review."""
import argparse
import json
from pathlib import Path
import subprocess
import tempfile

from model_review import CommandReviewer, HostDisconnected, ReviewUnavailable
from portrait_director import music_features
from portrait_boundaries import WINDOW_REVIEW
from release_verified import checksum
from template_direction import digest


def decode(*args):
    return subprocess.check_output(["ffmpeg","-nostdin","-v","error","-xerror",*args],
                                   stderr=subprocess.PIPE,timeout=120)


def window_evidence(request,root):
    task=request["task"]
    start,end=task["context"]
    a,b=task["window"]
    if (not all(type(v) is int for v in (start,end,a,b,task["frames"])) or
            not 0<=start<=a<b<=end<=task["frames"] or end-start>390 or task["fps"]!=30):
        raise ValueError("invalid 30fps context")
    ref=Path(request["reference"]).resolve(strict=True)
    pin=checksum(ref)
    if pin!=request["reference_sha256"]:
        raise ValueError("changed reference")
    key=dict(reference=pin,context=[start,end],decoder=decode("-version").splitlines()[0].decode(),
             version=1)
    root=Path(root).resolve()/"window-evidence"
    root.mkdir(parents=True,mode=0o700,exist_ok=True)
    folder=root/digest(key)
    if not folder.exists():
        with tempfile.TemporaryDirectory(dir=root) as tmp:
            part=Path(tmp)/"batch"
            part.mkdir(mode=0o700)
            clip=part/"context.mkv"
            # 48 kHz gives exactly 1600 audio samples per video frame.
            decode("-i",str(ref),"-map","0:v:0","-map","0:a:0",
                   "-vf",f"fps=30,trim=start_frame={start}:end_frame={end},setpts=PTS-STARTPTS",
                   "-af",f"aresample=48000:first_pts=0,atrim=start_sample={start*1600}:end_sample={end*1600},asetpts=PTS-STARTPTS",
                   "-c:v","ffv1","-threads","3","-c:a","pcm_s16le",str(clip))
            frames=decode("-i",str(clip),"-map","0:v:0","-vf","scale=1:1,format=gray",
                          "-fps_mode","passthrough","-f","rawvideo","-")
            samples=decode("-i",str(clip),"-map","0:a:0","-ac","1","-f","s16le","-")
            if len(frames)!=end-start or len(samples)!=3200*(end-start) or checksum(ref)!=pin:
                raise ValueError("incomplete audiovisual context")
            record=dict(key=key,sha256=checksum(clip),frames=len(frames),samples=len(samples)//2,
                        mixed_audio=music_features(clip),release=False)
            (part/"measurement.json").write_text(json.dumps(record))
            part.rename(folder)
    record=json.loads((folder/"measurement.json").read_bytes())
    clip=folder/"context.mkv"
    if (record["key"]!=key or checksum(clip)!=record["sha256"] or
            record["frames"]!=end-start or record["samples"]!=1600*(end-start)):
        raise ValueError("stale window evidence")
    return dict(record,path=str(clip))


def route(cfg,host):
    """Bind a local model process or a separately authorized external bridge."""
    spec=cfg.get("media_tool")
    if not spec:
        return host
    kind=spec["kind"]
    if kind not in ("local","external","measure"):
        raise ValueError("unknown media tool")
    if kind=="external" and spec.get("allow_private_media") is not True:
        raise ValueError("external media disclosure not authorized")
    worker=None if kind=="measure" else CommandReviewer(**spec["reviewer"])
    def dispatch(request):
        if request["purpose"]!=WINDOW_REVIEW:
            if host is None:
                raise HostDisconnected(request["purpose"])
            return host(request)
        evidence=window_evidence(request,cfg["private"])
        if not worker:
            raise HostDisconnected("template_window_review: measured only, continuous AV reviewer required")
        try:
            worker.preflight()
            if worker.model!=spec["model"]:
                raise HostDisconnected("unexpected AV model")
            payload=dict(request,model=worker.model,evidence=evidence)
            # The authorized worker receives only the bounded clip path.
            del payload["reference"]
            envelope=dict(id="COPY_ID",nonce=request["nonce"],reference_sha256=request["reference_sha256"],
                          model=worker.model,playback=dict(sha256=evidence["sha256"],
                          frames=evidence["frames"],samples=evidence["samples"],continuous=True),
                          result=dict(checked=request["task"]["cuts"],ok=False,observed="替换为实际切点缺陷与时间"))
            payload["contract"]+=(
                " Use evidence.path (absolute frame offset key.context[0]); inspect all frames and sound."
                " Echo id,nonce,reference_sha256,model exactly. Echo playback only after complete decoding."
                " Replace COPY_ID and observation in this rejection example: "+json.dumps(envelope,ensure_ascii=False)+
                ' On approval set result.ok=true and add result.transition with observed, boundaries and tracks'
                ' as specified in task.instruction. On missing evidence return id,nonce,reference_sha256,model'
                ' and blocked (reason) without result or playback.')
            reply=worker.request(payload)
        except ReviewUnavailable as exc:
            raise HostDisconnected(str(exc)) from exc
        if (any(reply.get(k)!=envelope[k] for k in ("nonce","reference_sha256","model")) or
                checksum(Path(evidence["path"]))!=evidence["sha256"]):
            raise ValueError("unbound media review")
        if reply.get("blocked"):
            raise HostDisconnected(str(reply["blocked"])[:250])
        if digest(reply.get("playback"))!=digest(envelope["playback"]):
            raise HostDisconnected("missing continuous playback receipt")
        if reply.get("result")==envelope["result"]:
            raise HostDisconnected("example text is not a media observation")
        # Preserve the original host nonce. The existing learner owns domain validation.
        reply.pop("id")
        return reply
    return dispatch


if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("request",type=Path)
    parser.add_argument("private",type=Path)
    parser.add_argument("--view",choices=["visual","audio","av"],default="av")
    args=parser.parse_args()
    evidence=window_evidence(json.loads(args.request.read_bytes()),args.private)
    if args.view=="audio":
        print(json.dumps(evidence["mixed_audio"]))
    elif args.view=="visual":
        print(json.dumps({k:evidence[k] for k in ("path","frames","key","sha256")}))
    else:
        print(json.dumps(evidence))
