"""Template-scoped allocation of timed illustrations and retained-frame checks."""
import os, sqlite3
from pathlib import Path


def media_profile(info):
    catalog_path = os.environ.get("AF_VIDEO_CATALOG")
    if not catalog_path:
        return None, []
    with sqlite3.connect(Path(catalog_path).resolve().as_uri() + "?mode=ro", uri=True) as db:
        if not db.execute("SELECT 1 FROM sqlite_master WHERE type='table' AND name='media_profiles'").fetchone():
            return None, []
        row = db.execute("SELECT reference_sha,media_floor,visual_floor,quarter_floor FROM media_profiles WHERE rule_sha=?",
                         (info["rule"],)).fetchone()
        if not row:
            return None, []
        routes = db.execute("SELECT cue,until_cue,file,title,reason FROM media_routes WHERE rule_sha=? AND source_sha=?",
                            (info["rule"], info["source"])).fetchall()
        return dict(zip(("reference", "media_floor", "visual_floor", "quarter_floor"), row)), routes


def compose_media(scenes, caps, routes, assets, portrait, cuts):
    """Anchor a private editorial selection to unique spoken cues, never guessed seconds."""
    known = {name: pin for name, pin, _, _ in assets}
    positions = {}
    for a, b, text in caps:
        positions.setdefault(text, []).append(a)
    claimed = set()
    planned = []
    for cue, stop, name, title, reason in routes:
        pairs = [(a, b) for a in positions.get(cue, []) for b in positions.get(stop, [])
                 if 45 <= b - a <= 210]
        if len(pairs) != 1:
            raise ValueError("ambiguous or stale media cue: " + cue)
        a, b = pairs[0]
        if (name not in known or known[name] in claimed or not 45 <= b-a <= 210
                or not reason.strip() or not 1 <= len(title.strip()) <= 14
                or any(a < r and l < b for l, r in cuts)):
            raise ValueError("invalid or unverified media selection: " + cue)
        claimed.add(known[name])
        planned.append(dict(start=a, end=b, role="illustration", text=title,
                            asset=name, box=portrait["box"], reason=reason))
    if not planned:
        return scenes
    result = []
    for s in scenes:
        if s["role"] == "illustration":
            continue
        overlaps = [m for m in planned if m["start"] < s["end"] and s["start"] < m["end"]]
        if not overlaps:
            result.append(s)
            continue
        if s["role"] == "metric" and not s.get("intent") and len(overlaps) == 1:
            slot = overlaps[0]
            if slot["start"] <= s["start"] and s["end"] <= slot["end"]:
                slot.setdefault("timed_metrics", []).append((s["start"], s["end"], s["text"]))
                continue
        if s["role"] not in ("emphasis", "index", "push", "question") or s.get("intent"):
            raise ValueError("media would hide required explanation: " + s["text"])
    return link_media(result + planned)


def link_media(scenes):
    result = sorted(scenes, key=lambda x: x["start"])
    for left, right in zip(result, result[1:]):
        if left["end"] > right["start"]:
            raise ValueError("overlapping media route")
        if left["end"] == right["start"] and left["role"] == right["role"] == "illustration":
            left["carry_out"] = right["carry_in"] = True
    return result


def media_distribution(frames, cuts, profile):
    """Use retained frames only. Typography and presenter zooms do not count."""
    rows = []
    for i, (ops, _) in enumerate(frames):
        if any(a <= i < b for a, b in cuts):
            continue
        names = {op for op, _, _ in ops}
        image = "paste" in names and any(op == "cover" and args[0] >= 2 for op, args, _ in ops)
        rows.append((image, image or "clone" in names))
    if len(rows) < 4:
        raise ValueError("empty media timeline")
    def share(items):
        return [round(sum(v) / len(items), 5) for v in zip(*items)]
    q = [share(rows[len(rows)*i//4:len(rows)*(i+1)//4]) for i in range(4)]
    media, visual = share(rows)
    weak = [i+1 for i, (m, v) in enumerate(q) if v < profile["quarter_floor"] or not m]
    if media < profile["media_floor"] or visual < profile["visual_floor"] or weak:
        raise ValueError(f"source relevant media before render: media={media}, visual={visual}, weak quarters={weak}")
    return dict(media=media, visual=visual, quarters=q, frames=len(rows))


def allocate_media(scenes, caps, assets, portrait, cuts):
    """Offer explicit multi-character catalog matches over the whole retained timeline."""
    if not caps:
        return scenes
    plan = [s for s in scenes if s["role"] != "illustration"]
    limit = caps[-1][1]
    def clock(i):
        return i - sum(max(0, min(i, b)-a) for a,b in cuts)
    length = max(1, clock(limit))
    candidates = []
    for i, (start, end, text) in enumerate(caps):
        if any(a <= start < b for a,b in cuts):
            continue
        for file, pin, tags, _ in assets:
            words = [s.strip() for s in tags.split("|") if len(s.strip()) >= 3]
            term = max((w for w in words if w in text), key=len, default="")
            if not term or len(term) > 12:
                continue
            # Hold through a second cue only with another explicit match.
            if i+1 < len(caps) and any(w in caps[i+1][2] for w in words):
                end_at = caps[i+1][1]
            else:
                end_at = end
            stop = min(end_at, start+180)
            if stop-start < 45 or any(start < b and stop > a for a,b in cuts):
                continue
            if any(start < s["end"] and stop > s["start"] for s in plan):
                continue
            title = words[0] if words[0] in text else term
            if title == text:
                title = "聚焦  ·  " + title
            bucket = min(3, 4*clock(start)//length)
            candidates.append((bucket, -len(term), start, stop, file, pin, title, term))
    used = set()
    loads = [0]*4
    while candidates:
        v = min(candidates, key=lambda x: (loads[x[0]], x[1], x[2], x[4]))
        candidates.remove(v)
        q, _, a, b, file, pin, title, term = v
        if pin in used or any(a < s["end"] and b > s["start"] for s in plan):
            continue
        plan.append(dict(start=a, end=b, asset=file, box=portrait["box"],
                         role="illustration", text=title, reason=term))
        loads[q] += b-a
        used.add(pin)
    return link_media(plan)


def chapter_coverage(scenes, frames, cuts):
    """Report retained chapter sizes, excluding text-only overlays."""
    import itertools
    edges = [0] + sorted({s["start"] for s in scenes if s["role"] == "chapter"
                          and 0 < s["start"] < len(frames)}) + [len(frames)]
    chapters = []
    position = 0
    for a,b in zip(edges,edges[1:]):
        states = []
        for i in range(a,b):
            if any(start <= i < end for start,end in cuts):
                continue
            ops = {op for op,_,_ in frames[i][0]}
            states.append("photo" if "paste" in ops else "board" if "clone" in ops else "host")
        if not states:
            continue
        longest = max((sum(1 for _ in run) for kind,run in itertools.groupby(states)
                       if kind == "host"), default=0)
        chapters.append(dict(start=position, frames=len(states), pictures=states.count("photo"),
                             boards=states.count("board"), longest_host=longest))
        position += len(states)
    if any(c["frames"] >= 900 and c["pictures"] == 0 for c in chapters):
        raise ValueError("unillustrated long chapter: " + str(chapters))
    return chapters
