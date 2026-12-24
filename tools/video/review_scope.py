"""Review scope comes from the render timeline, never from a reviewer."""
import json
import re
from release_verified import checksum

VERSION = "av-five-v1"
NUMBER = re.compile(r"[+-]?\d+(?:,\d{3})*(?:\.\d+)?(?:%|％|亿元|万元|亿|万|元|年|月|日|号|强|个|台|秒|克|平方米|倍|人|件)?")
RULES = {
    "template": "Compare full reference and candidate with paired times. Examine headroom, portrait borders, typography, hierarchy, asset authenticity, transition motivation, motion and mix. Respect approved preferences.",
    "shots": "Inspect EVERY shot at entry, midpoint, exit and across both joins. Check clipping, composition, motion physics, repeated stock, still-image pans, text flashes and cuts. Distinguish footage, still, animation and composite.",
    "semantics": "Listen to EVERY phrase and compare spoken meaning, subtitle and visual action. Check all numeric states including brief counters and units. Flag unrelated decoration, ungrounded figures and missing cause/effect.",
    "viewer": "Watch uninterrupted with sound in order as a first-time viewer. No script or prior verdicts. Explain the hook, logical leaps, attention drops, speech seams, music masking, repetition and ending.",
    "challenge": "Independently try to disprove readiness. Revisit every transition and number, seek contradictory intermediate frames, incorrect labels, false realism, abrupt audio, and weak payoffs. Report all defects, not just highlights.",
}
AXES = {
    "template": ["framing","type","composition","assets","motion","mix"],
    "shots": ["framing","materials","physics","transitions","continuity"],
    "semantics": ["speech","captions","visual_meaning","numbers","units"],
    "viewer": ["hook","logic","readability","pace","speech","attention","ending"],
    "challenge": ["counterexamples","information_value","audio","consistency","payoff"],
}
CONTRACT = """ Report ALL findings in issues [{ms,severity P0/P1/P2,cause,fix}], [] if clean. Any issue requires reject and timed fixes. Report a timed issue for every failed check. For each scope row return checks in exact order, one per id with id, ok boolean, and a concrete observation string per field in required_fields. For semantic rows also return heard_numbers, caption_numbers and visual_states. First two are ordered arrays of normalized number+unit strings, visual_states lists every distinct relevant displayed value including intermediates, [] only when no graphic number. Normalize equivalent speech using the supplied notation. Report missing/extra phrases or shots as P0. Never infer playback from this list."""
FIELDS = {"shots":["entry","middle","exit","join","material"],
          "semantics":["spoken","subtitle","visual","meaning"],
          "challenge":["hypothesis","countercheck"]}


def scope(root, movie):
    def read(name):
        path = root/name
        checksum(path)
        return json.loads(path.read_bytes())
    if (root/"trial.json").exists():
        trial = read("trial.json")
        if trial.get("sha256")!=movie["sha"]:
            raise ValueError("changed candidate")
        if not trial.get("scope_sha256") or checksum(root/"scope.json") != trial["scope_sha256"]:
            raise ValueError("missing pinned trial timeline")
        data = read("scope.json")
        if data["sha256"] != movie["sha"]:
            raise ValueError("stale trial timeline")
        shots, captions = data["shots"], data["captions"]
    else:
        identity = read("visual.json")["identity"]
        for name in ("director.yaml","verification.json"):
            if identity.get(name) != checksum(root/name):
                raise ValueError("unbound production timeline")
        d, v = read("director.yaml"), read("verification.json")
        if abs(round(v["frames"]*1000/30)-movie["ms"])>34:
            raise ValueError("unexpected production duration")
        def ms(n):
            return min(movie["ms"],round((n-sum(max(0,min(n,b)-a) for a,b in v["cuts"]))*1000/30))
        edges = sorted({0,movie["ms"],*[ms(s[k]) for s in d["scenes"] for k in ("start","end")],
                        *[ms(a) for a,b in v["cuts"]]})
        shots = list(zip(edges,edges[1:]))
        captions = [(ms(a),ms(b),t) for a,b,t in d["captions"] if ms(b)>ms(a)]
    result = {}
    for role,rows in (("shots",shots),("semantics",captions)):
        end = 0
        items = []
        for i,row in enumerate(rows):
            a,b = row[:2]
            if (type(a)!=int or type(b)!=int or not end<=a<b<=movie["ms"]
                    or role=="shots" and a!=end):
                raise ValueError("invalid coverage clock")
            end = b
            item = dict(id=role+str(i),start=a,end=b)
            if role=="semantics":
                if not isinstance(row[2],str) or not row[2].strip():
                    raise ValueError("empty caption")
                item.update(text=row[2],numbers=NUMBER.findall(row[2]))
            items.append(item)
        if not items or role=="shots" and end!=movie["ms"]:
            raise ValueError("incomplete review inventory")
        result[role]=items
    result["challenge"]=result["shots"]+[r for r in result["semantics"] if r["numbers"]]
    return result


def validate_checks(req,answer,observation):
    issues = answer.get("issues")
    if not isinstance(issues,list) or (answer["status"]=="reject") != bool(issues):
        raise ValueError("unreported or unresolved issues")
    for issue in issues:
        if (issue["severity"] not in ("P0","P1","P2") or type(issue["ms"])!=int
                or not 0<=issue["ms"]<req["media"]["candidate"]["ms"]):
            raise ValueError("invalid finding")
        for k in ("cause","fix"):
            if not isinstance(issue[k],str) or not issue[k].strip():
                raise ValueError("incomplete finding")
    if req["role"] not in FIELDS:
        return
    rows,checks = req["scope"],answer.get("checks")
    if not rows or not isinstance(checks,list) or len(rows)!=len(checks):
        raise ValueError("missing evidence")
    for row,c in zip(rows,checks):
        if row["id"]!=c["id"] or type(c["ok"])!=bool:
            raise ValueError("wrong evidence order")
        for key in FIELDS[req["role"]]:
            observation(c[key])
        if "numbers" in row and req["role"]=="semantics":
            nums = row["numbers"]
            states = c["visual_states"]
            if not all(isinstance(c[k],list) for k in ("visual_states","heard_numbers","caption_numbers")):
                raise ValueError("invalid number evidence")
            if c["ok"] and (c["heard_numbers"]!=nums or c["caption_numbers"]!=nums
                            or any(v not in nums for v in states)):
                raise ValueError("number or unit mismatch")
        if not c["ok"] and not any(row["start"]<=i["ms"]<row["end"] for i in issues):
            raise ValueError("failed check needs timed finding")
