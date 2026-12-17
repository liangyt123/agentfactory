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
The AgentFactory video-domain extension below uses the original WikiAdapter,
registry and BM25 without altering upstream. Do not infer end-to-end upstream
model distillation or production video certification.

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

## Video editing domain extension

The local extension uses upstream WikiRegistry (schema, WAL, locking),
WikiAdapter (discovery and capability dispatch) and BM25. It keeps a separate
private wiki directory, not a second active Recipe catalog. Its initial six
entries are explicitly manual references to existing application capabilities;
they are not learned template skills. Five are reference-only. The director
candidate capability has exec_ok=null until independently evaluated. It is
callable only through an explicit operator target, not by trusting wiki code.

    PY=/opt/r2s-venv/bin/python
    $PY -I tools/research/video_wiki.py --checkout /opt/resource2skill --wiki /private/video-wiki seed
    $PY -I tools/research/video_wiki.py --checkout /opt/resource2skill --wiki /private/video-wiki search --query "director render"
    $PY -I tools/research/video_wiki.py --checkout /opt/resource2skill --wiki /private/video-wiki inspect --skill director_candidate

The original BM25 tokenizer is ASCII. Supply English retrieval terms or
translate a Chinese query with the current agent; no hidden model request.
Taxonomy mutation, external wiki code execution, and automatic skill admission
are deliberately unsupported.

To generate an actual candidate from an existing, normalized source, valid
director plan and caption state (see DIRECTOR-EXCHANGE.md), authorize a
specific local render. The binary and Python are trusted operator choices.
The director provider directory is fixed to the repository tools/video.

    $PY -I tools/research/video_wiki.py --checkout /opt/resource2skill --wiki /private/video-wiki render --execute --binary /absolute/agentfactory --python /absolute/director-python --state /private/work/initial.json --output /private/work/run1

The inherited WikiAdapter calls the allowlisted capability. The existing
director-cycle StepHarbor DAG renders and prepares a review request. The
adapter validates the returned state, actual MP4 existence and request digest;
it does not claim editorial acceptance. Continue with director-cycle review
and existing runtime evaluation. No extra model API or Docker is needed.
The dispatcher contract test uses the real upstream registry and an explicit
fixture target; that fixture is NOT a real render. Real rendering and
template-derived skill transfer still require separate acceptance.

## Use pinned Wiki hints during standalone template learning

`template-rule-analyze` optionally accepts three operator-supplied absolute paths:
`-resource2skill-checkout`, `-resource2skill-wiki`, and `-resource2skill-python`.
With these flags, it runs the original pinned Registry/BM25 adapter locally, then
saves the exact allowlisted historical hypotheses in the private CAS. Only the
initial visual proposal sees them, labeled as unverified. It must cite the
actual target reference stills, and the independent reviewer does not receive
Wiki hints. A resume reuses the original snapshot; to compare different hints,
start a new analysis. Nothing about this path authorizes script execution or
moves historical hints straight into approved rules or target-side prompts.

This uses the actual upstream Wiki; it does **not** run upstream Gemini video
distillation. The official analyzer expects a public video URL and configured
provider. Do not upload a private reference to satisfy that interface. Omitting
all three flags is the unchanged baseline.
