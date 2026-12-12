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

func runVideoAlignmentReview(args []string) error {
	fs := flag.NewFlagSet("video-alignment-review", flag.ContinueOnError)
	timeline := fs.String("timeline", "", "source-bound timeline reference")
	reference := fs.String("reference", "", "independently authored word anchor JSON")
	tolerance := fs.Int64("tolerance-ms", 100, "explicit timing tolerance")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *timeline == "" || *reference == "" {
		return errors.New("alignment review requires timeline and independent reference")
	}
	ref, err := parseRecipeArtifactRef(*timeline)
	if err != nil || ref == nil {
		return errors.New("invalid timeline reference")
	}
	raw, err := readSource(*reference)
	if err != nil || len(raw) > 1<<20 {
		return errors.New("invalid independent reference")
	}
	var anchors videoingest.AlignmentReference
	if err := json.Unmarshal(raw, &anchors); err != nil {
		return err
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	t, err := artifact.ReadJSON[videoingest.Timeline](ctx, store, *ref, maxArtifact)
	if err != nil {
		return err
	}
	if t.SchemaVersion != videoingest.TimelineSchema || t.Transcript == nil {
		return errors.New("timeline has no ASR transcript to review")
	}
	s, err := artifact.ReadJSON[videoingest.Speech](ctx, store, *t.Transcript, maxArtifact)
	if err != nil {
		return err
	}
	out, err := videoingest.ReviewAlignment(t.Source, s, anchors, *tolerance)
	if err != nil {
		return err
	}
	out.Timeline = *ref
	out.Reference, err = saveJSON(ctx, store, anchors)
	if err != nil {
		return err
	}
	result, err := saveJSON(ctx, store, out)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
