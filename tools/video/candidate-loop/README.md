# Private native-opening candidate (opt-in)
No publishing, Android or production-default changes. This is a constrained opening experiment, not a general video generator or a claim of aesthetic success. No media or private transcripts belong in this repository.

1. Observe a private template directly: `agentfactory template-candidate-observe -reference "$REF" -reference-sha256 "$REF_SHA" -frames 3600`. The optional pair `-reference-speech "$ASR" -reference-speech-sha256 "$ASR_FILE_SHA"` joins the existing agentfactory.asr/v1 transcript of the original template to measured changes. Produce that offline source-bound receipt once using the existing tools/asr/faster_whisper_asr.py if no valid copy exists. One observed change is not evidence of an intended camera move.
2. The executable native regression additionally needs a registered fused-opening SQLite template/CAS, a normalized private 30fps target up to 750 frames, its approved cue/word clock and subject/asset inventory (without approved_opening_presentation), a real configured direct ACP automatic text decision bridge, trusted HyperFrames installation, and an independent artifact-specific frame contract. A media-file SHA is not a target-manifest SHA. Freeze acceptance and specimen hashes independently before generating; never derive expectations from the candidate.
3. Invocation:
```sh
agentfactory template-candidate-loop \
  -reference "$REF" -reference-speech "$ASR" -reference-speech-sha256 "$ASR_FILE_SHA" \
  -source "$SOURCE" -source-sha256 "$SOURCE_SHA" -target "$TARGET" -target-sha256 "$CANONICAL_TARGET_SHA" \
  -template-rule-db "$DB" -template-rule "$EXACT_VERSION" -artifacts "$CAS" -rule-sha256 "$RULE_SHA" \
  -decision-bridge "$APPROVED_BRIDGE" -frame-spec "$INDEPENDENT_FRAME_SPEC" -frame-spec-sha256 "$SPEC_SHA" \
  -hf-executable "$ABSOLUTE_TRUSTED_EXECUTABLE" -hf-entry "$ABSOLUTE_TRUSTED_ENTRY" -output "$NEW_PRIVATE_DIR"
```
The bridge gets only bounded utterance text and reference observations plus the registered discourse grammar (not the video, expected frame specimens or local paths). Do not configure remote service transfers without rights to share the supplied text. It must find a grounded relation in both reference and target; the program checks quotes, order, reference visual witness and target word clock, and derives the presentation triggers itself. Unsupported/missing evidence fails rather than using a manual target storyboard or a fake render. The native opening compositor renders one supported four-event family, not all shots/chapters. A successful prelocked pixel check is technical acceptance for that artifact only. Safety and generalization still require independently prepared inputs, new-template rule discovery, broader composition support and separate automated aesthetic/negative checks.
