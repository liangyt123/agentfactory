package main

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"

	"github.com/liangyt123/agentfactory/videoingest"
)

func runVideoIngest(path, artifactDir, ffmpeg, ffprobe string, intervalMS int64, maxFrames int) error {
	store, err := artifact.NewFilesystem(artifactDir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	report, err := videoingest.Ingest(ctx, path, store, videoingest.Config{
		FFmpeg: ffmpeg, FFprobe: ffprobe,
		IntervalMS: intervalMS, MaxFrames: maxFrames,
		Timeout: 15 * time.Minute,
	})
	if err != nil {
		return err
	}
	ref, err := saveJSON(ctx, store, report)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(ref)
}
