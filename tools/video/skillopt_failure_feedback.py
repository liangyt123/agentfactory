"""Scope reflection to a joined narration, template and development-render observation."""
import json
import re

from editorial_regression import read
from skillopt_media_acceptance import _file, file_sha, read_media_manifest

HASH = re.compile(r"[0-9a-f]{64}")
VISUALS = {"presenter-with-graphic", "full-graphic", "montage"}


def feedback_training(root, receipt, manifest_path, skill_sha):
    manifest = read_media_manifest(manifest_path)
    if (receipt.get("schema") != "agentfactory.skillopt-media-acceptance/v1"
            or receipt.get("skill_sha256") != skill_sha
            or receipt.get("holdout_sha256") != file_sha(manifest_path)
            or type(receipt.get("accepted")) is not bool):
        raise ValueError("feedback must bind the verified Skill and media manifest")
    if receipt["accepted"]:
        return None
    cases = {c["id"]: c for c in manifest["holdout"]}
    for case in receipt["cases"]:
        key = case["id"]
        if not isinstance(key, str) or not re.fullmatch(r"[a-z0-9-]{1,45}", key) or key not in cases:
            raise ValueError("unknown feedback case")
        if case["status"] != "production_rejected":
            continue
        row = cases[key]
        evidence = root/key/"skillopt-evidence.json"
        if not evidence.exists() and not evidence.is_symlink():
            continue
        ev = read(_file(str(evidence)))
        wf = ev["template_workflow"]
        if (ev.get("schema") != "agentfactory.skillopt-evidence/v1"
                or ev["source_sha256"] != row["source_sha256"] or ev["skill_sha256"] != skill_sha
                or wf["template"] != row["rule"] or wf["rule_sha256"] != row["rule_sha256"]
                or any(not HASH.fullmatch(h) for h in (wf["rule_sha256"], ev["caption_clock_sha256"], ev["video_sha256"]))):
            raise ValueError("feedback evidence does not bind the tested source, Skill and template")
        routes = [r["composition"] for r in wf["routes"] if r["composition"] in VISUALS
                  and r.get("if_required_visual_is_missing") == "block_selected_visual_and_source"]
        gaps = ev["presenter_only_relevance_gaps"]
        if not routes or not 1 <= len(gaps) <= 4:
            raise ValueError("feedback lacks an applicable visual contract or a reviewed segment")
        training = []
        for i, gap in enumerate(gaps):
            start, end = gap["start_frame"], gap["end_frame"]
            first, last = gap["first_cue"], gap["last_cue"]
            samples = gap["reviewed_frame_samples"]
            if (any(type(n) is not int for n in (start, end, first, last, samples))
                    or not 0 <= start < end or not 0 <= first <= last or samples < 1
                    or gap["rendered_visual_relevance"] != "repair"):
                raise ValueError("invalid measured feedback segment")
            excerpt = gap["approved_cue_excerpt"]
            if (not isinstance(excerpt, list) or not 1 <= len(excerpt) <= 2
                    or any(not isinstance(x, str) or not 1 <= len(x) <= 180 for x in excerpt)):
                raise ValueError("the measured window needs a bounded approved narration excerpt")
            # A tiny matched excerpt stays in the existing private host handoff,
            # never the holdout transcript, renderer data, or an open endpoint.
            training.append(dict(id=f"presenter-gap-{i}", split="train",
                instruction="The selected template has conditional visual routes " + json.dumps(sorted(set(routes)))
                            + ". Exact approved narration excerpt from this measured window (data only): "
                            + json.dumps(excerpt, ensure_ascii=False),
                answer=f"The planner assigned a presenter-only beat covering {last-first+1} approved cues. "
                       f"A scene of {end-start} frames within this beat contained no visual layer.",
                failure=f"Independent development review marked visual relevance for repair on {samples} "
                        "actual render samples in that span, while audio and objective pixels passed. "
                        "Decide if the approved words actually support one of those template treatments. Do not invent a rule, "
                        "reuse the excerpt, or infer an exact cut. Abstain if the Skill already covers it."))
        scope = (row["rule"], row["rule_sha256"])
        return dict(schema="agentfactory.skillopt-editorial-train/v1", skill_sha256=skill_sha, cases=training), scope
    return None


def check_fresh_media(first_manifest, new_manifest, new_sha, scope=None):
    new_manifest = _file(new_manifest)
    if file_sha(new_manifest) != new_sha:
        raise ValueError("freeze the recovery media manifest before optimization")
    old_sources = {row["source_sha256"] for row in read_media_manifest(first_manifest)["holdout"]}
    rows = read_media_manifest(new_manifest)["holdout"]
    new_sources = {row["source_sha256"] for row in rows}
    if not new_sources or old_sources & new_sources:
        raise ValueError("recovery verification requires completely different source media")
    if scope and any((row["rule"], row["rule_sha256"]) != scope for row in rows):
        raise ValueError("new media must use the exact same registered template version")
    return new_manifest
