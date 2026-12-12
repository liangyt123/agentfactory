"""Offline Resource2Skill video editing discovery and explicit candidate rendering."""
import argparse
import json
from pathlib import Path
import sys

# Isolated invocation: only trusted adjacent modules, not the work directory.
sys.path.insert(0, str(Path(__file__).resolve().parent))
from resource2skill import load_upstream, REVISION


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--checkout", required=True, type=Path)
    p.add_argument("--wiki", required=True, type=Path)
    sub = p.add_subparsers(dest="action", required=True)
    sub.add_parser("seed")
    sub.add_parser("list")
    sub.add_parser("production-context")
    q = sub.add_parser("search")
    q.add_argument("--query", required=True)
    q.add_argument("--category")
    q.add_argument("--limit", type=int, default=5)
    q = sub.add_parser("inspect")
    q.add_argument("--skill", required=True)
    q = sub.add_parser("render")
    for key in ("binary","python","state","output"):
        q.add_argument("--"+key, type=Path, required=True)
    q.add_argument("--execute", action="store_true", required=True)
    a = p.parse_args()
    root = load_upstream(a.checkout)
    wiki = a.wiki.resolve()
    if not a.wiki.is_absolute() or wiki == root or wiki.is_relative_to(root) or root.is_relative_to(wiki):
        raise ValueError("private absolute wiki directory must be separate from upstream")
    from video_wiki_adapter import VideoWikiAdapter, DirectorTarget, seed_registry, DIRECTOR
    target = DirectorTarget.bind(a.binary,a.python,a.state,a.output) if a.action == "render" else None
    adapter = VideoWikiAdapter(wiki, target)
    if a.action == "seed":
        result = seed_registry(adapter._registry)
    elif a.action == "list":
        result = adapter.list_skills()
    elif a.action == "production-context":
        # Actual pinned upstream registry + BM25; no private media or
        # transcript is passed to the registry. Search hints only.
        seed_registry(adapter._registry)
        queries = ["presenter circle flash blur transition", "layers depth plate document stack keyframes",
                   "caption cue timing rhythm evaluation regression"]
        hits = {}
        for query in queries:
            for entry in adapter.search_skills(query, category_path="experience", k=6):
                sid = entry["skill_id"]
                hits[sid] = adapter.get_skill_recipe(sid)
        result = dict(schema="agentfactory.video-production-context/v1",
                      upstream_revision=REVISION, entries=list(hits.values()),
                      promotion_allowed=False)
    elif a.action == "search":
        result = adapter.search_skills(a.query, category_path=a.category, k=a.limit)
    elif a.action == "inspect":
        result = adapter.get_skill_recipe(a.skill)
    else:
        result = adapter.apply_skill(DIRECTOR, "local")
    print(json.dumps(result, ensure_ascii=False, allow_nan=False))
    return 2 if a.action == "render" and result.get("success") is not True else 0


if __name__ == "__main__":
    raise SystemExit(main())
