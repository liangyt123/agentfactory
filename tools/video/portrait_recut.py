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
    if profile["pin"] != cfg["reference_sha256"] or profile["fps"] != 30:
        raise ValueError("template mismatch")
    if profile["canvas"] not in ([720, 1280], [1080, 1920]):
        raise ValueError("unsupported portrait canvas")
    path = Path(cfg.get("portrait_db", file.with_suffix(".sqlite"))).resolve(strict=True)
    with closing(sqlite3.connect(path.as_uri()+"?mode=ro", uri=True)) as db:
        rows = db.execute("SELECT start_ms,end_ms,layout FROM segments WHERE pin=? ORDER BY start_ms",
                          (profile["pin"],)).fetchall()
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


def plan(cfg, end, previous=None, findings=()):
    profile, examples = template(cfg)
    layouts = profile["layouts"]
    target = max(1500, min(5000, int(layouts["host"]["median_ms"]*.65)))
    transitions = {(r["source"],r["target"]):r["count"] for r in profile.get("transitions", [])}
    used = dict.fromkeys(examples, 0)
    chosen, shots, missing = set(), [], []
    groups_ = groups(cfg["captions"], target, end)
    if previous and [(s["start"],s["end"]) for s in previous] != [(a,b) for a,b,_ in groups_]:
        raise ValueError("stale repair timeline")
    if previous:
        chosen.update(s["asset"]["sha256"] for s in previous if s.get("asset"))
    for i, (a, b, words) in enumerate(groups_):
        fixes = [f for f in findings if a <= f["ms"] < b]
        if previous and not fixes:
            row = previous[i]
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
        def screened(item):
            if not item or item["sha256"] in chosen:
                return None
            try:
                return dict(item, motion_probe=check_footage(item["path"],b-a))
            except ValueError:
                chosen.add(item["sha256"])
                return None
        for tag in tags:
            catalog = [r for r in cfg.get("catalog", []) if r["sha256"] not in chosen]
            for item in catalog:
                asset = screened(material([item],tag,b-a))
                if asset:
                    break
            if not asset and cfg.get("motion") and tag in cfg["motion"]["queries"]:
                from motion_source import MotionLibrary
                spec = cfg["motion"]["queries"][tag]
                if "durations" in spec and b-a not in spec["durations"]:
                    continue
                with closing(sqlite3.connect(cfg["search_db"])) as db:
                    library = MotionLibrary(db, cfg["owner"], cfg["motion"])
                    request = library.next(tag,b-a)
                    if request["candidates"] and not request["decision"]:
                        if not cfg.get("asset_command"):
                            missing.append(dict(start=a,end=b,tag=tag,ticket=request["ticket"],
                                                action="motion_next"))
                            break
                        from model_review import CommandReviewer
                        answer = CommandReviewer(**cfg["asset_command"]).request(
                            dict(purpose="motion_next",request=request,context=text))
                        library.call("motion_submit",dict(tag=tag,duration_ms=b-a,
                            ticket=answer["ticket"],selected=answer["selected"],
                            observations=answer["observations"]))
                    asset = screened(library.resolve(tag,b-a))
            if asset and asset["sha256"] not in chosen:
                break
            asset = None
        if asset:
            if asset.get("license")=="CC BY 4.0" and not asset.get("credit"):
                if not asset.get("author"):
                    raise ValueError("missing attribution")
                asset = dict(asset,credit=asset["author"]+" · CC BY 4.0 · 裁切")
            available = set(FOOTAGE)
        elif component and "diagram_host" in examples:
            available = {"diagram_host"}
        elif tags:
            missing.append(dict(start=a, end=b, tags=tags))
            if cfg.get("require_footage", True):
                continue
        choices = available.intersection(examples)
        if previous:
            old = previous[i]
            if (not asset or asset == old.get("asset")) and not any(f.get("axis")=="typography" for f in fixes):
                choices.discard(old["layout"])
        if not choices:
            raise ValueError(f"no eligible revision at {a} ms")
        prior = shots[-1]["layout"] if shots else None

        def rank(k):
            desired = layouts[k]["pct"]*b/100
            semantic = (number and k=="dark") or (role=="contrast" and k=="diagram_host")
            return ((desired-used[k])/target + .7*semantic + .12*transitions.get((prior,k),0)
                    - .7*(k==prior) - .2*abs(layouts[k]["median_ms"]-(b-a))/target)

        layout = max(sorted(choices), key=rank)
        used[layout] += b-a
        if asset:
            chosen.add(asset["sha256"])
        shots.append(dict(start=a, end=b, layout=layout, intent=role,
                          example=example(examples,layout,b-a), cues=words,
                          asset=asset, component=component if not asset else None, repairs=fixes))
    if missing and cfg.get("require_footage", True):
        raise AssetGap(missing)
    return dict(shots=shots, pin=profile["pin"], profile=digest(profile), missing=missing,
                coverage=coverage(shots,profile))


def review(data, cfg):
    profile, examples = template(cfg)
    direction = data["portrait"]
    if (direction["profile"] != digest(profile) or direction["pin"] != profile["pin"]
            or [[s["start"],s["end"]] for s in direction["shots"]] != data["shots"]
            or [c for s in direction["shots"] for c in s["cues"]] != data["captions"]):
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
