"""Private host transport counters. Never infer tokens from payload sizes."""
from contextlib import closing
from pathlib import Path
import json
import sqlite3
import time


def record(root,purpose,status,elapsed=0,size=0,usage=None):
    if not root:
        return
    folder=Path(root)
    folder.mkdir(mode=0o700,parents=True,exist_ok=True)
    def count(value):
        return value if type(value)==int and 0<=value<2**48 else None
    u=usage if isinstance(usage,dict) else {}
    details=u.get("input_tokens_details") or u.get("prompt_tokens_details")
    cached=details.get("cached_tokens") if isinstance(details,dict) else None
    inp=count(u.get("input_tokens",u.get("prompt_tokens")))
    out=count(u.get("output_tokens",u.get("completion_tokens")))
    cached=count(u.get("cached_tokens",cached))
    if inp is None or cached is not None and cached>inp:
        cached=None
    with closing(sqlite3.connect(folder/"portrait-usage.sqlite",timeout=10)) as db,db:
        db.execute("""create table if not exists calls(
          recorded_at text default current_timestamp,purpose text,status text,elapsed_ms integer,
          request_bytes integer,input_tokens integer,output_tokens integer,cached_tokens integer)""")
        db.execute("insert into calls values(current_timestamp,?,?,?,?,?,?,?)",
                   (purpose,status,elapsed,size,inp,out,cached))


def invoke(root,host,message):
    purpose=message["purpose"]
    size=len(json.dumps(message,ensure_ascii=False,separators=(",",":")).encode())
    start=time.monotonic()
    reply=None
    try:
        reply=host(message)
        return reply
    finally:
        status="error" if not isinstance(reply,dict) else "blocked" if reply.get("blocked") else "returned"
        usage=reply.get("usage") if isinstance(reply,dict) else None
        record(root,purpose,status,round((time.monotonic()-start)*1000),size,usage)


def report(root):
    path=Path(root)/"portrait-usage.sqlite"
    if not path.exists():
        return []
    with closing(sqlite3.connect(path.resolve().as_uri()+"?mode=ro",uri=True)) as db:
        db.row_factory=sqlite3.Row
        return [dict(r) for r in db.execute("""select purpose,
          sum(status!='local_hit') calls,sum(status='local_hit') local_hits,
          sum(status in ('blocked','error')) interruptions,sum(elapsed_ms) elapsed_ms,
          sum(request_bytes) request_bytes,
          sum(input_tokens is not null and output_tokens is not null) metered_calls,
          case when count(input_tokens)=sum(status!='local_hit') then sum(input_tokens) end input_tokens,
          case when count(output_tokens)=sum(status!='local_hit') then sum(output_tokens) end output_tokens,
          case when count(cached_tokens)=sum(status!='local_hit') then sum(cached_tokens) end cached_tokens
          from calls group by purpose order by purpose""")]


if __name__=="__main__":
    import argparse
    parser=argparse.ArgumentParser()
    parser.add_argument("private",type=Path)
    print(json.dumps(report(parser.parse_args().private),indent=2))
