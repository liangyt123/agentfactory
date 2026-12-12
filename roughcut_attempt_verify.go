package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Rebind the full saved actual-output semantic audit to the actual decoded
// output transcript and its recall candidates. This is not model attestation.
func validateActualRetakeAttempt(ctx context.Context, store artifact.Store, ref, approval, media, transcript artifact.Ref, video string) error {
	a, err := artifact.ReadJSON[autoCutAttempt](ctx, store, ref, maxArtifact)
	if err != nil || a.Approval != approval || a.Audit.Status != "clean" {
		return errors.New("missing clean bound actual retake audit")
	}
	m, err := capabilityRef(a.Results["roughcut"], "media")
	if err != nil || m != media {
		return errors.New("actual retake audit media mismatch")
	}
	s, err := capabilityRef(a.Results["reasr"], "transcript")
	if err != nil || s != transcript {
		return errors.New("actual retake audit transcript mismatch")
	}
	if a.AudioPreview != nil {
		rebound, matched, err := bindPreviewTranscript(ctx, store, *a.AudioPreview, video)
		stored, loadErr := artifact.ReadJSON[videoingest.Speech](ctx, store, transcript, maxArtifact)
		if err != nil || loadErr != nil || !matched || !sameRecipeJSON(rebound, stored) {
			return errors.New("preview ASR does not rebind exactly to actual rendered audio")
		}
	}
	tokens, err := actualRetakeTokens(ctx, store, video, transcript)
	if err != nil {
		return err
	}
	segments := autoRetakeSegments(tokens)
	recalled, err := recallActualRetakes(tokens)
	if err != nil || !sameRecipeJSON(segments, a.Segments) || len(recalled) != len(a.Audit.Recall) || len(recalled) > 0 && !sameRecipeJSON(recalled, a.Audit.Recall) {
		return errors.New("actual retake audit differs from measured ASR and recall")
	}
	return validateRecallCoverage(a.Audit, recalled, segments)
}

// Re-evaluate a completed candidate without re-rendering it. The same
// verifier is used by the StepHarbor autonomous holdout phase. This command
// emits scoped evidence; it never promotes a skill or publishes a video.
func runRoughcutAttemptVerify(args []string) error {
	fs := flag.NewFlagSet("roughcut-verify-attempt", flag.ContinueOnError)
	from := fs.String("from", "", "immutable actual development attempt reference")
	root := fs.String("root", "", "private original run directory")
	source := fs.String("source", "", "original source video")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *from == "" || *root == "" || *source == "" {
		return errors.New("roughcut-verify-attempt requires -from, -root and -source")
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("invalid actual attempt reference")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	a, err := artifact.ReadJSON[autoCutAttempt](ctx, store, *ref, maxArtifact)
	if err != nil {
		return err
	}
	m, err := capabilityRef(a.Results["roughcut"], "media")
	if err != nil {
		return err
	}
	s, err := capabilityRef(a.Results["reasr"], "transcript")
	if err != nil {
		return err
	}
	out, err := verifyCompositionMedia(ctx, store, *root, *source, m, s, ref)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}
