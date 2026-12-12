"""Read original Resource2Skill WikiRegistry without starting a model or agent.

Operator-installed trusted checkout only. Imported entries are candidates;
this adapter never executes skill code or writes to AgentFactory's catalog.
"""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

REVISION = "1d562f932f65a7fe7ecfc40f946ad97b4b4dc866"
SLUG = re.compile(r"[a-z0-9][a-z0-9_]{0,127}")


def require(ok, msg):
    if not ok:
        raise ValueError(msg)


def git(root, *args):
    return subprocess.check_output(["git", "-C", str(root), *args], text=True, timeout=30).strip()


def load_upstream(checkout):
    root = Path(checkout).resolve(strict=True)
    require(git(root, "rev-parse", "--show-toplevel") == str(root), "use Resource2Skill repository root")
    require(git(root, "rev-parse", "HEAD") == REVISION, "Resource2Skill revision mismatch")
    require(not git(root, "status", "--porcelain", "--untracked-files=all", "--", "core", "domains", "skills_wiki"),
            "modified upstream runtime or wiki")
    # Original upstream implementation; do not reproduce registry algorithms.
    sys.path.insert(0, str(root))
    sys.dont_write_bytecode = True
    return root


def inspect(checkout, domain, skill=None, limit=100):
    require(SLUG.fullmatch(domain) and (skill is None or SLUG.fullmatch(skill)), "invalid domain or skill ID")
    require(type(limit) is int and 1 <= limit <= 500, "invalid entry limit")
    root = load_upstream(checkout)
    from core import list_domains
    from core.skill_wiki import WikiRegistry
    require(domain in list_domains(), "domain absent from pinned upstream")
    wiki = root / "skills_wiki" / domain
    index = wiki / "index.json"
    require(index.is_file() and index.resolve() == index, "upstream wiki index missing or unsafe")
    require(index.stat().st_size <= 64 << 20, "wiki index too large")
    before = hashlib.sha256(index.read_bytes()).hexdigest()
    registry = WikiRegistry(root=wiki, domain=domain)
    if skill is None:
        entries = registry.list_entries()
        total = len(entries)
        entries = entries[:limit]
    else:
        entry = registry.get(skill)
        require(entry is not None, "skill not found")
        total = 1
        entries = [entry]
    require(hashlib.sha256(index.read_bytes()).hexdigest() == before, "wiki changed during inspection")
    return dict(schema="agentfactory.resource2skill-inspection/v1", upstream_revision=REVISION,
                domain=domain, index_sha256=before, total_entries=total, entries=entries,
                status="candidate_only", promotion_allowed=False, code_executed=False)


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--checkout", required=True, type=Path)
    ap.add_argument("--domain", required=True)
    ap.add_argument("--skill")
    ap.add_argument("--limit", type=int, default=100)
    args = ap.parse_args()
    print(json.dumps(inspect(**vars(args)), ensure_ascii=False, allow_nan=False))


if __name__ == "__main__":
    main()
