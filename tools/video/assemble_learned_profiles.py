#!/usr/bin/env python3
"""Pack immutable learned research rows, without rewriting policy or promoting them."""
import argparse
from contextlib import closing
import hashlib
import json
from pathlib import Path
import re
import sqlite3

from replay_relation_contract import parse, require, sha

H=re.compile(r"[a-f0-9]{64}")
ID=re.compile(r"[a-z][a-z0-9_]{0,47}")


def assemble(sources, output):
    output=output.resolve()
    require(not output.exists(),"output already exists; select a new version")
    entries={}
    receipts=[]
    expected_source=None
    for path in sources:
        path=path.resolve(strict=True)
        require(not any(Path(str(path)+x).exists() for x in ("-wal","-journal")),"first snapshot each input")
        original=sha(path)
        with closing(sqlite3.connect(path.as_uri()+"?mode=ro&immutable=1",uri=True)) as c:
            c.execute("PRAGMA trusted_schema=OFF")
            c.execute("PRAGMA query_only=ON")
            require(c.execute("SELECT type FROM sqlite_schema WHERE name='learned_recipe'").fetchall()
                ==[("table",)],"missing learned_recipe table")
            rows=c.execute("SELECT id,payload,sha256 FROM learned_recipe ORDER BY id LIMIT 64").fetchall()
        require(rows and len(rows)<64,"invalid number of learned rows")
        for key,payload,h in rows:
            require(type(key) is str and ID.fullmatch(key) and type(payload) is str and len(payload)<131072
                    and hashlib.sha256(payload.encode()).hexdigest()==h,"invalid learned row digest")
            x=parse(payload)
            source=x["evidence"]["source_sha256"]
            require(type(source) is str and H.fullmatch(source) and
                    x["schema"]=="learn-replay/v1" and x["status"]=="candidate",
                    "malformed or improperly promoted record")
            expected_source=expected_source or source
            require(source==expected_source,"rows refer to different acquisition videos")
            require(key not in entries or entries[key]==(payload,h),"conflicting same-name rule")
            entries[key]=(payload,h)
        require(sha(path)==original,"input changed while assembling")
        receipts.append(dict(database_sha256=original,rows={key:h for key,_,h in rows}))
    with closing(sqlite3.connect(output)) as c:
        with c:
            c.execute("CREATE TABLE learned_recipe(id TEXT PRIMARY KEY,payload TEXT NOT NULL,sha256 TEXT NOT NULL)")
            c.executemany("INSERT INTO learned_recipe VALUES(?,?,?)",
                          ((key,payload,h) for key,(payload,h) in sorted(entries.items())))
        require(c.execute("PRAGMA integrity_check").fetchall()==[("ok",)],"output integrity check failed")
    return dict(schema="agentfactory.learned-profile-pack/v1",source_sha256=expected_source,
                input_dbs=receipts,output_sha256=sha(output),
                scope="research candidate assembly only; no promotion")


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--part",action="append",type=Path,required=True)
    p.add_argument("--out",type=Path,required=True)
    a=p.parse_args()
    try:
        print(json.dumps(assemble(a.part,a.out),ensure_ascii=False,sort_keys=True))
    except (ValueError,TypeError,KeyError,OSError,sqlite3.Error) as e:
        p.exit(1,f"candidate pack refused: {e}\n")


if __name__=="__main__":
    main()
