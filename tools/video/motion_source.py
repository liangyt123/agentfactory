"""Reusable search -> rights filter -> silent clip candidates -> host selection."""
import hashlib
import html
import json
import os
import re
import subprocess
import tempfile
from pathlib import Path
from urllib.parse import urlencode, urlsplit
from urllib.request import Request, HTTPRedirectHandler, build_opener

from release_verified import checksum
from free_motion import candidates, mode, stock_download

API = "https://commons.wikimedia.org/w/api.php?"
UA = "AgentFactory/1.0 (https://github.com/liangyt123/agentfactory)"
MAX = 96 * 1024**2
LICENSES = {"CC BY 4.0": "https://creativecommons.org/licenses/by/4.0",
            "CC0": "https://creativecommons.org/publicdomain/zero/1.0"}


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


def fetch(url, limit):
    with build_opener(NoRedirect).open(Request(url, headers={"User-Agent": UA}), timeout=25) as r:
        data = r.read(limit+1)
        if len(data)>limit:
            raise ValueError("download limit")
        return data


def entry(page):
    info = page["imageinfo"][0]
    meta = {k:v["value"] for k,v in info["extmetadata"].items()}
    license = meta.get("LicenseShortName")
    url = urlsplit(info["url"])
    source = urlsplit(info["descriptionurl"])
    ogv=(info["mime"]=="application/ogg" and page["title"].lower().endswith(".ogv")
         and url.path.lower().endswith(".ogv"))
    if (license not in LICENSES or meta.get("LicenseUrl","").rstrip("/") != LICENSES[license]
            or meta.get("Restrictions","").strip() or (not ogv and info["mime"] not in ("video/webm","video/ogg"))
            or url.scheme!="https" or url.netloc!="upload.wikimedia.org"
            or not url.path.startswith("/wikipedia/commons/")
            or source.scheme!="https" or source.netloc!="commons.wikimedia.org"
            or not source.path.startswith("/wiki/File:") or not 0<info["size"]<=MAX
            or not re.fullmatch("[0-9a-f]{40}",info["sha1"])):
        return None
    author = " ".join(html.unescape(re.sub("<[^>]*>", "",meta.get("Artist",""))).split())
    if license=="CC BY 4.0" and not author:
        return None
    return dict(source=info["descriptionurl"],url=info["url"],title=page["title"],
                author=author,license=license,license_url=LICENSES[license],
                sha1=info["sha1"],size=info["size"],**({"probe_ogg":True} if ogv else {}))


def search(spec, log, *, inventory=None):
    seen=set()
    for mode,value in [("search",spec["query"])]+[("categorymembers",c) for c in spec.get("categories",[])[:3]]:
        args=dict(action="query",format="json",generator=mode,prop="imageinfo",
                  iiprop="url|size|mime|extmetadata|sha1",
                  iiextmetadatafilter="LicenseShortName|LicenseUrl|Artist|Restrictions|Copyrighted")
        if mode=="search":
            args.update(gsrsearch=value+" filetype:video",gsrnamespace=6,gsrlimit=50 if spec.get("deep") else 12)
        else:
            args.update(gcmtitle="Category:"+value,gcmtype="file",gcmlimit=100)
        try:
            data=json.loads(fetch(API+urlencode(args),6*1024**2))
            if "error" in data:
                log.append([mode,value,data["error"]["code"]])
                continue
            pages=data.get("query",{}).get("pages",{})
            log.append([mode,value,len(pages)])
            for page in pages.values():
                if not page["title"].lower().endswith((".webm",".ogv")):
                    continue
                if inventory is not None:
                    info=(page.get("imageinfo") or [{}])[0]
                    meta=info.get("extmetadata",{})
                    inventory.append(dict(title=page["title"],source=info.get("descriptionurl",""),
                        url=info.get("url",""),size=info.get("size"),sha1=info.get("sha1"),
                        license=meta.get("LicenseShortName",{}).get("value",""),
                        license_url=meta.get("LicenseUrl",{}).get("value",""),
                        author=html.unescape(re.sub("<[^>]*>","",meta.get("Artist",{}).get("value",""))),
                        restrictions=meta.get("Restrictions",{}).get("value",""),
                        query=value,release=False))
                    continue
                try:
                    row=entry(page)
                except (ValueError, KeyError, IndexError, TypeError):
                    row=None
                if row is None:
                    try:
                        info=page["imageinfo"][0]
                        license_name=info["extmetadata"]["LicenseShortName"]["value"]
                        reason=("license" if license_name not in LICENSES else
                                "size" if info["size"]>MAX else "metadata_or_restrictions")
                    except (KeyError,IndexError,TypeError):
                        reason="missing_metadata"
                    log.append(["not_cleared",page["title"],reason])
                elif row["sha1"] not in seen:
                    seen.add(row["sha1"])
                    yield row
        except (ValueError, OSError, KeyError) as e:
            log.append([mode,value,type(e).__name__])


