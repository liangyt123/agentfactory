package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func runRoughCut(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	source := fs.String("source", "", "private original oral presentation video")
	asr := fs.String("asr", "", "source-bound raw ASR JSON")
	from := fs.String("from", "", "immutable roughcut plan reference")
	approval := fs.String("approval", "", "explicit approval JSON bound to the plan")
	output := fs.String("output", "", "new private output directory")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	runtimeCatalog := fs.String("runtime-catalog", "data/roughcut-runtime.json", "catalog for runtime-bound approval")
	ffmpeg := fs.String("ffmpeg", "ffmpeg", "trusted local executable")
	ffprobe := fs.String("ffprobe", "ffprobe", "trusted local executable")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *source == "" {
		return errors.New("rough cut requires a local source")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	tools := videoingest.FFmpegToolchain{FFmpeg: *ffmpeg, FFprobe: *ffprobe}
	if command == "roughcut-plan" {
		if *asr == "" || *from != "" || *approval != "" || *output != "" {
			return errors.New("roughcut-plan requires -source and -asr, without render flags")
		}
		raw, err := readSource(*asr)
		if err != nil {
			return err
		}
		var speech videoingest.Speech
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&speech); err != nil {
			return err
		}
		if decoder.Decode(new(any)) != io.EOF {
			return errors.New("trailing ASR data")
		}
		ref, err := saveJSON(ctx, store, speech)
		if err != nil {
			return err
		}
		plan, err := videoingest.PlanRoughCut(ctx, *source, tools, speech, ref, videoingest.DefaultRoughCutPolicy())
		if err != nil {
			return err
		}
		result, err := saveJSON(ctx, store, plan)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			Ref  artifact.Ref             `json:"ref"`
			Plan videoingest.RoughCutPlan `json:"plan"`
		}{result, plan})
	}
	if *asr != "" || *from == "" || *approval == "" || *output == "" {
		return errors.New("roughcut-render requires -from, -approval and -output")
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("invalid rough cut plan reference")
	}
	raw, err := readSource(*approval)
	if err != nil {
		return err
	}
	var approved videoingest.CutApproval
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&approved); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF || approved.Plan != *ref || approved.IDs == nil {
		return errors.New("approval must explicitly bind the selected IDs to the immutable plan")
	}
	plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, *ref, maxArtifact)
	if err != nil {
		return err
	}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
	if err != nil {
		return err
	}
	recomputed, err := videoingest.PlanRoughCut(ctx, *source, tools, speech, plan.Transcript, plan.Policy)
	if err != nil || !sameRecipeJSON(recomputed, plan) {
		return errors.New("rough cut plan differs from freshly measured source evidence")
	}
	if approved.RuntimePolicy != nil || approved.RuntimeCatalog != nil {
		catalog, head, err := loadCutRuntimeCatalog(ctx, store, *runtimeCatalog)
		if err != nil || head == nil || approved.RuntimePolicy == nil || approved.RuntimeCatalog == nil ||
			*head != *approved.RuntimeCatalog || catalog.Active != *approved.RuntimePolicy {
			return errors.New("runtime approval is stale or does not bind the active policy")
		}
		p, err := loadCutRuntimePolicy(ctx, store, catalog.Active)
		if err != nil || !sameRecipeJSON(approved.IDs, selectRuntimeCuts(plan, p)) {
			return errors.New("runtime approval differs from active policy selection")
		}
	}
	approvalRef, err := saveJSON(ctx, store, approved)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*output), 0700); err != nil {
		return err
	}
	receipt, err := videoingest.RenderRoughCut(ctx, *source, *output, tools, plan, approved.IDs)
	if err != nil {
		return err
	}
	result, err := saveJSON(ctx, store, struct {
		Plan     artifact.Ref                `json:"plan"`
		Approval artifact.Ref                `json:"approval"`
		Receipt  videoingest.RoughCutReceipt `json:"receipt"`
	}{*ref, approvalRef, receipt})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
