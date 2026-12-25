"""Install from a pinned Actions Git pack and exercise the actual offline adapter."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from skillopt_editorial import (UPSTREAM, REFLECT_SHA256, GATE_SHA256, TRAIN_SCHEMA,
                               native_gate, native_reflection, propose, sha)
from skillopt_host_decision import HostDecision, RESPONSE, encode, read_packet, write_once

PINS = {"gradient/reflect.py": REFLECT_SHA256, "evaluation/gate.py": GATE_SHA256}


def verify_modules(package):
    for name,expected in PINS.items():
        file=package/name
        if not file.is_file() or sha(file.read_bytes())!=expected:
            raise ValueError(f"SkillOpt {name} differs from {UPSTREAM}")


def unpack(source,destination):
    """No checkout of a remote branch, hooks, or unverified build metadata."""
    pack=source/"skillopt.pack"
    if (source/"commit").read_text().strip()!=UPSTREAM:
        raise ValueError("wrong source commit")
    with pack.open("rb") as stream:
        actual=hashlib.file_digest(stream,"sha256").hexdigest()
    if (source/"skillopt.sha256").read_text().strip()!=actual:
        raise ValueError("damaged SkillOpt source pack")
    destination=destination.resolve()
    destination.mkdir(mode=0o700)
    env={k:v for k,v in os.environ.items() if not k.startswith("GIT_")}
    env.update(GIT_CONFIG_GLOBAL=os.devnull,GIT_CONFIG_NOSYSTEM="1",GIT_NO_REPLACE_OBJECTS="1")
    def git(*args,**kwargs):
        return subprocess.run(["git",*args],env=env,cwd=destination,check=True,
                              stdout=subprocess.PIPE,timeout=120,**kwargs).stdout
    git("init","-q","--template=")
    with pack.open("rb") as stream:
        git("index-pack","--stdin",stdin=stream)
    if git("cat-file","-t",UPSTREAM).strip()!=b"commit":
        raise ValueError("pinned commit absent")
    # Only materialize blobs reachable from the exact upstream commit.
    git("checkout","--quiet","--detach",UPSTREAM)
    verify_modules(destination/"skillopt")


def check():
    from importlib.util import find_spec
    spec=find_spec("skillopt")
    if not spec or not spec.origin:
        raise ImportError("skillopt not installed")
    verify_modules(Path(spec.origin).parent)
    gate=native_gate()
    for score,expected in ((1.0,"accept_new_best"),(.5,"reject")):
        if gate("new",score,"old",.5,"old",.5,0,1,metric="hard").action!=expected:
            raise ValueError("native gate decision mismatch")
    module=native_reflection()
    skill="Plan each caption."
    rule="Verify every cue is covered."
    train=dict(schema=TRAIN_SCHEMA,skill_sha256=sha(skill.encode()),cases=[
        dict(id="coverage",split="train",instruction="Plan both cues.",
             answer="One cue planned.",failure="Missing second cue.")])
    with tempfile.TemporaryDirectory() as tmp:
        folder=Path(tmp)/"reflection"
        def run(host):
            return propose(skill,train,lambda *a,**kw:host.reflect(module,*a,**kw))
        host=HostDecision(folder)
        if run(host) is not None or not host.pending:
            raise ValueError("expected pending host decision")
        packet=read_packet(host.request)
        write_once(host.response,encode(dict(schema=RESPONSE,reviewer="offline-fixture",
            request_sha256=sha(packet),result=dict(patch=dict(reasoning="coverage fixture",
            edits=[dict(op="append",content=rule)])))))
        if run(HostDecision(folder))!=skill+"\n\n"+rule+"\n":
            raise ValueError("native candidate mismatch")
    return dict(status="ready",commit=UPSTREAM,python=sys.executable,gate="passed",
                reflection="passed",host="offline-fixture",promotion_allowed=False)


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action",choices=["check","pin","unpack"])
    parser.add_argument("paths",nargs="*",type=Path)
    args=parser.parse_args()
    try:
        if args.action=="pin":
            print(UPSTREAM)
        elif args.action=="unpack":
            if len(args.paths)!=2:
                parser.error("unpack SOURCE_DIRECTORY NEW_DESTINATION")
            unpack(*args.paths)
        else:
            print(json.dumps(check()))
    except Exception as exc:
        print(json.dumps(dict(status="unavailable",commit=UPSTREAM,reason=str(exc)[:300])),file=sys.stderr)
        sys.exit(2)
