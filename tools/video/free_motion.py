"""Bounded public video query expansion. No paid endpoints or affiliate links."""
import hashlib
import json
import os
import time
from urllib.parse import urlencode, urlsplit
from urllib.request import Request, build_opener, HTTPRedirectHandler
from concurrent.futures import ThreadPoolExecutor

TOPICS=(
    (("semiconductor manufacturing","半导体制造"),
     ("wafer fabrication cleanroom","semiconductor lithography","晶圆加工")),
    (("NAND flash memory","闪存"),
     ("solid state drive assembly","flash storage chips","固态存储")),
    (("datacenter","数据中心"),
     ("server rack maintenance","high performance computing cluster","机房机柜")),
    (("garment overhead conveyor","智能吊挂","衣片流转"),
     ("garment overhead conveyor","garment hanging system","服装吊挂生产线")),
    (("automated guided vehicle","AGV","智能搬运车"),
     ("automated guided vehicle","warehouse pallet AGV","自动导引搬运车")),
)
SITES={"Pexels":("PEXELS_API_KEY","https://api.pexels.com/v1/videos/search","https://www.pexels.com/license/",
                {"videos.pexels.com","player.vimeo.com","www.pexels.com"}),
       "Pixabay":("PIXABAY_API_KEY","https://pixabay.com/api/videos/","https://pixabay.com/service/license-summary/",
                  {"cdn.pixabay.com","pixabay.com"})}

# Commons operators are generated locally, never forwarded to stock APIs.
COMMONS_ALTERNATIVES=(
    ({"gpu cluster","supercomputer racks","ai accelerator","data center server racks",
      "server room","datacenter","storage servers"},('intitle:supercomputing','"supercomputer"','"data center"')),
    ({"nand flash","nand flash memory","flash memory chip","solid state drive","storage array"},
     ('"flash memory"','intitle:SSD','"solid state drive"')),
    ({"wafer fabrication","integrated circuit","semiconductor production line","semiconductor manufacturing"},
     ('Mikrochip','"chip production"','intitle:microchip')),
)


def expanded(spec):
    if "commons_deep" in spec:
        return None
    words={w.casefold() for w in terms(spec)}
    queries=list(dict.fromkeys(q for triggers,options in COMMONS_ALTERNATIVES
                                if words & triggers for q in options))[:5]
    return dict(spec,commons_deep=queries,commons_probe="ogg-video") if queries else None


def terms(spec):
    base=spec["query"].strip()
    extra=next((list(words) for aliases,words in TOPICS if base.casefold() in [a.casefold() for a in aliases]),[])
    words=[base,*spec.get("aliases",[]),*extra]
    if any(not isinstance(w,str) or not 0<len(w)<=100 or "://" in w for w in words):
        raise ValueError("only public topic keywords")
    return list(dict.fromkeys(words))[:6]


def mode():
    return ["free-v2",*[p for p,(key,*_) in SITES.items() if os.environ.get(key)]]


class Direct(HTTPRedirectHandler):
    def redirect_request(self,*a,**kw):
        return None


def request(url,headers,limit):
    with build_opener(Direct).open(Request(url,headers=headers),timeout=14) as r:
        data=r.read(limit+1)
    if len(data)>limit:
        raise ValueError("too large")
    return data


