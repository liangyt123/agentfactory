package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const openingNativeApprovalSchema = "agentfactory.approved-native-opening-preview/v1"

type openingNativeApproval struct {
	Style     *openingNativeStyleApproval `json:"style,omitempty"`
	Schema    string                      `json:"schema"`
	TargetSHA string                      `json:"target_sha256"`
	SourceSHA string                      `json:"source_sha256"`
	RuleSHA   string                      `json:"rule_sha256"`
}

func runNarrativeRenderPreview(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-narrative-render-preview", flag.ContinueOnError)
	chapter := f.String("chapter-approval", "", "optional explicit single-render chapter receipt")
	source := f.String("source", "", "private approved new spoken source")
	out := f.String("output", "", "new private preview directory")
	approval := f.String("approval", "", "explicit source, target and rule SHA receipt")
	styleReference := f.String("style-reference", "", "original reference MP4 for revalidating explicitly approved style witnesses (optional)")
	target := f.String("target", "", "approved target clock, subject and presentation")
	roles := f.String("cue-roles", "", "approved narrative roles")
	db := f.String("template-rule-db", "", "registered SQLite library")
	rule := f.String("template-rule", "", "exact name@version")
	cas := f.String("artifacts", "", "private CAS containing verified rule and image")
	exe := f.String("hf-executable", "", "absolute trusted HyperFrames binary")
	entry := f.String("hf-entry", "", "absolute pinned HyperFrames entry")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *chapter != "" && *approval == "" && *roles == "" {
		if f.NArg() != 0 || *source == "" || *out == "" || *target == "" || *styleReference == "" || *db == "" || *rule == "" || *cas == "" || !filepath.IsAbs(*exe) || !filepath.IsAbs(*entry) {
			return errors.New("chapter continuation requires exact local source, target, rule, reference and renderer")
		}
		return runNativeChapterContinuation(w, *source, *out, *target, *chapter, *styleReference, *db, *rule, *cas, *exe, *entry)
	}

	if f.NArg() != 0 || *source == "" || *out == "" || *approval == "" || *target == "" || *roles == "" || *db == "" || *rule == "" ||
		*cas == "" || !filepath.IsAbs(*exe) || !filepath.IsAbs(*entry) {
		return errors.New("native opening preview requires exact approved source/target/roles/rule, CAS, new output and pinned renderer")
	}
	var approved openingNativeApproval
	if err := readNarrativeFile(*approval, 4096, &approved); err != nil {
		return err
	}
	var t narrativeTarget
	if err := readNarrativeFile(*target, 2<<20, &t); err != nil {
		return err
	}
	digest, err := narrativeTargetDigest(t)
	if err != nil || approved.Schema != openingNativeApprovalSchema || approved.TargetSHA != digest || (*chapter == "" && t.Frames > 750) || (*chapter != "" && t.Frames > 2100) {
		return errors.New("native opening target not approved or exceeds 25 seconds")
	}
	var packet bytes.Buffer
	err = runNarrativePlan([]string{"-target", *target, "-cue-roles", *roles, "-template-rule-db", *db, "-template-rule", *rule,
		"-artifacts", *cas, "-require-subject-continuity"}, &packet)
	if err != nil {
		return err
	}
	var plan narrativePlan
	if err = json.Unmarshal(packet.Bytes(), &plan); err != nil {
		return err
	}
	if plan.TargetSHA256 != digest || plan.RuleSHA256 != approved.RuleSHA || plan.Presentation == nil ||
		plan.Presentation.Status != "identified" || len(plan.Presentation.Events) != 4 {
		return errors.New("approved same-subject presentation was not established; keep presenter-only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	tools := videoingest.FFmpegToolchain{}
	id, frames, err := videoingest.InspectEditingSource(ctx, *source, tools)
	if err != nil || id.SHA256 != approved.SourceSHA || frames != t.Frames {
		return errors.New("native opening source or frame clock differs from approved input")
	}
	events := plan.Presentation.Events
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	style, err := bindNativeOpeningStyle(ctx, store, approved, *styleReference, *db, *rule, id)
	if err != nil {
		return err
	}
	var pixels []byte
	for _, asset := range t.Assets {
		if asset.ID == events[0].BackgroundAsset && asset.Evidence.SHA256 == events[0].BackgroundSHA {
			pixels, err = readProductionBlob(ctx, store, narrativeArtifact(asset.Evidence), 24<<20)
			if err != nil {
				return err
			}
		}
	}
	native := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: id.SHA256,
		SourceDurationMS: id.DurationMS, Frames: frames, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: t.Cues,
		OpeningBackdrop: &videoingest.OpeningBackdrop{Intro: events[0].Frame, Foreground: events[1].Frame,
			Pivot: events[2].Frame, Release: events[3].Frame, ImageSHA256: events[0].BackgroundSHA, Image: pixels, Style: style}}
	var chapterApproved *nativeChapterApproval
	if *chapter != "" {
		a := new(nativeChapterApproval)
		if err := readNarrativeFile(*chapter, 16<<10, a); err != nil {
			return err
		}
		native.ChapterPreview, err = bindNativeChapter(ctx, store, native, t, approved, *a, *styleReference, *db, *rule)
		if err != nil {
			return err
		}
		native.OpeningBackdrop = nil
		native.Captions, err = chapterDisplayCaptions(t, a.Display)
		if err != nil {
			return err
		}
		if err := native.Validate(); err != nil {
			return err
		}
		chapterApproved = a
	}
	receipt, err := videoingest.RenderHyperFrames(ctx, videoingest.HyperFrames{Executable: *exe, Entry: *entry}, tools, native, *source, *out)
	if err != nil {
		return err
	}
	evidence := struct {
		Scope        string                         `json:"scope"`
		Approved     openingNativeApproval          `json:"approval"`
		Presentation *narrativePresentationPlan     `json:"opening_presentation"`
		Chapter      *nativeChapterApproval         `json:"chapter_approval,omitempty"`
		Receipt      videoingest.HyperFramesReceipt `json:"native_render"`
	}{"native-preview-only; not a production candidate or editorial acceptance", approved, plan.Presentation, chapterApproved, receipt}
	if err := writeLocalVideoJSON(filepath.Join(*out, "opening-preview-evidence.json"), evidence); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(evidence)
}
