"""Video domain extension of the original Resource2Skill WikiAdapter.

The wiki stores discovery metadata, not AgentFactory runtime authority.
Only an operator-bound, built-in capability can execute. No wiki-supplied
commands, paths, code or arbitrary parameters are executed.
"""
from dataclasses import dataclass
import hashlib
import json
from pathlib import Path
import subprocess

from core.skill_wiki.contract import ExecutionResult, NotExecutableReason, WikiAdapter
from core.skill_wiki.registry import WikiRegistry
from core.skill_wiki.bm25 import bm25_pool

CAPABILITIES = Path(__file__).with_name("video_capabilities.json")
DIRECTOR = "director_candidate"
TIERS = ["T1", "T2", "T3", "T4", "T5"]
SEEDS = [
    (DIRECTOR, "T3", "finecut", "Director candidate render", "Render source-bound shots, captions and transitions through the existing StepHarbor director-cycle. Produces a candidate and review packet, not a release.", ["director", "render", "finecut", "transition", "caption"]),
    ("roughcut_reference", "T2", "roughcut", "Semantic rough cut", "Reference: ASR, duplicate/retake detection, cut approval and residual gate. Use existing video-produce contracts.", ["roughcut", "speech", "retake", "duplicate", "asr"]),
    ("caption_reference", "T2", "caption", "Caption correction and timing", "Reference: preserve transcript evidence and verify subtitle alignment before rendering.", ["caption", "subtitle", "alignment", "speech"]),
    ("transition_reference", "T2", "effects", "Transition and motion mechanisms", "Reference: reconstruct timing and motion from template evidence and validate on held-out inputs.", ["transition", "motion", "effects", "animation"]),
    ("template_reference", "T2", "research", "Template media evidence", "Reference: use media-research and independent observation replay; decoded samples do not prove artistic equivalence.", ["template", "research", "evidence", "replay"]),
    ("evaluation_reference", "T2", "evaluation", "Runtime quality feedback", "Reference: use existing finecut runtime and skill evaluation policies; never infer promotion from wiki metadata.", ["evaluation", "quality", "rollback", "holdout"]),
]

# Historical mechanism observations and failed experiments, not executable
# skills or claims of independently verified artistic quality.
EXPERIENCES = json.loads(Path(__file__).with_name("video_experience.json").read_text(encoding="utf-8"))
for experience in EXPERIENCES:
    SEEDS.append(("experience_" + experience["id"], "T2", "experience",
                  experience["id"], experience["status"] + ": " + experience["mechanism"],
                  experience["tags"].split()))


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sha(path):
    with Path(path).open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def entry_for(seed):
    sid, tier, category, name, description, tags = seed
    return dict(skill_id=sid, skill_name=name, tier=tier, category_path=[category],
                source={"type":"manual"}, license=None, exec_ok=None if sid == DIRECTOR else False,
                modalities_present=["text"], schema_version="1.0.0", wash_version="1.0.0",
                applicability=description, tags=tags,
                text={"name":name, "description":description}, agentfactory_origin="builtin_capability_reference")


def seed_registry(registry):
    # Idempotent, no silent replacement of any entry; use original WAL/locking.
    with registry.write_lock():
        registry.replay_wal()
        for seed in SEEDS:
            entry = entry_for(seed)
            sid = entry["skill_id"]
            prior = registry.get(sid)
            require(prior is None or prior == entry, "conflicting skill entry: " + sid)
            directory = registry.skill_dir(sid)
            require(not directory.is_symlink(), "unsafe wiki skill directory")
            if prior is None:
                require(not directory.exists(), "orphan skill directory: " + sid)
                registry.commit_meta(sid, entry)
                registry.put(entry)
    return registry.list_entries()