def download(row,cache):
    if row.get("provider"):
        return stock_download(row,cache,MAX)
    path=cache/(row["sha1"]+".webm")
    if path.is_symlink():
        raise ValueError("linked cache")
    data=path.read_bytes() if path.exists() else fetch(row["url"],row["size"])
    if len(data)!=row["size"] or hashlib.sha1(data).hexdigest()!=row["sha1"]:
        raise ValueError("source changed")
    if row.get("probe_ogg"):
        if not data.startswith(b"OggS"):
            raise ValueError("invalid Ogg container")
        probe=subprocess.check_output(["ffprobe","-v","error","-protocol_whitelist","pipe",
            "-format_whitelist","ogg","-select_streams","V:0","-show_entries","stream=width,height",
            "-of","json","pipe:0"],input=data,timeout=20)
        if not any(s.get("width",0)>0 and s.get("height",0)>0 for s in json.loads(probe)["streams"]):
            raise ValueError("missing Ogg video stream")
    if not path.exists():
        with tempfile.TemporaryDirectory(dir=cache) as tmp:
            f=Path(tmp)/"download"
            f.write_bytes(data)
            os.replace(f,path)
    return path


def ffmpeg(src,options,timeout=65):
    return subprocess.check_output(["ffmpeg","-nostdin","-v","error","-xerror","-threads","3",
        "-protocol_whitelist","file","-format_whitelist","matroska,webm,ogg,mov,mp4,m4a,3gp,3g2,mj2","-i",str(src),
        "-map","0:v:0","-an","-sn","-dn",*options],timeout=timeout)


