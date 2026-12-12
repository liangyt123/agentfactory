# Independent browser verification

Use an operator-approved **local** Linux container image with Node.js, the
Playwright npm module resolvable by Node, and a compatible installed Chromium.
Pin it by repository digest; the verifier does not pull images. The image is
trusted infrastructure, not model output.

Create a held-out test suite independently of generation. Use real keyboard
input, visible named buttons, and visible DOM elements with a
data-af-observation attribute. Example contract (adapt to the actual
product, do not generate expected results using the generator):

```json
{"cases":[{"id":"move","steps":[
  {"action":"hold","key":"ArrowRight","duration_ms":300},
  {"action":"expect_text","target":"location","equals":"East gate"}
]}]}
```

```sh
go run . game-verify -from data/game-ref.json -suite data/runtime-suite.json -image local/verifier@sha256:<actual-digest> -artifacts data/artifacts > data/runtime-ref.json
```

The fixed runner receives only verified candidate files and the suite through
stdin. It has no host mounts, no network, no privileged mode, bounded resources
and a read-only root filesystem. Its trusted in-container HTTP server serves
only the candidate files; CSP blocks inline scripts and external resources.
Browser contexts are fresh per case. No generated test or Node code is run.
A scoped receipt binds the candidate, suite, image and harness digest. Failing
cases retain a receipt; infrastructure failures are incomplete, not a pass.

This is a first runtime acceptance capability, not proof of visual fidelity
or protection against all browser/container vulnerabilities. Use a trusted
Docker host, patched image and independently designed behavioral tests.
A candidate could implement misleading visible labels; behavioral and
visual review still matter. No automatic skill promotion follows a pass.
