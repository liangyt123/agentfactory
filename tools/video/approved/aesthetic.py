"""Bound visual evidence and limited scene edits for the external host."""

import hashlib, json, sqlite3, sys
from pathlib import Path
import cv2 as cv
import numpy as np

if "media_distribution" not in globals():
    from media_plan import media_distribution, chapter_coverage

if "validate_delivery" not in globals():  # standalone worker, outside the embedded CLI
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
    from delivery_gate import validate_delivery


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def write(path, obj):
    path.write_text(json.dumps(obj, ensure_ascii=False, sort_keys=True))


def actions(commands):
    choices = set()
    for op, args, kw in commands:
        if op == "strip" and not kw.get("contrast"):
            choices.add("contrast")
        if op == "circle" and kw.get("box"):
            choices.update(["raise_face", "lower_face"])
        if op == "slide" or (op == "text" and "scale" in kw and "op" in kw):
            choices.add("faster_entry")
    return sorted(choices)


def change(commands, action):
    for op, args, kw in commands:
        if op == "strip" and action == "contrast":
            kw["contrast"] = True
        if op == "circle" and kw.get("box") and action in ("raise_face", "lower_face"):
            x, y, side = kw["box"]
            delta = round(side * 0.045) * (1 if action == "raise_face" else -1)
            kw["box"] = [x, max(0, min(960 - side, y + delta)), side]
        if op == "slide" and action == "faster_entry" and args[1] >= 0:
            args[1] *= 1.6


def edit_scene(frames, action):
    # Resample numeric keyframes only after their aligned speech onset.
    tracks = {}
    for ops, _ in frames:
        change(ops, action)
        if action == "faster_entry":
            for op, args, kw in ops:
                if op == "text" and "scale" in kw and "op" in kw and kw["op"] > 0:
                    tracks.setdefault(tuple(args[:3]), []).append(kw)
    for track in tracks.values():
        values = [(kw["op"], kw["scale"]) for kw in track]
        for i, kw in enumerate(track):
            kw["op"], kw["scale"] = values[min(len(track), round((i + 1) * 1.6)) - 1]


def audit_evidence(root, director, project, policy, cuts=()):
    scenes = director["scenes"]
    result = director["semantic"]["decisions"]["quality"]
    facts = result["facts"]
    media = []
    shapes = []
    for s in scenes:
        if s["role"] == "illustration":
            file, pin = project["images"][s["image"] - 2]
            if (
                file != s["asset"]
                or not s.get("credit")
                or sha(root / file) != pin
                or any(m["sha"] == pin for m in media)
            ):
                raise ValueError("unverified or repeated asset")
            media.append(dict(file=file, sha=pin, source=s["credit"], frame=s["start"]))
        if s.get("intent") in ("flow", "amplify", "feedback", "balance"):
            seq = project["frames"][s["start"] : s["end"]]
            traces = {
                json.dumps(
                    [
                        (op, args)
                        for op, args, _ in ops
                        if op in ("line", "dot") or op == "plate" and args[2] >= 600
                    ]
                )
                for ops, _ in seq
            }
            if len(traces) < 12:
                raise ValueError("static explanatory diagram")
            shapes.append(s["intent"])
    if any(
        f["kind"] not in shapes for f in facts if f["kind"] not in ("contrast", "focus")
    ):
        raise ValueError("mechanism missing from rendered plan")
    if (
        len(project["frames"]) >= policy["quality"]["long_frames"]
        and not media
        and not shapes
    ):
        raise ValueError("illustrative coverage missing")
    profile = director["semantic"].get("media_profile")
    distribution = None
    if profile:
        distribution = media_distribution(project["frames"], cuts, profile)
        chapters = chapter_coverage(scenes, project["frames"], cuts)
        if chapters != director["semantic"].get("media_chapters", chapters):
            raise ValueError("chapter coverage changed")
        if distribution != director["semantic"]["media_distribution"]:
            raise ValueError("media distribution changed")
        for s in scenes:
            if s["role"] == "illustration":
                for ops, _ in project["frames"][s["start"]:s["end"]]:
                    if not any(op == "cover" and args[0] == s["image"] for op,args,_ in ops):
                        raise ValueError("planned image missing from frame")
    return dict(
        distribution=distribution,
        chapters=chapters if profile else [],
        media=media,
        motion=shapes,
        counts=result["counts"],
        coverage=result["push_share"],
        status="verified",
    )


