"""Portrait dependency declarations for the StepHarbor cache plugin."""
from contextlib import closing
import hashlib
import os
from pathlib import Path
import shutil
import sqlite3

from stepharbor_vendor.stepharbor_cache import Cache, checksum, digest, manifest, intact as verify


def revision(*names):
    base=Path(__file__).parent
    return [checksum(base/name) for name in names]


def template_digest(path):
    """Read through SQLite so WAL changes count, but generated budgets do not."""
    with closing(sqlite3.connect(path.resolve().as_uri()+"?mode=ro",uri=True)) as db:
        db.execute("begin")
        tables=db.execute("select name,sql from sqlite_master where type='table' "
                          "and name not like 'sqlite_%' and name!='visual_budget' order by name").fetchall()
        h=hashlib.sha256()
        for name,sql in tables:
            h.update(digest([name,sql]).encode())
            quoted='"'+name.replace('"','""')+'"'
            for row in db.execute("select * from "+quoted):
                h.update(hashlib.sha256(repr(row).encode()).digest())
        return h.hexdigest()


def dependencies(value,key=""):
    """Only trusted config fields designate files. Never open manuscript text."""
    if isinstance(value,dict):
        return {k:dependencies(v,k) for k,v in value.items() if k not in ("private","_job_key","skip_shared_cache")}
    if isinstance(value,list):
        return [dependencies(v,key) for v in value]
    if key in {"narration","reference","profile","portrait_db","diagnostic_words","speech_report",
               "path","preview_font","audio","host"} and isinstance(value,str) and value:
        p=Path(value)
        if p.is_file():
            return {"sha256":template_digest(p) if key=="portrait_db" else checksum(p)}
        if key in ("narration","reference","profile","portrait_db","diagnostic_words","speech_report"):
            raise ValueError("missing registered input")
    return value


def job_key(cfg,python):
    inputs=dependencies(cfg)
    if cfg.get("profile") and not cfg.get("portrait_db"):
        side=Path(cfg["profile"]).with_suffix(".sqlite")
        inputs["profile_db"]=template_digest(side) if side.is_file() else None
    base=Path(__file__).parent
    code={p.name:checksum(p) for p in sorted(base.glob("*.py")) if not p.name.startswith("test_")}
    for pattern in ("portrait*.json","animation/*.js","animation/*.cjs","animation/package-lock.json"):
        for p in base.glob(pattern):
            code[p.name]=checksum(p)
    code["middleware"]=checksum(base/"stepharbor_vendor/stepharbor_cache.py")
    code["retrieval"]=checksum(base/"stepharbor_vendor/stepharbor_sources.py")
    controller=os.environ.get("AF_PORTRAIT_DAG")
    dag=Path(controller) if controller else base.parents[1]/"cmd/portrait-dag/main.go"
    code["dag"]=checksum(dag) if dag.is_file() else None
    tools={name:os.getenv(name) for name in ("AF_PORTRAIT_RUNTIME","PORTRAIT_FONT","HYPERFRAMES_BROWSER_PATH")}
    runtime=tools["AF_PORTRAIT_RUNTIME"]
    paths=os.environ.get("PATH","")
    if runtime:
        paths=os.pathsep.join([str(Path(runtime)/"venv/bin"),str(Path(runtime)/"node_modules/.bin"),paths])
    for name in ("node","hyperframes","ffmpeg","ffprobe"):
        binary=shutil.which(name,path=paths)
        tools[name]=[binary,Path(binary).stat().st_mtime_ns] if binary else None
    return digest(["portrait-job-v1",python,inputs,code,tools])


def products(root,result):
    paths=[root/"outcome.json"]
    voice=result.get("voice") or {}
    if voice.get("path"):
        record=Path(voice["path"])
        paths.extend([record,record.parent/(voice["audio"]+".wav")])
    for value in (result.get("audio"),result.get("candidate"),(result.get("speech_preview") or {}).get("path"),
                  result.get("profile"),result.get("portrait_db")):
        if value:
            path=Path(value)
            paths.append(path)
            if path.with_suffix(".scope.json").is_file():
                paths.append(path.with_suffix(".scope.json"))
    if len(paths)==1:
        return {}
    return manifest(root, paths)


def intact(root,state):
    pins=state.get("products")
    return isinstance(pins,dict) and "outcome.json" in pins and len(pins)>=2 and verify(root,pins)


def decision(versions,purpose,task):
    if purpose not in ("narration_transcribe","narration_align") or not task.get("sha256"):
        return None
    content={k:v for k,v in task.items() if k!="source"}
    if purpose=="narration_align":
        content["asr_version"]=versions.get("narration_transcribe")
    return [versions.get("model"),revision("portrait_input.py",
                    "portrait_pipeline.py","portrait_voice.py"),content]
