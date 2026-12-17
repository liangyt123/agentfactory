# Reference emphasis candidate: freeze, capture, replay, then test

This research command consumes the already-frozen source explanation's
rule 06 and the exact ASR receipt used to choose it. The original source,
frozen input hashes, and candidate-only flag are checked. There is no
SQLite callback or renderer integration.

    python3 -B tools/research/reference_emphasis_holdout.py \
      --video /private/reference.mp4 \
      --speech /private/source-bound-asr.json \
      --explanation /private/frozen-explanation.json \
      --expected-explanation-sha <reviewed SHA-256> \
      --agentfactory /absolute/trusted/agentfactory \
      --root /private/new-study

The tool writes candidate-frozen.json before video decode. The two
first-minute windows reproduce the proposed visual change and the
same-meaning contrast. Other windows are chosen **from ASR only** using
explicit reveal, recap, and continuation cues after minute one. No model or
network is invoked. Each bounded study runs the existing Go media-research
StepHarbor research_capture -> media_replay route. The raw frame samples
stay private. This does not create a new scheduler or treat replay as a
new discovery.

The detector measures offset horizontal rails, prior image continuity and
two different red glyph masks. That is only the observed visual variant,
not OCR, semantic proof or audio review. Absence names the sample and
variant, not the entire video. Calibration failure or no held-out positives
means abstention; even a visual positive requires independent semantic
review. Nothing produced here can become a production rule by itself.

The audit records the binary and evidence hashes, sampled reference
witnesses and both positive and negative contexts. Unit tests are
synthetic controls and are not run receipts.

After a training-only metric correction, `--previous-study /private/done`
reassesses its hash-matched reproduced samples in a fresh output folder. That
is separately labeled and does not claim a second independent decode. A new
media-research run without this flag re-captures and replays source frames.