@dataclass(frozen=True)
class DirectorTarget:
    binary: Path
    python: Path
    provider: Path
    state: Path
    output: Path
    workspace: Path
    state_sha256: str

    @classmethod
    def bind(cls, binary, python, state, output):
        binary, python = (Path(x).resolve(strict=True) for x in (binary, python))
        state = Path(state).resolve(strict=True)
        output = Path(output)
        require(output.is_absolute() and not output.exists() and not output.is_symlink(), "new absolute output required")
        output = output.parent.resolve(strict=True) / output.name
        require(state.stat().st_size <= 32 << 10, "state too large")
        before = sha(state)
        data = json.loads(state.read_text(encoding="utf-8"))
        require(sha(state) == before and data.get("status") == "render_pending", "initial render_pending state required")
        workspace = Path(data["workspace"]).resolve(strict=True)
        require(state.is_relative_to(workspace) and output.is_relative_to(workspace) and output != workspace, "state/output must be inside workspace")
        require(binary.is_file() and python.is_file(), "trusted binary and Python required")
        provider = Path(__file__).resolve().parents[1] / "video"
        return cls(binary, python, provider, state, output, workspace, before)

    def render(self):
        require(sha(self.state) == self.state_sha256, "bound state changed")
        cmd = [str(self.binary), "director-cycle", "-state", str(self.state),
               "-output", str(self.output), "-provider", str(self.provider), "-python", str(self.python)]
        # The existing Go CLI owns the finite StepHarbor DAG and runtime validation.
        # Leave stderr visible; no extra scheduler, shell, or model invocation.
        result = subprocess.run(cmd, check=True, stdout=subprocess.PIPE, timeout=5500)
        require(len(result.stdout) <= 32 << 10, "director receipt too large")
        data = json.loads(result.stdout)
        require(data.get("status") == "awaiting_external_review" and data.get("promotion_allowed") is False,
                "director did not produce a reviewable candidate")
        require(Path(data["workspace"]).resolve() == self.workspace and Path(data["output"]).resolve() == self.output,
                "director receipt target mismatch")
        persisted = self.output / "state.json"
        require(persisted.is_file() and json.loads(persisted.read_text(encoding="utf-8")) == data, "director state missing or inconsistent")
        video = Path(data["video"]).resolve(strict=True)
        request = Path(data["request"]).resolve(strict=True)
        require(video.is_relative_to(self.output) and video.is_file() and video.suffix == ".mp4" and video.stat().st_size > 0,
                "missing rendered candidate")
        require(request.is_relative_to(self.output) and request.is_file() and sha(request) == data["request_sha256"],
                "missing review packet")
        return dict(status="candidate_review_pending", candidate=str(video), video_sha256=sha(video),
                    review_request=str(request), review_request_sha256=sha(request),
                    state=str(persisted), state_sha256=sha(persisted), promotion_allowed=False)


class VideoWikiAdapter(WikiAdapter):
    DOMAIN = "video_editing"

    def __init__(self, registry_root, target=None):
        super().__init__(capabilities_path=CAPABILITIES)
        self._registry = WikiRegistry(root=registry_root, domain=self.DOMAIN)
        self.target = target
        self.check_capability_matrix()
        self.check_discovery_surface()

    def list_tiers(self):
        return list(TIERS)

    def list_categories(self, tier=None, category_path=None, depth=2):
        require(type(depth) is int and 0 <= depth <= 3, "invalid depth")
        tree = {}
        for e in self.list_skills(tier=tier, category_path=category_path, limit=10000):
            node = tree.setdefault(e["tier"], {})
            for category in e["category_path"][:depth]:
                node = node.setdefault(category, {})
        return tree

    def list_skills(self, tier=None, category_path=None, source_type=None, verified_only=False, limit=50):
        require(type(limit) is int and 1 <= limit <= 10000, "invalid listing limit")
        prefix = category_path.split("/") if category_path else []
        entries = self._registry.list_entries()
        return [e for e in entries if (tier is None or e.get("tier") == tier)
                and e.get("category_path", [])[:len(prefix)] == prefix
                and (source_type is None or e.get("source", {}).get("type") == source_type)
                and (not verified_only or e.get("exec_ok") is True)][:limit]

    def get_skill_text(self, skill_id):
        entry = self._registry.get(skill_id)
        if entry is None:
            return {"skill_id":skill_id, "error":"skill not found"}
        return {"skill_id":skill_id, "name":entry.get("skill_name"), "overview":entry.get("applicability",""),
                "tags":entry.get("tags",[]), "status":"reference_only" if skill_id != DIRECTOR else "candidate_capability"}

    def get_skill_code(self, skill_id):
        # No executable code is loaded from a wiki entry.
        return ""

    def get_skill_visual(self, skill_id):
        return {"skill_id":skill_id, "path":None}

    def get_skill_recipe(self, skill_id):
        info = self.get_skill_text(skill_id)
        return dict(info, recipe=info.get("overview",""), source="registry_metadata", promotion_allowed=False)

    def search_skills(self, query, tier=None, category_path=None, k=5):
        require(isinstance(query,str) and 0 < len(query) <= 2000 and type(k) is int and 1 <= k <= 100, "invalid search")
        # Real upstream offline BM25. Its tokenizer is ASCII; the caller can
        # supply translated English terms. No hidden LLM rerank or model API.
        return bm25_pool(self.list_skills(tier=tier, category_path=category_path, limit=10000),
                         query, k, has_visual=lambda _:False, summary_view=lambda e:e)

    def propose_category(self, tier, path, reason, example_skill_id=None):
        return {"accepted":False,"status":"operator_review_required","error":"taxonomy changes are not enabled in this adapter"}

    def render_director_candidate(self, *, skill_id, target_id, **kwargs):
        if skill_id != DIRECTOR or self._registry.get(skill_id) != entry_for(SEEDS[0]):
            return ExecutionResult.not_executable(skill_id, NotExecutableReason.REFERENCE_ONLY)
        if self.target is None or target_id != "local" or kwargs:
            return ExecutionResult.not_executable(skill_id, NotExecutableReason.DOMAIN_CAPABILITY_MISSING,
                                                  message="explicit operator-bound local target and no kwargs required")
        return ExecutionResult.ok(skill_id, "render_director_candidate", target_id, self.target.render())
