"""Portrait shot planning. The host owns the template, asset catalog and queries."""
import json
import re
import sqlite3
from contextlib import closing
from pathlib import Path

from release_verified import checksum
from template_direction import digest, material

LAYOUTS = {"host", "split", "circle", "paper", "dark", "full_scene", "diagram_host"}
FOOTAGE = {"split", "circle", "full_scene"}
STILL = re.compile(r"静[态止]?(?:图|图片|画面).{0,8}(?:推拉|平移|缩放|放大|拉近|推近)|ken burns|still[- ]image pan", re.I)


def still_reported(value):
    if isinstance(value,dict):
        return any(still_reported(v) for v in value.values())
    if isinstance(value,list):
        return any(still_reported(v) for v in value)
    if not isinstance(value,str):
        return False
    for clause in re.split("[，。；,;]",value):
        match = STILL.search(clause)
        if match and not re.search(r"(未发现|已消除|没有|无|未见|不含|未使用|禁止|排除|no )$",clause[:match.start()],re.I):
            return True
    return False


def template(cfg):
    file = Path(cfg["profile"])
    profile = json.loads(file.read_bytes())
    from portrait_dimensions import STAMP, check_model, CHECK_SHA, CHECKS
    if ("special_checks" in profile or "special_sha256" in profile) and (
            profile.get("special_sha256")!=CHECK_SHA or profile.get("special_checks")!=list(CHECKS)):
        raise ValueError("stale special checks")
    model=profile.get("layer_model")
    check_model(model)
    if "dimension_registry" in profile and (profile["dimension_registry"]!=STAMP or
            not model or model.get("registry")!=STAMP):
        raise ValueError("missing or stale dimension registry")
    if profile["pin"] != cfg["reference_sha256"] or profile["fps"] != 30:
        raise ValueError("template mismatch")
    if profile["canvas"] not in ([720, 1280], [1080, 1920]):
        raise ValueError("unsupported portrait canvas")
    path = Path(cfg.get("portrait_db", file.with_suffix(".sqlite"))).resolve(strict=True)
    with closing(sqlite3.connect(path.as_uri()+"?mode=ro", uri=True)) as db:
        rows = db.execute("SELECT start_ms,end_ms,layout FROM segments WHERE pin=? ORDER BY start_ms",
                          (profile["pin"],)).fetchall()
        if db.execute("select 1 from sqlite_master where type='table' and name='learned_profile'").fetchone():
            expected=db.execute("select profile_digest,segments_digest from learned_profile where pin=?",
                                (profile["pin"],)).fetchone()
            if expected!=(digest(profile),digest(rows)):
                raise ValueError("stale learned profile or segment clock")
        if profile.get("timeline"):
            events=db.execute("select track,start_frame,end_frame,kind,observed from timeline_events where pin=?",
                              (profile["pin"],)).fetchall()
            if digest(sorted(events))!=profile["timeline"]["digest"]:
                raise ValueError("stale template tracks")
            samples={}
            for track,a,b,kind,description in sorted(events):
                group=samples.setdefault(track,[])
                if len(group)<2:
                    group.append(dict(start=a,end=b,kind=kind,observed=description[:100]))
            if not profile.get("layer_model"):
                profile["timeline"]["examples"]=samples
    examples = {}
    end = 0
    for a, b, layout in rows:
        if a != end or b <= a:
            raise ValueError("broken template clock")
        end = b
        if layout in LAYOUTS and layout not in profile.get("exclude", []):
            examples.setdefault(layout, []).append(dict(start=a, end=b))
    if not examples:
        raise ValueError("no template examples")
    return profile, examples


def example(examples, layout, duration):
    return min(examples[layout], key=lambda r: abs(r["end"]-r["start"]-duration))


def groups(captions, target, end):
    rows, first, words = [], 0, []
    for i, (a, b, text) in enumerate(captions):
        if not 0 <= a < b <= end or (i and a < captions[i-1][1]) or not text.strip():
            raise ValueError("bad caption clock")
        words.append([a, b, text])
        last = i == len(captions)-1
        stop = end if last else captions[i+1][0]
        if last or (stop-first >= target and end-stop >= 900) or len(words) >= 3:
            rows.append((first, stop, words))
            words, first = [], stop
    if not rows:
        raise ValueError("no speech")
    return rows


