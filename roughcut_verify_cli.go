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

type roughCutExport struct {
	Plan     artifact.Ref                `json:"plan"`
	Approval artifact.Ref                `json:"approval"`
	Receipt  videoingest.RoughCutReceipt `json:"receipt"`
}

func runRoughCutVerify(args []string) error {
	fs := flag.NewFlagSet("roughcut-verify", flag.ContinueOnError)
	from := fs.String("from", "", "immutable render receipt reference")
	video := fs.String("video", "", "rendered local video")
	srt := fs.String("srt", "", "rendered subtitle")
	asr := fs.String("asr", "", "new ASR JSON for rendered video")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	ffmpeg := fs.String("ffmpeg", "ffmpeg", "trusted local executable")
	ffprobe := fs.String("ffprobe", "ffprobe", "trusted local executable")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *from == "" || *video == "" || *srt == "" || *asr == "" {
		return errors.New("roughcut-verify requires -from, -video, -srt and new -asr")
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("invalid render receipt reference")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	export, err := artifact.ReadJSON[roughCutExport](ctx, store, *ref, maxArtifact)
	if err != nil {
		return err
	}
	plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, export.Plan, maxArtifact)
	if err != nil {
		return err
	}
	approval, err := artifact.ReadJSON[videoingest.CutApproval](ctx, store, export.Approval, maxArtifact)
	if err != nil || approval.Plan != export.Plan || approval.IDs == nil {
		return errors.New("invalid export approval")
	}
	raw, err := readSource(*asr)
	if err != nil {
		return err
	}
	var speech videoingest.Speech
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&speech); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("trailing ASR data")
	}
	review, err := videoingest.ReviewRoughCutSpeech(ctx, *video, *srt, videoingest.FFmpegToolchain{FFmpeg: *ffmpeg, FFprobe: *ffprobe}, plan, approval.IDs, export.Receipt, speech)
	if err != nil {
		return err
	}
	speechRef, err := saveJSON(ctx, store, speech)
	if err != nil {
		return err
	}
	out, err := saveJSON(ctx, store, struct {
		Export     artifact.Ref                     `json:"export"`
		Transcript artifact.Ref                     `json:"transcript"`
		Review     videoingest.RoughCutSpeechReview `json:"review"`
	}{*ref, speechRef, review})
	if err != nil {
		return err
	}
	if err := json.NewEncoder(os.Stdout).Encode(struct {
		Ref    artifact.Ref                     `json:"ref"`
		Review videoingest.RoughCutSpeechReview `json:"review"`
	}{out, review}); err != nil {
		return err
	}
	if review.Status != "retained_text_agrees_with_output_asr" {
		return errors.New("output ASR text mismatch; review saved, final acceptance blocked")
	}
	return nil
}
