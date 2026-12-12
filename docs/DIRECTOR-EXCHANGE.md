# Interactive director DAG (experimental)

The director-cycle command binds finite stages to the existing
executeBoundProduction StepHarbor workflow. No worker waits on an external
chat session. The program never calls ChatGPT itself. It writes a private
state.json and stage-*.json after completed stages. A reviewer reads the
request and its JPEG evidence, returns a bounded JSON decision, and the
operator starts another finite DAG. The last complete stage can be supplied
to a new invocation. Incomplete stages are not accepted as checkpoints.
This is application-level handoff recovery, not durable restoration of
StepHarbor's in-memory graph.

Linux, trusted absolute Python executable and explicit provider directory
are required. The provider directory contains director_cycle.py,
director_cache.py, director_runtime.py, director_render.py, director_audit.py
and external_agent.py. All six modules are now versioned in tools/video in the repository, not
embedded in the Go binary. Use the absolute path to tools/video as the
provider directory. A matching standalone source bundle can also be used. The operator is responsible for installing trusted dependencies,
including OpenCV, NumPy, Pillow, FFmpeg and a compatible CJK font. The
provider code hash is bound across stages. Source, captions, and font hashes
are checked by the provider. Do not supply model-generated executable paths.

Initial state JSON (absolute paths within a private workspace, except font):
    {"workspace":"/private/work","plan":"/private/work/director.json",
     "source":"/private/work/clean.mp4","captions":"/private/work/captions.json",
     "font":"/trusted/font.ttc","round":1,"status":"render_pending"}

Run:
    agentfactory director-cycle -state initial.json -output /private/work/run1 \
      -python /trusted/python -provider /trusted/director-provider

When state.status is awaiting_external_review, inspect the request and
sampled JPEGs. Submit an explicit response file matching the request:
    agentfactory director-cycle -state /private/work/run1/state.json \
      -response /private/work/response.json -output /private/work/run2 \
      -python /trusted/python -provider /trusted/director-provider

The repair stage runs only the allowed response actions. Render and request
nodes do no work when the review accepts or must stop. At most five rendered
rounds; unknown and invalid evidence cannot certify a result. A successful
sampled reviewer decision still does not release a video or promote a
skill. No claim of independent VLM or audio/semantic acceptance is made.
Chunks currently use per-render directories in this bridge; sharing
verified caches across separate runs is a future optimization.

Private-media tests exercised the Python stage adapter, including
render -> request, response -> repair -> render -> request, and an accepted
review that produced no new video. Ten existing Python tests passed.
The Go binding was formatted locally, and the actual pinned StepHarbor DAG
tests passed in CI for d667021. The compiled CI binary was downloaded,
checksum verified and then executed on private real media through three
finite DAGs: render/request, apply/repair/render/request, and acceptance
without rendering a third video. The four sampled shots and five caption
samples passed after the repair. This real-media execution is separate from
the synthetic Go unit test with a fake stage invoker. Provider sources are
byte-identical to the tested local modules. No private media committed.
