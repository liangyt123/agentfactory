"""Local discovery for the existing assets phase. Never issues material approvals."""
import json
import re
from pathlib import Path
from template_direction import digest
from release_verified import checksum

ALIASES={"flash":["ssd","nand","flash memory"],"compute":["gpu server","nvidia dgx","supercomputer"],
         "datacenter":["datacenter","server racks","data centre","server rack"],"storage":["ssd","storage server"],
         "foundry":["semiconductor cleanroom","silicon wafer"],"chip":["microprocessor","microchip","chip die"],
         "capacity":["chip factory"],"stock_price":["nasdaq"]}


# Only registered public terms may leave the process, never a gap or transcript.
for topic, (_, terms) in json.loads(Path(__file__).with_name("portrait_director.json").read_bytes())["shot_topics"].items():
    ALIASES.setdefault(topic, terms)


def tokens(text):
    return set(re.findall(r"[a-z0-9]+|[\u4e00-\u9fff]+",text.casefold()))


def collect(cfg,gaps):
    """Optional metadata-only discovery from registered public terms."""
    from motion_source import search
    terms=list(dict.fromkeys(term for g in gaps for t in g.get("shot_topics",[])
                             for term in ALIASES.get(t["topic"],[])))[:12]
    if not terms:
        return None
    folder=Path(cfg["private"])/"asset-inventories"
    folder.mkdir(mode=0o700,parents=True,exist_ok=True)
    path=folder/(digest(terms)+".json")
    if not path.exists():
        rows,log=[],[]
        for term in terms:
            list(search(dict(query='"'+term+'"',deep=True),log,inventory=rows))
        if not rows:
            return None
        with path.open("x") as out:
            json.dump(dict(items=rows,log=log,release=False),out,ensure_ascii=False)
    return dict(path=str(path),sha256=checksum(path))


def shortlist(cfg,requests):
    spec=cfg.get("asset_inventory")
    gaps=[r for r in requests if r.get("action")=="source_motion"]
    if not gaps:
        return
    if not spec and cfg.get("allow_public_search") is True:
        spec=collect(cfg,gaps)
    if not spec:
        return
    path=Path(spec["path"])
    if path.stat().st_size>32*1024**2 or checksum(path)!=spec["sha256"]:
        raise ValueError("changed or oversized asset inventory")
    items=json.loads(path.read_bytes())["items"]
    if len(items)>20000 or checksum(path)!=spec["sha256"]:
        raise ValueError("invalid inventory")
    folder=Path(cfg["private"])/"asset-shortlists"
    folder.mkdir(mode=0o700,parents=True,exist_ok=True)
    for gap in gaps:
        words=[term for t in gap.get("shot_topics",[]) for term in t["terms"]]
        words.extend(w for t in gap.get("shot_topics",[]) for w in ALIASES.get(t["topic"],[]))
        words.extend(v["query"] for v in gap.get("queries",{}).values() if v.get("query"))
        phrases=[tokens(w) for w in words if w.strip()]
        if not phrases:
            continue
        excluded={s for v in gap.get("queries",{}).values() for s in v.get("excluded_sources",[])}
        ranked={}
        for item in items:
            title=item.get("title","")
            key=item.get("sha1","")
            if not key or item.get("source") in excluded:
                continue
            parts=tokens(title)
            normalized=" "+" ".join(re.findall(r"[a-z0-9]+|[\u4e00-\u9fff]+",title.casefold()))+" "
            score=max((len(w.split()) for w in words if " "+w.casefold()+" " in normalized),default=0)
            if parts & {"simulation","magnetospheres","exoplanet","quantum","sensory","algorithm"} and any(
                    t["topic"] in ALIASES for t in gap.get("shot_topics",[])):
                continue
            if not score:
                continue
            family=re.split(r"[-_ ](?:\d{4,}|moesm\d+)",title.casefold())[0]
            if family not in ranked or score>ranked[family][0]:
                ranked[family]=(score,item)
        top=sorted(ranked.values(),key=lambda x:(-x[0],x[1]["title"]))[:3]
        record=dict(inventory=spec["sha256"],gap=digest(gap),release=False,
                    matches=[dict(score=s,item=i) for s,i in top])
        pin=digest(record)
        target=folder/(pin+".json")
        if not target.exists():
            with target.open("x") as out:
                json.dump(record,out,ensure_ascii=False)
        if digest(json.loads(target.read_bytes()))!=pin:
            raise ValueError("changed asset shortlist")
        gap["unverified_leads"]=dict(receipt=pin,titles=[i["title"][:80] for _,i in top])