def coverage(shots, profile):
    # Retain the previous 90% composition floor. Only independent filmed
    # sources count. A presenter, diagram or still does not meet this target.
    target = sum(profile["layouts"].get(k,{}).get("pct",0) for k in ("split","circle"))
    actual = 100*sum(s["end"]-s["start"] for s in shots
                     if s["layout"] in ("split","circle") and s.get("asset")
                     and s["asset"].get("motion_probe"))/shots[-1]["end"]
    return dict(actual=round(actual,3),target=target,ok=actual>=.9*target)


class AssetGap(ValueError):
    def __init__(self,requests,coverage=None):
        self.requests,self.coverage = requests,coverage
        super().__init__("missing approved footage: "+json.dumps(requests,ensure_ascii=False))


def rebalance_footage(shots, profile, examples):
    """Keep approved moving sources, adapting framing only on a repair deficit."""
    layouts = [k for k in ("circle", "split") if k in examples]
    if not layouts:
        return
    for i, row in enumerate(shots):
        if coverage(shots, profile)["ok"]:
            return
        if row["layout"] != "full_scene" or not (row.get("asset") or {}).get("motion_probe"):
            continue
        duration = row["end"] - row["start"]
        if "circle" in layouts:
            # Circle preserves the full-height crop and adds a speaker inset.
            layout = "circle"
        else:
            layout = "split"
        shots[i] = dict(row, layout=layout, example=example(examples, layout, duration),
                        reframed_from="full_scene", recheck="crop, inset and subject visibility")


