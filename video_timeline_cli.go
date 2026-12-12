package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func runVideoTimeline(args []string) error {
	fs := flag.NewFlagSet("video-timeline", flag.ContinueOnError)
	source := fs.String("source", "", "private local video")
	asr := fs.String("asr", "", "source-bound ASR transcript JSON")
	srt := fs.String("srt", "", "matching SRT subtitle file")
	ffmpeg := fs.String("ffmpeg", "ffmpeg", "trusted local FFmpeg executable")
	ffprobe := fs.String("ffprobe", "ffprobe", "trusted local FFprobe executable")
	threshold := fs.Float64("scene-threshold", 0.30, "scene change score threshold")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *source == "" || (*asr == "") != (*srt == "") {
		return errors.New("video-timeline requires -source; supply -asr and -srt together")
	}
	var speech *videoingest.Speech
	if *asr != "" {
		raw, err := readSource(*asr)
		if err != nil {
			return err
		}
		subtitles, err := readSource(*srt)
		if err != nil {
			return err
		}
		if _, err := inventory(subtitles, raw, nil); err != nil {
			return err
		}
		speech = new(videoingest.Speech)
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(speech); err != nil {
			return err
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return errors.New("trailing ASR data")
		}
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	out, err := videoingest.ScanTimeline(ctx, *source, store, videoingest.FFmpegToolchain{FFmpeg: *ffmpeg, FFprobe: *ffprobe}, *threshold, speech)
	if err != nil {
		return err
	}
	ref, err := saveJSON(ctx, store, out)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(ref)
}