def query(site,q,cache):
    key,endpoint,license_url,domains=SITES[site]
    token=os.environ[key]
    code=hashlib.sha256((site+q).encode()).hexdigest()
    target=cache/(code+".json")
    if target.is_file() and time.time()-target.stat().st_mtime<86400:
        data=json.loads(target.read_bytes())
    else:
        params=dict(per_page=8)
        headers={"User-Agent":"AgentFactory/1.0"}
        if site=="Pixabay":
            params.update(q=q,key=token,safesearch="true")
        else:
            params.update(query=q)
            headers["Authorization"]=token
        raw=request(endpoint+"?"+urlencode(params),headers,1500000)
        data=json.loads(raw)
        if token.encode() not in raw:
            target.write_bytes(raw)
    found=[]
    for hit in data["videos" if site=="Pexels" else "hits"]:
        try:
            if site=="Pexels":
                page,author=hit["url"],hit["user"]["name"]
                files=[(f["width"],f["height"],f["link"]) for f in hit["video_files"] if f["file_type"]=="video/mp4"]
            else:
                page,author=hit["pageURL"],hit["user"]
                files=[(f["width"],f["height"],f["url"]) for f in hit["videos"].values()]
            u=urlsplit(page)
            if not author or u.scheme!="https" or u.netloc not in ({"www.pexels.com","pexels.com"} if site=="Pexels" else {"pixabay.com","www.pixabay.com"}):
                continue
            for w,h,url in sorted(files,key=lambda f:abs(f[0]-1920)):
                if (min(w,h)<720 or max(w,h)>2560 or urlsplit(url).scheme!="https"
                        or urlsplit(url).netloc not in domains or token in url):
                    continue
                found.append(dict(provider=site,source=page,author=author,url=url,title=site+" #"+str(hit["id"]),
                    license=site+" License",license_url=license_url,width=w,height=h,duration=hit["duration"]))
                break
        except (KeyError,TypeError,ValueError):
            continue
    return found


def stock(site,words,ms,cache):
    if not os.environ.get(SITES[site][0]):
        return [],[[site,"key_unavailable"]]
    log=[]
    for q in words[:2]:
        try:
            result=[r for r in query(site,q,cache) if r["duration"]*1000>=ms+300]
            log.append([site,q,len(result)])
            if result:
                return result,log
        except (KeyError,ValueError,TypeError,OSError) as exc:
            log.append([site,type(exc).__name__])
            break
    return [],log


def candidates(spec,ms,cache,commons,log):
    words=terms(spec)
    excluded=spec.get("excluded_sources",[])
    if not isinstance(excluded,list) or not all(isinstance(s,str) and s for s in excluded):
        raise ValueError("invalid excluded sources")
    excluded=set(excluded)
    def eligible(rows):
        found=[]
        for row in rows:
            if row["source"] in excluded:
                log.append(["excluded_source",row["source"]])
            else:
                found.append(row)
        return found
    with ThreadPoolExecutor(max_workers=2) as workers:
        jobs=[workers.submit(stock,s,words,ms,cache) for s in SITES]
        deep=spec.get("commons_deep")
        if deep:
            allowed={q for _,options in COMMONS_ALTERNATIVES for q in options}
            if len(deep)>5 or any(q not in allowed for q in deep):
                raise ValueError("invalid Commons expansion")
        wc=[] if deep else eligible(commons(dict(spec,query=words[0]),log))
        for q in deep or words[1:]:
            if len({r["source"] for r in wc})>=6:
                break
            wc.extend(eligible(commons(dict(query=q,deep=bool(deep)),log)))
        # Rank before applying the download budget. Relevance never grants rights.
        tokens={s.casefold() for q in words for s in q.split() if len(s)>2}
        def rank(row):
            title=row.get("title","").casefold().replace("_"," ")
            return (words[0].casefold() in title,sum(t in title for t in tokens))
        wc.sort(key=rank,reverse=True)
        pools=[wc]
        for job in jobs:
            found,events=job.result()
            log.extend(events)
            pools.append(eligible(found))
    seen=set()
    for i in range(max(map(len,pools))):
        for pool in pools:
            if i<len(pool) and pool[i]["source"] not in seen:
                seen.add(pool[i]["source"])
                yield pool[i]


def stock_download(row,cache,limit):
    site=row["provider"]
    u=urlsplit(row["url"])
    if u.scheme!="https" or u.netloc not in SITES[site][3]:
        raise ValueError("unexpected media host")
    raw=request(row["url"],{"User-Agent":"AgentFactory/1.0"},limit)
    if raw[4:8]!=b"ftyp":
        raise ValueError("not MP4")
    dest=cache/(hashlib.sha256(raw).hexdigest()+".mp4")
    if dest.is_symlink():
        raise ValueError("linked media")
    if not dest.exists():
        dest.write_bytes(raw)
    elif hashlib.sha256(dest.read_bytes()).digest()!=hashlib.sha256(raw).digest():
        raise ValueError("cache changed")
    return dest
