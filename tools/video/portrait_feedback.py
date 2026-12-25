"""Scope repair examples to one owner and template; never reuse an approval."""
from contextlib import contextmanager
import json
from pathlib import Path
import sqlite3

from template_direction import digest


@contextmanager
def database(cfg):
    shared=cfg.get("feedback_db")
    if shared and not str(cfg.get("owner") or "").strip():
        raise ValueError("shared feedback requires owner")
    path=Path(shared) if shared else Path(cfg["private"])/"portrait-feedback.sqlite"
    path.parent.mkdir(mode=0o700,parents=True,exist_ok=True)
    db=sqlite3.connect(path)
    try:
        with db:
            db.execute("""create table if not exists portrait_cases(
                id text primary key, owner text not null, pin text not null, layout text not null,
                candidate text not null, ms integer not null, axis text not null,
                verified integer not null, enabled integer not null, detail text not null)""")
            yield db
    finally:
        db.close()


def owner(cfg):
    return str(cfg.get("owner") or Path(cfg["private"]).resolve())


def remember(cfg,plan,receipt):
    if not plan.get("revision"):
        return
    pin=cfg["reference_sha256"]
    if plan["pin"]!=pin:
        raise ValueError("feedback reference mismatch")
    issues=[(s,f) for s in plan["shots"] for f in s.get("repairs",[])]
    with database(cfg) as db:
        for (shot,f),check in zip(issues,receipt["rechecks"],strict=True):
            ms=f["ms"]
            if not shot["start"]<=ms<shot["end"] or check["ms"]!=ms:
                raise ValueError("feedback outside repair")
            axis=f.get("axis") or "other"
            ok=check["ok"] is True and not any(r["ms"]==ms or r.get("axis")==axis
                                               for r in receipt["findings"])
            case=digest([owner(cfg),pin,receipt["sha256"],ms,axis,f])
            detail=dict(problem=f["observed"],intended_fix=f["fix"],recheck=check["observed"],
                        evidence=receipt["evidence"],scope_sha256=receipt["scope_sha256"],
                        actual_style=shot.get("render_style",{}),
                        contrast=bool(shot.get("caption_contrast")))
            db.execute("insert or ignore into portrait_cases values(?,?,?,?,?,?,?,?,?,?)",
                       (case,owner(cfg),pin,shot["layout"],receipt["sha256"],ms,axis,
                        int(ok),1,json.dumps(detail,ensure_ascii=False)))


def examples(cfg,layouts):
    limit=cfg.get("feedback_limit",3)
    if type(limit)!=int or not 0<=limit<=3:
        raise ValueError("feedback_limit must be 0..3")
    if not limit:
        return {}
    if not cfg.get("feedback_db") and not (Path(cfg["private"])/"portrait-feedback.sqlite").exists():
        return {}
    groups={}
    with database(cfg) as db:
        for layout in sorted(set(layouts)):
            rows=db.execute("""select id,axis,detail from portrait_cases
                where owner=? and pin=? and layout=? and verified=1 and enabled=1
                order by rowid desc limit ?""",(owner(cfg),cfg["reference_sha256"],layout,limit))
            for key,axis,raw in rows:
                data=json.loads(raw)
                groups.setdefault(layout,[]).append(dict(id=key,axis=axis,
                    observation=data["problem"][:240],verified_change=data["recheck"][:240],
                    style_example=data["actual_style"],contrast=data["contrast"]))
    return groups


def disable(cfg,case):
    with database(cfg) as db:
        return db.execute("update portrait_cases set enabled=0 where id=? and owner=? and pin=?",
                          (case,owner(cfg),cfg["reference_sha256"])).rowcount