def collect(root, movie, director, project, identity, cuts):
    frames = project["frames"]
    ids = [i for i in range(len(frames)) if not any(a <= i < b for a, b in cuts)]
    wanted = set(ids[::60] + ids[-1:])
    from bisect import bisect_left

    seams = sorted(
        {bisect_left(ids, j) for j, _ in project.get("source_jumps", [])}
        | {bisect_left(ids, b) for _, b in cuts}
    )
    windows = []
    for pos in seams:
        if 0 < pos < len(ids):
            window = ids[max(0, pos - 15) : pos + 16]
            wanted.update(window)
            windows.append([ids[pos - 1], ids[pos]])
    choices = []
    rule = json.loads((root / "rule.json").read_bytes())
    policy = json.loads((root / "narrative.yaml").read_bytes())
    quality = (
        audit_evidence(root, director, project, policy, cuts)
        if policy.get("version") == 2 and director.get("semantic")
        else None
    )
    baseline = rule["sustained_cadence"]
    spans = []
    for scene in director["scenes"]:
        a, b = scene["start"], scene["end"]
        left, right = bisect_left(ids, a), bisect_left(ids, b)
        if right - left < 4:
            raise ValueError("unreadable scene after cuts")
        wanted.update([ids[left + 2], ids[(left + right) // 2], ids[right - 3]])
        role = scene["role"]
        layout = (
            "full-graphic"
            if role in ("sequence", "chapter", "number")
            else "presenter-with-graphic" if role != "push" else "presenter"
        )
        if role == "illustration" and not scene.get("image"):
            raise ValueError("unmatched asset")
        spans.append(
            dict(
                frame=a,
                layout=layout,
                duration=right - left,
                cadence=(
                    "fast"
                    if right - left < baseline["p25_frames"]
                    else "hold" if right - left > baseline["p90_frames"] else "body"
                ),
                title=scene["text"],
                asset=scene.get("asset"),
            )
        )
        choices.append(actions(cmd for ops, _ in frames[a:b] for cmd in ops))
    stream = cv.VideoCapture(str(movie))
    tiles, sheets, sampled = [], [], []
    for idx, i in enumerate(ids):
        if not stream.grab():
            raise ValueError("short master")
        if i not in wanted:
            continue
        ok, img = stream.retrieve()
        if not ok:
            raise ValueError("missing sampled frame")
        sampled.append(i)
        tile = cv.resize(img, (204, 360), interpolation=cv.INTER_AREA)
        cv.putText(tile, str(i), (4, 20), cv.FONT_HERSHEY_SIMPLEX, 0.52, (0, 0, 0), 4)
        cv.putText(
            tile, str(i), (4, 20), cv.FONT_HERSHEY_SIMPLEX, 0.52, (255, 255, 255), 1
        )
        tiles.append(tile)
        if len(tiles) == 12 or idx == len(ids) - 1:
            while len(tiles) % 4:
                tiles.append(np.zeros_like(tile))
            path = root / f"sheet-{len(sheets):02d}.jpg"
            if not cv.imwrite(
                str(path),
                np.vstack(
                    [np.hstack(tiles[j : j + 4]) for j in range(0, len(tiles), 4)]
                ),
            ):
                raise ValueError("sheet write failed")
            sheets.append(sha(path))
            tiles.clear()
    if stream.grab():
        raise ValueError("long master")
    stream.release()
    write(
        root / "visual.json",
        dict(
            quality=quality,
            joins=windows,
            shot_comparison=spans,
            template_cadence=baseline,
            review_requirements=policy["prompt_rules"],
            bridges=project.get("bridges", []),
            identity=identity,
            sheets=sheets,
            sampled=sampled,
            actions=choices,
            scenes=[[s["start"], s["end"], s["role"]] for s in director["scenes"]],
            captions=director["captions"],
            theme=project["preferences"].get("theme"),
        ),
    )


def repair_local(root, pin):
    import os
    prior = Path(os.environ["AF_RENDER_CACHE"])
    if sha(prior / "result.json") != os.environ["AF_RENDER_PIN"]:
        raise ValueError("unbound prior render")
    result = json.loads((prior / "result.json").read_bytes())
    if sha(prior / "project.json") != result["verification"]["project"]:
        raise ValueError("unbound prior project")
    if sha(root / "project.json") != pin:
        raise ValueError("unbound regenerated project")
    # Keep earlier local repairs only while their source project is identical.
    old = prior / "local-repair.json"
    base = json.loads(old.read_bytes())["base"] if old.exists() else result["verification"]["project"]
    if base != pin:
        print("Regenerated edit changed; require fresh visual decisions", flush=True)
        return
    project = json.loads((prior / "project.json").read_bytes())
    director = json.loads((root / "director.yaml").read_bytes())
    edits = json.loads(os.environ["AF_LOCAL_REPAIR"])
    if director["project_sha"] != pin or not edits:
        raise ValueError("missing local edit evidence")
    for item in edits:
        idx = item["scene"]
        if type(idx) is not int or not 0 <= idx < len(director["scenes"]):
            raise ValueError("unknown target")
        scene = director["scenes"][idx]
        frames = project["frames"][scene["start"]:scene["end"]]
        if not any(item["action"] in actions(ops) for ops, _ in frames):
            raise ValueError("unsupported repair")
        edit_scene(frames, item["action"])
    write(root / "project.json", project)
    updated = sha(root / "project.json")
    if updated == result["verification"]["project"]:
        raise ValueError("unchanged local edit")
    record = dict(base=base, parent=result["sha"], edits=edits)
    write(root / "local-repair.json", record)
    director.update(project_sha=updated, local_repair=record)
    write(root / "director.yaml", director)
    with sqlite3.connect(root / "run.sqlite") as db:
        db.execute("INSERT INTO director VALUES (?,?)",
                   (sha(root / "director.yaml"), (root / "director.yaml").read_text()))


def main(mode, root, pin):
    if mode == "repair-local":
        return repair_local(root, pin)
    def read(name):
        return json.loads((root / name).read_bytes())

    movie = root / "pending-review.mp4"
    d, p, r = read("director.yaml"), read("project.json"), read("result.json")
    identity = {
        name: sha(root / name)
        for name in (
            "pending-review.mp4",
            "project.json",
            "director.yaml",
            "rule.json",
            "result.json",
            "decoded.json",
        )
    }
    if not (
        identity["pending-review.mp4"] == r["sha"]
        and identity["director.yaml"] == r["director"]
        and identity["project.json"]
        == pin
        == d["project_sha"]
        == r["verification"]["project"]
        and not read("decoded.json")["failures"]
    ):
        raise ValueError("unbound edit")
    if d.get("semantic", {}).get("policy"):
        for name in ("narrative.yaml", "audio-seconds.json", "verification.json", "speech-continuity.json"):
            identity[name] = sha(root / name)
        if (
            d["semantic"]["policy"] != identity["narrative.yaml"]
            or r["soundcheck"]["failed"]
            or r["soundcheck"].get("continuity") != identity["speech-continuity.json"]
            or read("speech-continuity.json")["missing_ms"]
            or r["soundcheck"]["digest"] != identity["audio-seconds.json"]
        ):
            raise ValueError("stale policy or audio audit")
    if mode == "collect":
        return collect(root, movie, d, p, identity, r["verification"]["cuts"])
    v, manifest = read("verdict.json"), read("visual.json")
    if v["manifest"] != sha(root / "visual.json") or manifest["identity"] != identity:
        raise ValueError("stale visual review")
    result = v["result"]
    with sqlite3.connect(root / "run.sqlite") as db:
        db.execute(
            "CREATE TABLE IF NOT EXISTS visual_reviews(movie TEXT PRIMARY KEY,receipt TEXT,manifest TEXT)"
        )
        row = (
            r["sha"],
            (root / "verdict.json").read_text(),
            (root / "visual.json").read_text(),
        )
        if mode == "record":
            db.execute("INSERT INTO visual_reviews VALUES(?,?,?)", row)
            return
        if (
            db.execute(
                "SELECT * FROM visual_reviews WHERE movie=?", (r["sha"],)
            ).fetchone()
            != row
        ):
            raise ValueError("review receipt changed")
    if mode == "deliver" and result["status"] == "accept":
        validate_delivery(root, v, r["sha"])
        write(
            root / "editorial.json",
            dict(status="sampled_visual_accept", sha=r["sha"], receipt=v),
        )
        movie.rename(root / "review.mp4")
        return
    if mode != "revise" or result["status"] != "revise" or v["round"] != 0:
        raise ValueError("unapproved review transition")
    for note in result["notes"]:
        i = note["scene"]
        scene = d["scenes"][i]
        if note["action"] not in manifest["actions"][i]:
            raise ValueError("unsupported edit")
        edit_scene(p["frames"][scene["start"] : scene["end"]], note["action"])
    old = root / "pass-0"
    old.mkdir()
    for f in [
        *root.glob("sheet-*.jpg"),
        *(
            root / n
            for n in (
                "project.json",
                "director.yaml",
                "verdict.json",
                "visual.json",
                "pending-review.mp4",
                "result.json",
                "verification.json",
                "candidate.mp4",
                "decoded.json",
                "decode-proof.json",
                "recheck.json",
                "credits.txt",
                "effects.json",
                "music.f32",
                "mix.f32",
            )
        ),
    ]:
        if f.exists():
            f.rename(old / f.name)
    write(root / "project.json", p)
    d.update(project_sha=sha(root / "project.json"), visual_revision=v)
    if d["project_sha"] == pin:
        raise ValueError("no change")
    write(root / "director.yaml", d)
    with sqlite3.connect(root / "run.sqlite") as db:
        db.execute(
            "INSERT INTO director VALUES (?,?)",
            (sha(root / "director.yaml"), (root / "director.yaml").read_text()),
        )


if __name__ == "__main__":
    main(sys.argv[1], Path(sys.argv[2]), sys.argv[3])
