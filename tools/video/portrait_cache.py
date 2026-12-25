"""Workspace-private content index for validated portrait DAG inputs and products."""
from contextlib import closing, contextmanager
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import sqlite3
import tempfile

from release_verified import checksum


def digest(data):
    return hashlib.sha256(json.dumps(data,sort_keys=True,separators=(",",":"),
                                     allow_nan=False).encode()).hexdigest()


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
    if any(not p.resolve().is_relative_to(root) for p in paths):
        return {}
    return {str(p.relative_to(root)):checksum(p) for p in paths}


def intact(root,state):
    manifest=state.get("products")
    if not manifest or "outcome.json" not in manifest or len(manifest)<2:
        return False
    try:
        return all((root/p).resolve().is_relative_to(root) and checksum(root/p)==pin
                   for p,pin in manifest.items())
    except (ValueError,OSError):
        return False


class Cache:
    def __init__(self,workspace,versions=None):
        self.root=workspace/".content"
        self.root.mkdir(mode=0o700,exist_ok=True)
        if self.root.is_symlink() or (os.name!="nt" and self.root.stat().st_mode & 0o077):
            raise ValueError("private cache required")
        self.versions=versions or {}
        self.hits=[]
        with self.db() as db:
            db.execute("create table if not exists jobs(k text primary key, job text not null)")
            db.execute("create table if not exists nodes(k text primary key, kind text, pin text, data blob)")

    @contextmanager
    def db(self):
        with closing(sqlite3.connect(self.root/"index.sqlite",timeout=30)) as db,db:
            yield db

    def key(self,node,inputs):
        return digest([1,node,self.versions.get("epoch"),self.versions.get(node),inputs])

    def lookup(self,key):
        with self.db() as db:
            return db.execute("select pin,data from nodes where k=?",(key,)).fetchone()

    def put(self,key,node,data):
        raw=json.dumps(data,allow_nan=False).encode()
        with self.db() as db:
            db.execute("insert or replace into nodes values(?,?,?,?)",
                       (key,node,hashlib.sha256(raw).hexdigest(),raw))

    def get(self,key):
        row=self.lookup(key)
        if row and isinstance(row[1],bytes) and hashlib.sha256(row[1]).hexdigest()==row[0]:
            return json.loads(row[1])
        return None

    def publish(self,src,pin):
        if not re.fullmatch("[a-f0-9]{64}",pin):
            raise ValueError("invalid content digest")
        dst=self.root/pin
        if dst.is_file() and not dst.is_symlink() and checksum(dst)==pin:
            return dst
        with tempfile.TemporaryDirectory(dir=self.root) as temp:
            tmp=Path(temp)/"blob"
            shutil.copyfile(src,tmp)
            if checksum(tmp)!=pin:
                raise ValueError("input changed while caching")
            os.replace(tmp,dst)
        return dst

    def artifact(self,node,inputs,path,create):
        key=self.key(node,inputs)
        pin=self.get(key)
        if isinstance(pin,str) and re.fullmatch("[a-f0-9]{64}",pin):
            src=self.root/pin
            if src.is_file() and not src.is_symlink():
                shutil.copyfile(src,path)
                if checksum(path)==pin:
                    self.hits.append(node)
                    return
                path.unlink()
        create()
        pin=checksum(path)
        self.publish(path,pin)
        self.put(key,node,pin)

    def decision(self,purpose,task):
        if purpose not in ("narration_transcribe","narration_align") or not task.get("sha256"):
            return None
        content={k:v for k,v in task.items() if k!="source"}
        if purpose=="narration_align":
            content["asr_version"]=self.versions.get("narration_transcribe")
        return self.key(purpose,[self.versions.get("model"),revision("portrait_input.py",
                        "portrait_pipeline.py","portrait_voice.py"),content])
