# Acoustic retake boundary repair (experimental)

A lexical retake can be correctly identified yet rejected because the two
adjacent ASR intervals share a non-frame-aligned boundary. Previously these
cases required review even if the original audio contained a quiet splice.
New roughcut plans enable a versioned policy flag repair_retake_boundaries.
Stored legacy plans without the flag retain their original policy on replay.

For a previously identified lexical retake only, derive a candidate repair
when an outward rounded deletion would touch a retained neighbor by one
frame. Keep the original token text and timestamps immutable. Require 120 ms
of quiet audio around BOTH candidate splice points: every 10 ms RMS window
must be at most -45 dBFS and the peak at most -35 dBFS. Search only nearby
frames inside the neighboring retained-token bounds (at most 300 ms outward);
allow at most one nominal frame of a deleted edge token to remain.
The full retained-word frame guard and comparison survival guard remain.
Approval is still required. Rendering remeasures the source PCM and rejects
a changed or unsupported repair. Quietness is not semantic verification;
final ASR and seam inspection remain necessary.

The private-media experiment used the same bounded rule to remove a repeated
take while preserving surrounding speech. The locally produced preview and
full draft were re-transcribed around the splice. No private audio, ASR text
or timestamps are included in the repository. The Go algorithm was additionally tested in an isolated harness against
synthetic quiet/nonquiet fixtures and the actual private PCM; it produced
the same frame interval as the experimental cut. Full repository CI and
end-to-end validation of the integrated Go implementation are pending. Unrepaired retakes must be
reported as unresolved; do not present skipped candidates as accepted edits.
