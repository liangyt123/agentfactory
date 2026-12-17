# Offline review-case scorecard

Replay a known clip's archived review evidence separately from the production
handoff plan and its acceptance gates:

```sh
python3 -B tools/video/review_case_eval.py \
  --live-inputs /path/to/restored/live-inputs \
  --unpacked-evidence /path/to/restored/unpacked > review-cases.json
```

This intentionally pins the already restored experiment's raw/corrected subtitle
receipts, trial SQLite snapshot, and compact historical A/B and full seam proof.
It needs no video, image, model, network, external harness, or new render.
A mismatched or missing evidence input fails with exit 2; scoring the known
mistakes does not itself return a failing process or gate publication.

| Family | Comparison |
| --- | --- |
| Handoff | Historical frames sampled in the old host flash against the intentional entry of the same verified source card. This replays two preselected gap witnesses, not general cut recognition or a new pixel analysis. |
| Scope | Rerun the actual immutable SQLite reader with the recorded scoped selection and a wrong-topic synthetic mutation. |
| Caption polarity | Rerun the actual full-caption guard on the frozen recorded corrections and labeled one-utterance mutations. The request envelope is reconstructed for evaluation, not a fresh or dictation-verified model output. |

Report categories are exact cause **and** decision, false block, missed defect,
different rejection cause, and abstention. Each family and provenance bucket is
reported separately. The unit suite below tests the scorecard mechanics and is
not counted among these cases:

```sh
python3 -B -m unittest discover -s tools/video -p test_review_case_eval.py
```

Never call these cases a holdout. This is one previously inspected synthetic
narration, with historical receipts and synthetic mutations kept separate;
transfer needs separately frozen videos/topics and genuinely independent labels.
Use it to show which specific failure is improved and which known good outcome
is preserved; do not promote a recipe or run an automatic optimization loop
based on this scorecard. In particular, the lexical polarity gate misses one
same-negation/different-object mutation and rejects one meaning-equivalent
negation replacement. Keep those cases visible when improving it.