def windows(src,ms):
    import numpy as np
    raw=ffmpeg(src,["-t","60","-vf","fps=3,scale=96:54,format=gray","-f","rawvideo","-"])
    a=np.frombuffer(raw,dtype="u1").reshape(-1,54,96).astype(float)
    n=max(3,(ms*3+999)//1000)
    choices=[]
    for start in range(0,len(a)-n,3):
        segment=a[start:start+n]
        delta=np.abs(np.diff(segment,axis=0)).mean((1,2))
        active=np.where(segment.mean((0,1))>12)[0]
        if len(active)<22 or delta.max()>38 or np.median(delta)<.20:
            continue
        inset=min(int(active[0]),95-int(active[-1]))
        choices.append((float(np.median(delta)),start//3,max(0,inset-1)))
    out=[]
    for score,sec,inset in sorted(choices,reverse=True):
        if all(abs(r["start_ms"]-sec*1000)>=ms for r in out):
            out.append(dict(start_ms=sec*1000,inset=inset,score=round(score,2)))
        if len(out)==3:
            break
    return out


def make_clip(path,row,tag,window,ms,cache):
    start=window["start_ms"]
    inset=window["inset"]
    frames=round(ms*.03)
    key=hashlib.sha256(json.dumps([row,tag,start,inset,frames],sort_keys=True).encode()).hexdigest()
    with tempfile.TemporaryDirectory(dir=cache) as tmp:
        f=Path(tmp)/"clip.mp4"
        ffmpeg(path,["-ss",str(start/1000),"-vf",
            f"crop=trunc(iw*(96-{2*inset})/96/2)*2:ih,fps=30,scale=-2:720,setsar=1",
            "-frames:v",str(frames),"-threads","2","-c:v","libx264","-crf","18",
            "-pix_fmt","yuv420p",str(f)])
        count=subprocess.check_output(["ffprobe","-v","error","-select_streams","v:0",
            "-show_entries","stream=nb_frames","-of","csv=p=0",str(f)],timeout=10)
        if int(count)!=frames:
            raise ValueError("short clip")
        dest=cache/(key+".mp4")
        os.replace(f,dest)
    return dict(**row,**window,tags=[tag],sha256=checksum(dest),path=str(dest),
                duration_ms=ms,rights="licensed",usage="industry_example",
                changes="Trim, crop, scale, silence, overlay",id=key)


def discover(spec,tag,ms,cache,*,metadata=None):
    cache=Path(cache).resolve()
    cache.mkdir(mode=0o700,parents=True,exist_ok=True)
    result=dict(tag=tag,duration_ms=ms,candidates=[],log=[])
    distinct=set()
    def commons(query,log):
        # Commons returns source metadata independent of the requested window.
        # Only share within a plan; always screen duration and motion separately.
        if metadata is None:
            return search(query,log)
        key = (query["query"],tuple(query.get("categories",[])[:3]),bool(query.get("deep")))
        if key not in metadata:
            events = []
            metadata[key] = (list(search(query,events)),events)
        rows,events = metadata[key]
        log.extend(events)
        return rows
    for i,row in enumerate(candidates(spec,ms,cache,commons,result["log"])):
        if i>=6 or len(result["candidates"])>=3:
            break
        stage="download"
        try:
            path=download(row,cache)
            source_hash=checksum(path)
            if source_hash in distinct:
                continue
            distinct.add(source_hash)
            row=dict(row,original_sha256=source_hash)
            row.pop("url",None)
            stage="motion_probe"
            choices=windows(path,ms)
            stage="clip_encode"
            for window in choices[:1]:
                result["candidates"].append(make_clip(path,row,tag,window,ms,cache))
            if not choices:
                result["log"].append(["no_moving_window",row["title"]])
        except (ValueError,OSError,subprocess.SubprocessError) as exc:
            result["log"].append([stage+"_failed",row["title"],type(exc).__name__])
    return result


if __name__=="__main__":
    import sys
    spec=json.loads(Path(sys.argv[1]).read_bytes())
    print(json.dumps(discover(spec,sys.argv[2],int(sys.argv[3]),sys.argv[4]),ensure_ascii=False))


def motion_choice(request, answer, ms, vocabulary):
    """Validate a direct or MCP-wrapped selection before consuming its ticket."""
    if not isinstance(answer, dict):
        raise ValueError("invalid footage response")
    if "result" in answer:
        if any(k in answer for k in ("selected", "observations", "visual_evidence", "ticket")):
            raise ValueError("ambiguous footage response")
        answer = answer["result"]
    if not isinstance(answer, dict) or answer.get("ticket") != request["ticket"] or "selected" not in answer:
        raise ValueError("stale footage request")
    candidates = {row["id"]: row for row in request["candidates"]}
    notes = answer.get("observations")
    if (not candidates or not isinstance(notes, dict) or set(notes) != candidates.keys()
            or not all(isinstance(v, str) and v.strip() for v in notes.values())):
        raise ValueError("inspect all clips")
    selected = answer["selected"]
    if selected is not None and (not isinstance(selected, str) or selected not in notes):
        raise ValueError("unknown candidate")
    choice = dict(selected=selected, observations=notes)
    if "visual_evidence" not in answer:
        return choice
    evidence = answer["visual_evidence"]
    if (selected is None or not isinstance(evidence, dict)
            or set(evidence) != {"candidate", "sha256", "at_ms", "actions"}
            or evidence["candidate"] != selected or evidence["sha256"] != candidates[selected]["sha256"]
            or type(evidence["at_ms"]) is not int or not 0 <= evidence["at_ms"] < ms):
        raise ValueError("unbound action evidence")
    actions = evidence["actions"]
    if (not isinstance(actions, list) or len(actions) > len(vocabulary)
            or not all(isinstance(action, str) and action in vocabulary for action in actions)
            or len(set(actions)) != len(actions)):
        raise ValueError("invalid observed actions")
    choice["visual_evidence"] = evidence
    return choice


class MotionLibrary:
    """Trusted query map and owner-scoped SQLite receipts shared across renderers."""
    def __init__(self,db,owner,config,*,metadata=None):
        self.metadata=metadata
        self.db,self.owner,self.cfg=db,owner,config
        db.execute("CREATE TABLE IF NOT EXISTS motion_search (ticket TEXT PRIMARY KEY, created INTEGER, report TEXT, decision TEXT)")

    def next(self,tag,ms):
        import time
        if not self.owner or type(ms)!=int or not 500<=ms<=30000:
            raise ValueError("invalid footage request")
        spec=self.cfg["queries"][tag]
        key=hashlib.sha256(json.dumps([mode(),self.owner,tag,ms,spec],sort_keys=True).encode()).hexdigest()
        saved=self.db.execute("SELECT created,report,decision FROM motion_search WHERE ticket=?",(key,)).fetchone()
        if saved and time.time()-saved[0]<(86400 if json.loads(saved[1])["candidates"] else 900):
            report=json.loads(saved[1])
            decision=json.loads(saved[2]) if saved[2] else None
        else:
            report=discover(spec,tag,ms,self.cfg["cache"],metadata=self.metadata)
            if not report["candidates"] and not any(type(x[-1]) is int for x in report["log"]):
                return dict(report,ticket=key,decision=None)
            decision=None
            self.db.execute("INSERT OR REPLACE INTO motion_search VALUES(?,?,?,NULL)",
                            (key,int(time.time()),json.dumps(report)))
            self.db.commit()
        ticket=hashlib.sha256((key+json.dumps(report,sort_keys=True)).encode()).hexdigest()
        return dict(report,ticket=ticket,decision=decision)

    def call(self,name,args):
        request=self.next(args["tag"],args["duration_ms"])
        candidates=request["candidates"]
        if name=="motion_next":
            return request
        if name!="motion_submit" or request["decision"]:
            raise ValueError("stale footage request")
        decision=motion_choice(request,args,args["duration_ms"],self.cfg.get("action_vocabulary",()))
        if "visual_evidence" in decision:
            selected=next(c for c in candidates if c["id"]==decision["selected"])
            if checksum(Path(selected["path"]))!=selected["sha256"]:
                raise ValueError("changed footage")
            decision["evidence_ticket"]=request["ticket"]
        key=hashlib.sha256(json.dumps([mode(),self.owner,args["tag"],args["duration_ms"],
                                       self.cfg["queries"][args["tag"]]],sort_keys=True).encode()).hexdigest()
        updated=self.db.execute("UPDATE motion_search SET decision=? WHERE ticket=? AND decision IS NULL AND report=?",
            (json.dumps(decision),key,json.dumps({k:v for k,v in request.items() if k not in ("ticket","decision")})))
        self.db.commit()
        if updated.rowcount!=1:
            raise ValueError("stale footage decision")
        return decision

    def resolve(self,tag,ms):
        if tag not in self.cfg["queries"]:
            return None
        r=self.next(tag,ms)
        if not r["candidates"]:
            if not any(type(item[-1]) is int for item in r["log"]):
                raise RuntimeError("all motion searches failed: "+tag)
            return None
        if not r["decision"]:
            raise ValueError("motion_next required for "+tag+" "+str(ms)+"ms")
        if r["decision"]["selected"] is None:
            return None
        row=next(a for a in r["candidates"] if a["id"]==r["decision"]["selected"])
        if checksum(Path(row["path"]))!=row["sha256"]:
            raise ValueError("changed footage")
        decision=r["decision"]
        if "visual_evidence" in decision:
            checked=motion_choice(r,dict(decision,ticket=decision.get("evidence_ticket")),ms,
                                  self.cfg.get("action_vocabulary",()))
            evidence=dict(checked["visual_evidence"],observed=checked["observations"][row["id"]],
                          ticket=r["ticket"])
            return dict(row,visual_evidence=evidence)
        return row


def host_call(job,config,name,args):
    """Expose only sanitized metadata, contact sheets and selection handles."""
    import base64
    import sqlite3
    from contextlib import closing
    if not config:
        raise ValueError("motion library not configured")
    tag,ms=args["tag"],args["duration_ms"]
    if tag not in config["queries"] or ms not in config["queries"][tag]["durations"]:
        raise ValueError("not a scheduled shot")
    with closing(sqlite3.connect(config["database"])) as db:
        library=MotionLibrary(db,config["owner"],config)
        r=library.next(tag,ms)
        if name=="video_motion_next":
            rows=[{k:c[k] for k in ("id","source","license","license_url","author","start_ms","title")} for c in r["candidates"]]
            return dict(candidates=rows,ticket=r["ticket"],decision=r["decision"],log=r["log"])
        if args["ticket"]!=r["ticket"]:
            raise ValueError("wrong source ticket")
        seen=job.setdefault("motion_seen",{}).setdefault(r["ticket"],set())
        ids={c["id"] for c in r["candidates"]}
        if name=="video_motion_evidence":
            for i,c in enumerate(r["candidates"]):
                if c["id"]!=args["candidate"]:
                    continue
                src=Path(c["path"])
                if checksum(src)!=c["sha256"]:
                    raise ValueError("changed footage")
                data=subprocess.check_output(["ffmpeg","-v","error","-i",str(src),"-an","-vf",
                    f"fps=5000/{ms},scale=270:180:force_original_aspect_ratio=decrease,pad=270:180:(ow-iw)/2:(oh-ih)/2,tile=5x1",
                    "-frames:v","1","-f","image2pipe","-c:v","mjpeg","-"],timeout=15)
                if not data:
                    raise ValueError("no evidence")
                seen.add(c["id"])
                return dict(sheet=i+1,image_url="data:image/jpeg;base64,"+base64.b64encode(data).decode())
            raise ValueError("invalid clip ID")
        if name!="video_motion_submit" or ids!=seen:
            raise ValueError("inspect every clip")
        observations={v["candidate"]:v["note"] for v in args["notes"]}
        return library.call("motion_submit",dict(tag=tag,duration_ms=ms,ticket=r["ticket"],
                            observations=observations,selected=None if args["selected"]=="reject_all" else args["selected"]))


def credits(movie):
    side=movie.parent/"scope.json"
    if not side.is_file():
        return []
    rows=json.loads(side.read_bytes()).get("direction",{}).get("shots",[])
    out=[]
    for row in rows:
        a=row.get("asset") or {}
        if a.get("usage")=="industry_example":
            out.append(dict(start_ms=row["start"],end_ms=row["end"],
                            **{k:a[k] for k in ("title","author","source","license","license_url","changes")}))
    return out
