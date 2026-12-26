"""Template verification policy for the independent CommandReviewer protocol."""
from pathlib import Path
import hashlib
import json
import secrets
import subprocess as sp

CAPS = ["script", "images", "continuous_av", "isolated_context"]


def require(condition, message):
    if not condition:
        raise ValueError(message)


def matches_probe(reply, colors, tones):
    labels = {"high":"high", "low":"low", "high(1320hz)":"high", "low(440hz)":"low"}
    values = reply.get("tones")
    if not isinstance(values,list) or not all(isinstance(t,str) for t in values):
        return False
    parsed = [labels.get("".join(t.lower().split())) for t in values]
    return reply.get("colors")==colors and parsed==tones

def probe(child):
    colors = ["red","green","blue","white"]
    secrets.SystemRandom().shuffle(colors)
    tones = [secrets.choice(["low","high"]) for _ in colors]
    while len(set(tones)) < 2:
        tones[-1] = "high" if tones[0]=="low" else "low"
    args = ["ffmpeg","-nostdin","-loglevel","error"]
    for c,t in zip(colors,tones):
        args += ["-f","lavfi","-i","color=c="+c+":s=320x240:r=25:d=1",
                 "-f","lavfi","-i","sine=frequency="+("440" if t=="low" else "1320")+":duration=1"]
    def prepare(folder):
        sp.run(args+["-filter_complex","".join("[%d:%s]"%(i,"va"[i%2]) for i in range(8))+
                     "concat=n=4:v=1:a=1[v][a]","-map","[v]","-map","[a]","-c:v","libx264","-c:a","aac","probe.mp4"],
               cwd=folder,check=True,timeout=30)
    reply = child.run('Review probe.mp4 continuously with both image and audio. Identify each second in order. Return {"colors":[four lowercase names from red green blue white],"tones":[four strings exactly "low" or "high"],"model":"actual model ID","method":"how both tracks were inspected"}. 440 Hz means low, 1320 Hz means high. Use available AV tools, never guess.', prepare=prepare, timeout=300)
    require(matches_probe(reply,colors,tones) and reply.get("method")
            and isinstance(reply.get("model"),str) and reply["model"].strip().lower() not in ("","unknown"),"AV probe failed: "+str(reply)[:350])
    return dict(model=reply["model"],capabilities=CAPS)

def review(child, req):
    require(req["purpose"]=="template_learning_verify" and req["fresh_context"] is True,"Wrong scope")
    task = req["task"]
    require(hashlib.sha256(Path(task["evidence_path"]).read_bytes()).hexdigest()==task["evidence_sha256"],"Evidence changed")
    def prepare(folder):
        (folder/"request.json").write_text(json.dumps(req,ensure_ascii=False),encoding="utf8")
    reply = child.run('Read request.json. Independently review the entire reference video continuously, including audio, using available AV tools and contiguous windows. Check task.instruction, evidence_path, track_manifest, layer_manifest, layer_model and rules against the original. Static frames, prior opinions or metadata alone are insufficient. If coverage is incomplete use the outer blocked field. Return {"ok":boolean,"observed":"specific Chinese findings with timestamps, 2-1000 characters","evidence_sha256":"copy task digest","audio":true,"continuous":true,"reference_sha256":"copy request digest","nonce":"copy request nonce"}. Reject with ok=false for real defects. Do not invent evidence.', prepare=prepare, timeout=1740)
    require(reply.get("audio") is True and reply.get("continuous") is True and
            reply.get("reference_sha256")==req["reference_sha256"] and reply.get("nonce")==req["nonce"]
            and reply.get("evidence_sha256")==task["evidence_sha256"] and type(reply.get("ok")) is bool
            and isinstance(reply.get("observed"),str) and 2<=len(reply["observed"].strip())<=1000,"Unbound or incomplete child verdict")
    return dict(result={k:reply[k] for k in ("ok","observed","evidence_sha256")})


def respond(child, request):
    identity = {key: request[key] for key in ("id", "nonce", "reference_sha256") if key in request}
    try:
        if request["purpose"] == "capabilities":
            return dict(identity, **probe(child))
        return dict(identity, **review(child, request))
    except (OSError, ValueError, RuntimeError, KeyError, TypeError, sp.SubprocessError) as exc:
        return dict(identity, blocked=str(exc)[:400])