def plan(cfg, end, previous=None, findings=(), *, draft=False):
    profile, examples = template(cfg)
    layouts = profile["layouts"]
    target = max(1500, min(5000, int(layouts["host"]["median_ms"]*.65)))
    transitions = {(r["source"],r["target"]):r["count"] for r in profile.get("transitions", [])}
    used = dict.fromkeys(examples, 0)
    chosen, shots, missing = set(), [], []
    groups_ = groups(cfg["captions"], target, end)
    from portrait_budget import schedule,metric
    blueprint=schedule(cfg,profile,examples,groups_,end)
    if blueprint:
        groups_=[(r["start"],r["end"],r["cues"]) for r in blueprint["rows"]]
        if blueprint["selected"]["issues"]:
            raise AssetGap([dict(action="replan",issues=blueprint["selected"]["issues"],
                                 plan_id=blueprint["id"],metrics=blueprint["selected"])])
    if (not blueprint and len(groups_)>1 and cfg.get("join_closing_cue") is True
            and len(groups_[-1][2])==1 and end-groups_[-2][0]<=7000):
        left,right=groups_[-2:]
        groups_[-2:]=[(left[0],end,left[2]+right[2])]
    if previous and [(s["start"],s["end"]) for s in previous] != [(a,b) for a,b,_ in groups_]:
        raise ValueError("stale repair timeline")
    if previous:
        chosen.update(h for s in previous for h in s.get("retired_assets", []))
        chosen.update(s["asset"]["sha256"] for s in previous if s.get("asset"))
    from portrait_director import RULES,assess_asset,brief,audit,shot_topics,shot_query
    vocabulary=sorted(set(RULES["intents"]).union(cfg.get("visual_intents",{})))
    history=[]
    rejected=[]
    catalog_index = {}
    public_metadata = {}
    for item in cfg.get("catalog", []):
        for tag in set(item["tags"]):
            catalog_index.setdefault(tag, []).append(item)
    reserved={s["asset"].get("sha1") or s["asset"]["source"].split("?")[0]
              for s in (previous or []) if s.get("asset") and
              not any(s["start"]<=f["ms"]<s["end"] for f in findings)}
    for i, (a, b, words) in enumerate(groups_):
        slot=blueprint["rows"][i] if blueprint else None
        fixes = [f for f in findings if a <= f["ms"] < b]
        change=cfg.get("_shot_edits",{}).get(str(a))
        if previous and fixes and change and not change.get("query"):
            row=dict(previous[i],repairs=fixes,cues=words)
            if change.get("caption"):
                row["word_anchors"]={k:v for k,v in row.get("word_anchors",{}).items() if k!=str(change["caption"][0])}
            if change.get("contrast"):
                row["caption_contrast"]=True
            if change.get("style"):
                row["render_style"]={**row.get("render_style",{}),**change["style"]}
            if change.get("title"):
                if row["layout"] in ("paper","dark"):
                    raise ValueError("card requires a layout revision")
                row["graphic_cues"]=[change["title"]]
            if change.get("emphasis"):
                at,word,ms=change["emphasis"]
                row["word_anchors"]={**row.get("word_anchors",{}),str(at):[word,ms]}
            shots.append(row)
            used[row["layout"]]+=b-a
            continue
        if previous and fixes and not change and all(f.get("axis")=="caption_contrast" for f in fixes):
            row=dict(previous[i],caption_contrast=True,repairs=fixes)
            shots.append(row)
            used[row["layout"]]+=b-a
            continue
        if previous and fixes and not change and all(f.get("axis")=="graphic_timing" for f in fixes):
            cards=cfg.get("graphic_cues",{}).get(str(a))
            if not cards or not (previous[i].get("component") or previous[i]["layout"]=="split"):
                raise ValueError("missing timed graphic")
            if any(not a<=at<b or not isinstance(title,str) or not 0<len(title)<=16
                   for at,title in cards) or cards!=sorted(cards):
                raise ValueError("invalid timed graphic")
            row=dict(previous[i],graphic_cues=cards,repairs=fixes)
            shots.append(row)
            used[row["layout"]]+=b-a
            continue
        if previous and fixes and not change and all(f.get("axis") in ("music_mood","music_curve","music_ducking") for f in fixes):
            row=dict(previous[i],repairs=fixes)
            shots.append(row)
            used[row["layout"]]+=b-a
            continue
        if previous and fixes and not change and all(f.get("axis")=="subtitle_sync" for f in fixes):
            anchors=cfg.get("word_anchors",{})
            words_at={}
            for start,stop,text in words:
                if str(start) in anchors:
                    word,at=anchors[str(start)]
                    if not word or word not in text or type(at)!=int or not start<=at<stop:
                        raise ValueError("invalid word anchor")
                    words_at[str(start)]=[word,at]
            if not words_at:
                raise ValueError("word alignment required")
            row=dict(previous[i],word_anchors=words_at,repairs=fixes)
            shots.append(row)
            used[row["layout"]]+=b-a
            continue
        if previous and not fixes:
            row = dict(previous[i],cues=words)
            shots.append(row)
            used[row["layout"]] += b-a
            continue
        text = "".join(w[2] for w in words)
        topics = dict(cfg.get("topics", {}))
        for tag in [*cfg.get("motion",{}).get("queries",{}),*cfg.get("components",{}),
                    *(tag for item in cfg.get("catalog",[]) for tag in item["tags"])]:
            topics.setdefault(tag,[tag])
        tags = [tag for tag, terms in topics.items()
                if any(term and term.casefold() in text.casefold() for term in terms)]
        if slot:
            tags=slot["tags"]
        number = bool(re.search(r"\d", text))
        role = "action" if tags else "evidence" if number else "contrast" if re.search(
            "过去|以前|现在|变成|但是|如果|从前|相比|然而", text) else "narration"
        component = next((cfg.get("components",{}).get(t) for t in tags
                          if cfg.get("components",{}).get(t)),None)
        available = {"host"}
        if number:
            available.update(("dark", "paper"))
        if len(words) > 1:
            available.update(("diagram_host", "paper"))
        from portrait_motion import check_footage
        asset = None
        needs=brief(words,cfg)
        topics_for_shot=shot_topics(words)
        def screened(item):
            if not item or item["sha256"] in chosen:
                return None
            mark=assess_asset(item,needs,history,cfg)
            if mark["source"] in reserved:
                mark["reasons"].append("reserved_source")
            if mark["reasons"]:
                rejected.append(dict(start=a,end=b,sha256=item["sha256"],needs=needs,
                                     reasons=mark["reasons"]))
                return None
            try:
                return dict(item, director_mark=mark, motion_probe=check_footage(item["path"],b-a))
            except ValueError:
                chosen.add(item["sha256"])
                return None
        if slot and slot["layout"] in FOOTAGE:
            component=None
        motion=dict(cfg.get("motion") or {})
        if change and change.get("query"):
            if not cfg.get("allow_public_search") or not motion:
                raise AssetGap([dict(start=a,end=b,action="source_motion",reason="search_not_configured")])
            tags=["repair-"+str(a)]
            motion=dict(motion,queries={tags[0]:dict(query=change["query"])})
        motion["action_vocabulary"]=vocabulary
        wanted = tags if not slot or slot["layout"] in FOOTAGE else []
        if wanted and not (change and change.get("query")):
            queries={}
            for tag in wanted:
                spec=motion.get("queries",{}).get(tag)
                if spec is not None:
                    if "query" not in spec:
                        queries[tag]=spec
                        continue
                    matches=topics.get(tag,[])
                    relevant=[t for t in topics_for_shot if any(
                        l==t["start"] and any(term and term.casefold() in cue.casefold() for term in matches)
                        for l,_,cue in words)]
                    scoped=shot_query(spec,words,relevant,needs,window=[a,b])
                    if scoped:
                        queries[tag]=scoped
            motion=dict(motion,queries=queries)
        for tag in wanted:
            for item in catalog_index.get(tag, []):
                if item["sha256"] in chosen:
                    continue
                asset = screened(material([item],tag,b-a))
                if asset:
                    break
            if asset:
                break
        pending = []
        for tag in wanted:
            if asset:
                break
            if tag in motion.get("queries",{}):
                from motion_source import MotionLibrary, motion_choice
                spec = motion["queries"][tag]
                if "durations" in spec and b-a not in spec["durations"]:
                    continue
                with closing(sqlite3.connect(cfg["search_db"])) as db:
                    library = MotionLibrary(db, cfg["owner"], motion,metadata=public_metadata)
                    request = library.next(tag,b-a)
                    active_spec=spec
                    if not request["candidates"]:
                        from free_motion import expanded
                        extra=expanded(spec) if spec.get("query") else None
                        if extra:
                            active_spec=extra
                            initial=request["log"]
                            library=MotionLibrary(db,cfg["owner"],dict(motion,queries={tag:extra}),
                                                  metadata=public_metadata)
                            request=library.next(tag,b-a)
                            if not request["candidates"]:
                                request=dict(request,log=initial+request["log"])
                    if not request["candidates"]:
                        pending.append(dict(action="motion_unavailable",tag=tag,start=a,end=b,query=spec.get("query"),
                            duration_ms=b-a,log=request["log"],outage=not any(
                                type(row[-1]) is int for row in request["log"])))
                        continue
                    if not request["decision"]:
                        if not cfg.get("asset_command") and not cfg.get("_portrait_host"):
                            pending.append(dict(start=a,end=b,tag=tag,duration_ms=b-a,ticket=request["ticket"],
                                                query_spec=active_spec,action="motion_next"))
                            continue
                        from model_review import CommandReviewer
                        callback=(CommandReviewer(**cfg["asset_command"]).request
                                  if cfg.get("asset_command") else cfg["_portrait_host"])
                        answer=callback(dict(purpose="motion_next",request=request,context=text,needs=needs,
                            shot_topics=topics_for_shot,window=[a,b],
                            action_vocabulary=vocabulary,
                            instruction=("逐一查看全部候选，按 window 和 shot_topics 核对主体、动作和时间。"
                                         "通用素材不能证明具体公司、股价或合同。返回 ticket、selected（候选 ID 或 null）、"
                                         "observations（每个 ID 对应一条真实观察）。选中时另交 visual_evidence，"
                                         "含 candidate（选中 ID）、sha256（选中片段摘要）、at_ms（片内毫秒）和 actions"
                                         "（仅从 action_vocabulary 选择实际看到的动作，不得照抄 needs）。"
                                         "未看到动作填空数组，不匹配选 null 并省略 visual_evidence。")))
                        if answer.get("blocked"):
                            from model_review import HostDisconnected
                            raise HostDisconnected("motion_next")
                        choice=motion_choice(request,answer,b-a,vocabulary)
                        library.call("motion_submit",dict(choice,tag=tag,duration_ms=b-a,ticket=request["ticket"]))
                    if not request["candidates"]:
                        missing.append(dict(action="source_motion",tag=tag,start=a,end=b,reason="no_licensed_candidates"))
                        continue
                    resolved=library.resolve(tag,b-a)
                    if not resolved:
                        pending.append(dict(action="motion_rejected",tag=tag,start=a,end=b,
                                            ticket=request["ticket"],query=spec.get("query")))
                    asset = screened(resolved)
            if asset and asset["sha256"] not in chosen:
                break
            asset = None
        if not asset:
            missing.extend(pending)
        if slot and slot["layout"] in FOOTAGE and not asset:
            missing.append(dict(action="source_motion",start=a,end=b,tags=tags,
                                duration_ms=b-a,layout=slot["layout"],needs=needs,
                                speech=[w[2] for w in words],shot_topics=topics_for_shot,
                                queries=motion.get("queries",{}),plan_id=blueprint["id"]))
            if not draft:
                continue
            # Only a missing footage slot can be reassigned in a diagnostic.
            available={"host"}
            if number and len(words)<=3:
                available.update({"paper","dark"})
            tags=[]
            component=None
        fallback = None
        if asset:
            if asset.get("license")=="CC BY 4.0" and not asset.get("credit"):
                if not asset.get("author"):
                    raise ValueError("missing attribution")
                asset = dict(asset,credit=asset["author"]+" · CC BY 4.0 · 裁切")
            available = set(FOOTAGE)
        elif component and "diagram_host" in examples:
            available = {"diagram_host"}
        elif (tags and previous and previous[i].get("asset")
              and not cfg.get("require_footage", False) and "host" in examples):
            # Only an exhausted replacement may return to the aligned speaker.
            # Pending selection tickets stay blocking, as do strict footage jobs.
            available = {"host"}
            fallback = dict(reason="replacement_exhausted", tags=tags)
        elif tags:
            missing.append(dict(action="source_motion",start=a, end=b, tags=tags,
                                shot_topics=topics_for_shot,queries=motion.get("queries",{})))
            if draft:
                available.intersection_update({"host","paper","dark"})
            elif cfg.get("require_footage", True):
                continue
        choices = available.intersection(examples)
        preferred=slot["layout"] if slot else cfg.get("preferred_layouts",{}).get(str(a))
        if preferred in choices and (not fixes or (slot and all(f.get("axis")=="visual_semantics" for f in fixes))):
            choices={preferred}
        if previous:
            old = previous[i]
            if (not asset or asset == old.get("asset")) and not any(f.get("axis")=="typography" for f in fixes):
                choices.discard(old["layout"])
        if not choices:
            raise AssetGap([dict(start=a,end=b,action="replace_visual",needs=needs,findings=fixes)])
        prior = shots[-1]["layout"] if shots else None

        def rank(k):
            desired = layouts[k]["pct"]*b/100
            semantic = (number and k=="dark") or (role=="contrast" and k=="diagram_host")
            return ((desired-used[k])/target + .7*semantic + .12*transitions.get((prior,k),0)
                    - .7*(k==prior) - .2*abs(layouts[k]["median_ms"]-(b-a))/target)

        layout = max(sorted(choices), key=rank)
        used[layout] += b-a
        if asset:
            history.append(asset["director_mark"])
            chosen.add(asset["sha256"])
        shots.append(dict(start=a, end=b, layout=layout, intent=role,
                          shot_topics=topics_for_shot,
                          example=example(examples,layout,b-a), cues=words,
                          asset=asset, component=component if not asset else None, repairs=fixes))
        titles=[v for v in cfg.get("caption_titles",{}).values() if a<=v[0]<b]
        if titles and layout not in ("dark","paper"):
            shots[-1]["graphic_cues"]=sorted(titles)
        if layout in ("diagram_host","split") and str(a) in cfg.get("graphic_cues",{}):
            cards=cfg["graphic_cues"][str(a)]
            if not cards or any(type(at)!=int or not a<=at<b or not isinstance(title,str)
                                or not 0<len(title)<=16 for at,title in cards) or cards!=sorted(cards):
                raise ValueError("invalid timed graphic")
            shots[-1]["graphic_cues"]=cards
        if layout in ("dark","paper") and number and len(words)>1:
            # A spoken pivot after numeric evidence is not another statistic.
            last = words[-1]
            if re.match(r"^(但|不过|可是|然而|接下来|话说回来)", last[2]) and not re.search(r"\d",last[2]):
                shots[-1]["return_to_host"] = last[0]
        if fallback:
            shots[-1]["fallback"] = fallback
        if previous:
            retired = set(previous[i].get("retired_assets", []))
            if previous[i].get("asset"):
                retired.add(previous[i]["asset"]["sha256"])
            shots[-1]["retired_assets"] = sorted(retired)
    if missing and (cfg.get("asset_inventory") or cfg.get("allow_public_search") is True):
        from portrait_inventory import shortlist
        shortlist(cfg,missing)
    if missing and (blueprint or cfg.get("require_footage", True)
                    or any(r.get("ticket") or r.get("outage") for r in missing)):
        if blueprint:
            missing.append(dict(action="budget_summary",plan_id=blueprint["id"],
                                planned=blueprint["selected"],matched=sum(bool(s.get("asset")) for s in shots),
                                unresolved=sum(r.get("action")=="source_motion" for r in missing)))
        if not draft:
            raise AssetGap(missing+rejected)
        missing.extend(rejected)
    issues=[r for r in audit(shots,cfg) if r["reasons"]]
    if issues:
        raise AssetGap(issues)
    if previous and any(a.get("asset") and not b.get("asset") for a,b in zip(previous,shots)):
        rebalance_footage(shots, profile, examples)
    if blueprint:
        actual=metric(shots,profile,end)
        if actual["issues"]:
            if not draft or not missing:
                raise AssetGap([dict(action="replan",metrics=actual)])
            missing.append(dict(action="replan",metrics=actual))
    return dict(shots=shots, layer_model=profile.get("layer_model"), visual_budget=blueprint, pin=profile["pin"], profile=digest(profile), missing=missing,
                coverage=coverage(shots,profile))


