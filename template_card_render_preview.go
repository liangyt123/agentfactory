package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type nativeDataCardApproval struct {
	Schema      string                   `json:"schema"`
	Family      string                   `json:"layout_family"`
	SourceSHA   string                   `json:"source_sha256"`
	RuleSHA     string                   `json:"rule_sha256"`
	TemplateSHA string                   `json:"reference_sha256"`
	TargetSHA   string                   `json:"target_sha256"`
	Cue         narrativePresentationCue `json:"cue"`
	Witnesses   []openingStyleWitness    `json:"dark_onset_witnesses"`
}

func measureCardRamp(ctx context.Context, reference string, f int) ([]byte, error) {
	if f < 2 || f > 54000 {
		return nil, errors.New("out-of-bounds reference card window")
	}
	return exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-ss",
		fmt.Sprintf("%.9f", float64(f-2)/30), "-copyts", "-i", reference, "-an", "-map", "0:v:0",
		"-vf", "scale=40:80,format=gray", "-frames:v", strconv.Itoa(11), "-threads", "1", "-f", "rawvideo", "pipe:1").Output()
}

func verifyCardRamp(b []byte) bool {
	const n = 40 * 80
	if len(b) != n*11 {
		return false
	}
	var avg [11]int
	for i := range avg {
		for _, x := range b[n*i : n*(i+1)] {
			avg[i] += int(x)
		}
		avg[i] /= n
	}
	if avg[0] < 35 || avg[1] < 35 {
		return false
	}
	for _, x := range avg[2:6] {
		if x > 14 {
			return false
		}
	}
	for i := 6; i < 11; i++ {
		if avg[i]-avg[i-1] < 10 {
			return false
		}
	}
	return avg[10] >= 90
}

func runTemplateCardPreview(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-card-render-preview", flag.ContinueOnError)
	source := f.String("source", "", "new approved presenter clip, at most 25 seconds")
	reference := f.String("style-reference", "", "original verified template")
	out := f.String("output", "", "fresh private render directory")
	target := f.String("target", "", "approved new cue clock")
	approval := f.String("approval", "", "source-bound reviewed data-card evidence JSON")
	db := f.String("template-rule-db", "", "registered template database")
	rule := f.String("template-rule", "", "exact registered name@version")
	cas := f.String("artifacts", "", "verified reference CAS")
	exe := f.String("hf-executable", "", "absolute trusted HyperFrames executable")
	entry := f.String("hf-entry", "", "absolute pinned HyperFrames entry")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || *source == "" || *reference == "" || *out == "" || *target == "" || *approval == "" || *db == "" || *rule == "" || *cas == "" ||
		!filepath.IsAbs(*exe) || !filepath.IsAbs(*entry) {
		return errors.New("native data-card preview requires exact private evidence and render inputs")
	}
	var a nativeDataCardApproval
	if err := readNarrativeFile(*approval, 8<<10, &a); err != nil {
		return err
	}
	var t narrativeTarget
	if err := readNarrativeFile(*target, 2<<20, &t); err != nil {
		return err
	}
	h, err := narrativeTargetDigest(t)
	if err != nil || verifyNarrativeTarget(t) != nil || t.Frames > 750 || a.Schema != "agentfactory.approved-native-data-card-preview/v1" ||
		a.Family != "fullscreen_dark_then_lit_data_card" || a.TargetSHA != h || len(a.Witnesses) != 4 ||
		a.Cue.Cue < 0 || a.Cue.Cue >= len(t.Cues) || a.Cue.Quote != t.Cues[a.Cue.Cue].Text {
		return errors.New("data-card preview lacks an approved target cue and four reference witnesses")
	}
	first, _, ok := autoWordIDs(t, a.Cue.Cue, a.Cue.Quote)
	if !ok {
		return errors.New("data-card has no exact target clock")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	_, ruleEvidence, err := resolveTemplateRuleProduction(ctx, store, *db, *rule)
	if err != nil || ruleEvidence.Selection.Digest != a.RuleSHA || ruleEvidence.Selection.TemplateSHA256 != a.TemplateSHA {
		return errors.New("data-card belongs to another reference or rule version")
	}
	tools := videoingest.FFmpegToolchain{}
	ref, err := videoingest.RoughCutSource(ctx, *reference, tools)
	if err != nil || ref.SHA256 != a.TemplateSHA {
		return errors.New("data-card original template changed")
	}
	if err := verifyNativeCardWitnesses(ctx, *reference, a.Witnesses); err != nil {
		return err
	}
	id, frames, err := videoingest.InspectEditingSource(ctx, *source, tools)
	if err != nil || id.SHA256 != a.SourceSHA || frames != t.Frames {
		return errors.New("approved data-card presenter or clock changed")
	}
	start, end := t.Words[first].At, t.Cues[a.Cue.Cue].EndFrame
	native := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: id.SHA256, SourceDurationMS: id.DurationMS,
		Frames: frames, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: t.Cues, DataCardPreview: &videoingest.DataCardPreview{Start: start, End: end}}
	receipt, err := videoingest.RenderHyperFrames(ctx, videoingest.HyperFrames{Executable: *exe, Entry: *entry}, tools, native, *source, *out)
	if err != nil {
		return err
	}
	result := map[string]any{"scope": "native synthetic demonstration; no data figures or editorial certification", "approval": a, "target_dark_start": start, "target_bright_start": start + 4, "target_end": end, "native_render": receipt}
	if err := writeLocalVideoJSON(filepath.Join(*out, "native-data-card-evidence.json"), result); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(result)
}

func verifyNativeCardWitnesses(ctx context.Context, reference string, witnesses []openingStyleWitness) error {
	previous := -60
	hashes := map[string]bool{}
	for _, witness := range witnesses {
		if witness.Frame-previous < 60 || hashes[witness.SHA] {
			return errors.New("data-card reference proof is repeated or unordered")
		}
		b, e := measureCardRamp(ctx, reference, witness.Frame)
		if e != nil || digest(b) != witness.SHA || !verifyCardRamp(b) {
			return errors.New("reference does not prove the dark-to-lit card ramp")
		}
		previous = witness.Frame
		hashes[witness.SHA] = true
	}
	return nil
}
