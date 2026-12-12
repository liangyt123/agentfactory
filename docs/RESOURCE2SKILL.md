# Resource2Skill integration and direct research

Original upstream: https://github.com/microsoft/Resource2Skill/tree/1d562f932f65a7fe7ecfc40f946ad97b4b4dc866
(MIT). AgentFactory reuses the original WikiRegistry for offline inspection
rather than implementing another registry reader. Existing Recipe/catalog,
StepHarbor execution, runtime validation and rollback remain authoritative.
FreeHand CLI, wrappers, Docker images and CI are removed; there is no
mandatory nested agent runtime. The existing director-cycle continues to
accept external review decisions.

## Optional original skill wiki

Install the pinned upstream checkout in a separate trusted directory, not
in a study workspace; install only the dependencies needed for inspection
(PyYAML and jsonschema in a dedicated Python environment). Do not copy
private inputs to the upstream checkout.

    git clone https://github.com/microsoft/Resource2Skill.git /opt/resource2skill
    git -C /opt/resource2skill checkout --detach 1d562f932f65a7fe7ecfc40f946ad97b4b4dc866
    python3 -m venv /opt/r2s-venv
    /opt/r2s-venv/bin/pip install PyYAML jsonschema
    /opt/r2s-venv/bin/python -I tools/research/resource2skill.py --checkout /opt/resource2skill --domain web

Use --skill <exact_id> to inspect an entry or --limit to bound the listing.
The adapter calls the upstream list_domains and WikiRegistry list_entries/get
APIs, binds the pinned revision and index digest, and returns candidates only.
It does not execute library code, call a model, perform embedding search, or
register a Recipe. A clean trusted checkout is an operator prerequisite,
not a sandbox or a guarantee of dependency integrity.

The pinned upstream ships web, ppt, excel, blender and reaper domain examples.
Video editing is not an existing supported domain. Its agent/analyze commands
still need a model service; they are not used in our direct-agent path.
A video-domain WikiAdapter and executable skill transfer are subsequent
integration work. Do not claim this read-only integration is an end-to-end
Resource2Skill distillation or a production video certification.

## Direct media research (no additional model API)

Use Python 3.11+, NumPy, Pillow, and local FFmpeg on Linux/WSL. This path
does not require the optional Resource2Skill checkout.

    python3 tools/research/prepare_media_study.py --source /private/reference.mp4 --root /private/study --start 149 --end 171 --step 2
    python3 -I tools/research/research_provider.py --request /private/study/request.json --prepare-external

The trusted observer creates a hash-bound request and real frame evidence.
Give the returned task and observations to the current agent. It writes
work/candidate.json with the exact request digest:

    {
      "schema": "agentfactory.external-research-candidate/v1",
      "request_sha256": "<hash from preparation>",
      "findings": ["candidate mechanisms, not certified facts"],
      "unknowns": ["unresolved questions"],
      "promotion_allowed": false
    }

    go run . media-research -execute -python /absolute/python3 -runner /absolute/agentfactory/tools/research/research_provider.py -request /private/study/request.json

The StepHarbor DAG freezes the declarative candidate and independently
re-decodes the source. It runs no candidate code and does not start an agent.
Successful replay verifies sampled observations only. Use the existing
Recipe, production and runtime evaluation contracts for further acceptance.
Old FreeHand requests are deliberately rejected; start a new study from
the authorized source. Archived evidence can be retained for provenance.

## Acceptance status

Python contract tests cover local media replay, tampering, and backend
rejection. The original wiki adapter needs an actual pinned upstream
checkout to be exercised. The original standalone REA smoke and full
Go/StepHarbor integration require separate execution. Do not infer a pass
from the existence of tests.