def review(data, cfg):
    profile, examples = template(cfg)
    direction = data["portrait"]
    from portrait_budget import clock,metric
    if direction.get("inputs"):
        composition = direction.get("composition") or {}
        if any(t.get("track")==8 for t in composition.get("tracks") or []):
            raise ValueError("source credit track in review candidate")
        n = sum(b-a for a,b in direction["inputs"]["cuts"])
        if (composition.get("engine") != "hyperframes" or composition.get("version") != "0.10.30"
                or composition.get("frames") != n or composition.get("fps") != 30
                or any(composition.get("audit",{}).get(k)!=v for k,v in
                       dict(decoded=n,black=0,flash=0,unplanned=0).items())
                or not composition.get("tracks") or not composition.get("html")
                or composition.get("audio") != direction.get("mix_sha256",direction.get("music_source",direction["inputs"]["audio"]))):
            raise ValueError("missing or stale portrait composition audit")
    if direction.get("visual_budget"):
        if not clock(direction["shots"],data["captions"]) or metric(direction["shots"],profile,data["shots"][-1][1])["issues"]:
            raise ValueError("invalid visual budget or subtitle clock")
    if (direction.get("layer_model")!=profile.get("layer_model") or direction["profile"] != digest(profile) or direction["pin"] != profile["pin"]
            or [[s["start"],s["end"]] for s in direction["shots"]] != data["shots"]
            or (not direction.get("visual_budget") and [c for s in direction["shots"] for c in s["cues"]] != data["captions"])):
        raise ValueError("unbound portrait plan")
    for s in direction["shots"]:
        if s["example"] not in examples[s["layout"]]:
            raise ValueError("unbound template example")
        if s["layout"] in FOOTAGE:
            item = s.get("asset")
            if not item or not item.get("motion_probe") or checksum(Path(item["path"])) != item["sha256"]:
                raise ValueError("unbound footage")
    if direction.get("coverage") != coverage(direction["shots"], profile):
        raise ValueError("stale coverage calculation")
    return direction


def check_motion(plan, evidence):
    if not isinstance(evidence, list) or len(evidence) != len(plan["shots"]):
        raise ValueError("per-shot motion review required")
    failures = []
    for i, (s, r) in enumerate(zip(plan["shots"], evidence)):
        if (r.get("shot") != i or not s["start"] <= r["ms"] < s["end"]
                or not isinstance(r["observed"],str) or len(r["observed"].strip()) < 6):
            raise ValueError("invalid motion observation")
        expected = ("subject" if s["layout"] in FOOTAGE else
                    "speaker" if s["layout"]=="host" else "animation")
        if r.get("motion") != expected:
            failures.append(dict(ms=r["ms"], observed=r["observed"],
                                 fix="重新选择有主体运动的授权镜头或按语义重编动画，禁止静图推拉"))
    return failures
