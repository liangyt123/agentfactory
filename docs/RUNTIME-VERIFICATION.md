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

## Bounded repair and independent holdout

```sh
go run . game-cycle -from data/game-ref.json -suite data/development.json -holdout data/holdout.json -image local/verifier@sha256:<actual-digest> -max-repairs 2 -artifacts data/artifacts > data/cycle-ref.json
```

StepHarbor executes a fixed, bounded sequence of development verification,
repair, repeated regression verification, and one final holdout run. The
repair model sees only the development observations and test contract. It
cannot replace assets, the project contract, the harness or either suite.
Every attempt and receipt is immutable. A regression stops the run; the
last non-regressing candidate is retained as `best`. Exhausted budgets and
infrastructure errors are not passes. Holdout failures are not sent back
to the repair model. A holdout pass is scoped to the supplied scenarios,
not a full fidelity certificate or skill promotion. Suites must be created
independently; duplicate scenario sequences are rejected, but that check
cannot establish semantic independence.
