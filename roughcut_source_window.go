package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const rawWindowProvider = "agentfactory.parent-word-clock-window/v1"

// Sound and picture come from the already verified roughcut; wording is from
// the uncorrected original speech, not from a director or a previous film.
type sourceWindowClock struct {
	Schema           string             `json:"schema"`
	Source           videoingest.Source `json:"raw_source"`
	OriginalPlan     artifact.Ref       `json:"original_plan"`
	OriginalASR      artifact.Ref       `json:"original_asr"`
	ParentMedia      artifact.Ref       `json:"parent_roughcut"`
	Attempt          artifact.Ref       `json:"accepted_attempt"`
	RetentionReceipt artifact.Ref       `json:"actual_media_verification"`
	ScopedSource     videoingest.Source `json:"scope_media"`
	FirstMS          int64              `json:"parent_start_ms"`
	EndMS            int64              `json:"parent_end_ms"`
}

func scopedSourceSpeech(original videoingest.Speech, raw, clip videoingest.Source, edl videoingest.RoughCutEDL, first, end int64) (videoingest.Speech, error) {
	var out videoingest.Speech
	if first < 0 || end <= first || end-first > 900000 || edl.FPS != 30 || end > edl.OutputFrames*1000/30 || len(edl.Keep) == 0 || original.ClockOrigin != nil {
		return out, errors.New("invalid or nested source word window")
	}
	tokens, err := videoingest.CutTokens(original, raw)
	if err != nil {
		return out, err
	}
	for _, g := range original.Segments {
		if g.WordTimingFallback {
			return out, errors.New("measured original word clock required")
		}
	}
	out = videoingest.Speech{SchemaVersion: original.SchemaVersion, Provider: rawWindowProvider, Model: original.Model, Language: original.Language, SourceSHA256: clip.SHA256, DurationMS: clip.DurationMS}
	prev, seg := -2, -1
	for _, k := range edl.Keep {
		// The picture frame clock and the source audio sample clock can differ.
		// Only the latter can be used to map a spoken word's actual onset.
		sa, sb := k.Source.Start*1600, k.Source.End*1600
		if k.AudioSource != nil {
			sa, sb = k.AudioSource.Start, k.AudioSource.End
		}
		offset := k.Output.Start*1600 - sa
		l, h := max(sa, first*48-offset), min(sb, end*48-offset)
		if h <= l {
			continue
		}
		prev = -2
		i := sort.Search(len(tokens), func(i int) bool { return tokens[i].EndMS*48 > l })
		for ; i < len(tokens) && tokens[i].StartMS*48 < h; i++ {
			t := tokens[i]
			a, b := t.StartMS*48, t.EndMS*48
			if a < l || b > h {
				return out, fmt.Errorf("source word %d crosses a scope or audio-edit boundary", t.Index)
			}
			start, finish, ok := k.MapSourceRange(t.StartMS, t.EndMS)
			if !ok {
				return out, fmt.Errorf("source word %d not mapped by admitted edit", t.Index)
			}
			start -= first
			finish -= first
			if start < 0 || finish > clip.DurationMS || start >= finish {
				return out, fmt.Errorf("source word %d outside render clock", t.Index)
			}
			if prev != t.Index-1 || seg != t.Segment {
				out.Segments = append(out.Segments, videoingest.SpeechSegment{Start: float64(start) / 1000})
			}
			g := &out.Segments[len(out.Segments)-1]
			g.End = float64(finish) / 1000
			g.Text += t.Text
			g.Words = append(g.Words, videoingest.SpeechWord{Start: float64(start) / 1000, End: g.End, Text: t.Text, Probability: t.Score})
			prev, seg = t.Index, t.Segment
		}
	}
	if _, err = videoingest.CutTokens(out, clip); err != nil {
		return out, err
	}
	return out, nil
}

func runPrepareSourceWindow(args []string) error {
	fs := flag.NewFlagSet("roughcut-prepare-window", flag.ContinueOnError)
	raw := fs.String("source", "", "original oral media")
	origin := fs.String("original-plan", "", "single-ASR original prepared-plan reference")
	attempt := fs.String("accepted-attempt", "", "actual accepted parent roughcut attempt reference")
	root := fs.String("parent-root", "", "original accepted roughcut directory")
	first := fs.Int64("start-ms", -1, "first included parent audio millisecond")
	end := fs.Int64("end-ms", -1, "exclusive end on parent audio clock")
	dst := fs.String("output", "", "new local directory")
	cas := fs.String("artifacts", "", "source artifact store")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *raw == "" || *origin == "" || *attempt == "" || *root == "" || *dst == "" || *cas == "" || *first < 0 || *end <= *first || *end-*first > 900000 {
		return errors.New("supply original source and original ASR plan, real accepted parent attempt, bounded millisecond window and new output")
	}
	ar, err := parseRecipeArtifactRef(*attempt)
	if err != nil || ar == nil {
		return errors.New("invalid parent attempt reference")
	}
	pr, err := parseRecipeArtifactRef(*origin)
	if err != nil || pr == nil {
		return errors.New("invalid original plan reference")
	}
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	rawID, err := videoingest.RoughCutSource(ctx, *raw, videoingest.FFmpegToolchain{})
	if err != nil {
		return err
	}
	p, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, *pr, maxArtifact)
	if err != nil || p.Source != rawID || p.SourceReview != nil || p.Semantic != nil || p.SeamReview != nil || p.Tail != nil {
		return errors.New("requires an unmodified original ASR preparation for these exact source bytes")
	}
	sp, err := artifact.ReadJSON[videoingest.Speech](ctx, store, p.Transcript, maxArtifact)
	if err != nil {
		return err
	}
	if sp.ClockOrigin != nil || !strings.HasPrefix(sp.Provider, "faster-whisper/") || !strings.HasPrefix(sp.Model, "sha256:") {
		return errors.New("cannot treat a derived transcript as raw recognition")
	}
	tokens, err := videoingest.CutTokens(sp, rawID)
	if err != nil || !sameRecipeJSON(tokens, p.Tokens) {
		return errors.New("raw source token ledger mismatch")
	}
	a, err := artifact.ReadJSON[autoCutAttempt](ctx, store, *ar, maxArtifact)
	if err != nil || a.Audit.Status != "clean" {
		return errors.New("actual clean retake attempt is required")
	}
	media, err := capabilityRef(a.Results["roughcut"], "media")
	if err != nil {
		return err
	}
	tr, err := capabilityRef(a.Results["reasr"], "transcript")
	if err != nil {
		return err
	}
	exp, parent, _, err := loadCompositionMedia(ctx, store, *root, media)
	if err != nil {
		return err
	}
	plan, _, err := loadCutDecisionInputs(ctx, store, exp.Plan, exp.Approval)
	if err != nil || plan.Source != rawID || exp.Approval != a.Approval {
		return errors.New("accepted roughcut names a different original")
	}
	if *end > exp.Receipt.VideoFrames*1000/30 {
		return errors.New("outside parent media")
	}
	tmpID := rawID
	tmpID.DurationMS = *end - *first
	if _, err = scopedSourceSpeech(sp, rawID, tmpID, exp.Receipt.EDL, *first, *end); err != nil {
		return err
	}
	ver, err := verifyCompositionMedia(ctx, store, *root, *raw, media, tr, ar)
	if err != nil {
		return err
	}
	check, err := capabilityRef(ver, "receipt")
	if err != nil {
		return err
	}
	if err = os.Mkdir(*dst, 0700); err != nil {
		return err
	}
	clip := filepath.Join(*dst, "source.mp4")
	secs := func(ms int64) string { return fmt.Sprintf("%d.%03d", ms/1000, ms%1000) }
	// Speech ends at the selected sample. Quantize only the trailing silence
	// and last picture to the renderer frame grid: extending the source at
	// this boundary would steal the first phoneme of the following sentence.
	frames := (*end - *first) * 30 / 1000
	if (*end-*first)*30%1000 != 0 {
		frames++
	}
	audioSamples := (*end - *first) * 48
	keepAudio := fmt.Sprintf("aresample=48000,atrim=end_sample=%d,apad=whole_len=%d,atrim=end_sample=%d", audioSamples, frames*1600, frames*1600)
	keepPicture := fmt.Sprintf("trim=duration=%s,setsar=1,tpad=stop_mode=clone:stop=1,trim=end_frame=%d", secs(*end-*first), frames)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-v", "error", "-nostdin", "-n", "-ss", secs(*first), "-protocol_whitelist", "file,pipe", "-i", parent, "-map", "0:v:0", "-map", "0:a:0", "-vf", keepPicture, "-af", keepAudio, "-c:v", "libx264", "-preset", "ultrafast", "-crf", "15", "-pix_fmt", "yuv420p", "-threads", "3", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", clip)
	cmd.Stderr = os.Stderr
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("extract from verified parent: %w", err)
	}
	id, err := videoingest.InspectScopedEditingSource(ctx, clip, videoingest.FFmpegToolchain{}, frames)
	if err != nil {
		return err
	}
	if delta := id.DurationMS - (*end - *first); delta < -34 || delta > 34 {
		return errors.New("encoded duration differs by more than one frame")
	}
	ss, err := scopedSourceSpeech(sp, rawID, id, exp.Receipt.EDL, *first, *end)
	if err != nil {
		return err
	}
	proof := sourceWindowClock{"agentfactory.source-window-clock/v1", rawID, *pr, p.Transcript, media, *ar, check, id, *first, *end}
	proofRef, err := saveJSON(ctx, store, proof)
	if err != nil {
		return err
	}
	ss.ClockOrigin = &proofRef
	ref, err := saveJSON(ctx, store, ss)
	if err != nil {
		return err
	}
	policy := videoingest.DefaultRoughCutPolicy()
	policy.RecallRetakeSequences = true
	prepared, err := videoingest.PlanRoughCut(ctx, clip, videoingest.FFmpegToolchain{}, ss, ref, policy)
	if err != nil {
		return err
	}
	planRef, err := saveJSON(ctx, store, prepared)
	if err != nil {
		return err
	}
	if err = writeLocalVideoJSON(filepath.Join(*dst, "plan-ref.json"), planRef); err != nil {
		return err
	}
	if err = writeLocalVideoJSON(filepath.Join(*dst, "source-window-ref.json"), proofRef); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(planRef)
}

// Replaying a prepared plan must not trust caller-authored text that merely
// declares the projected provider. Verify from retained artifact bytes again.
func verifyScopedSourceClock(ctx context.Context, store artifact.Store, id videoingest.Source, speech videoingest.Speech) error {
	if speech.ClockOrigin == nil || speech.Provider != rawWindowProvider {
		return errors.New("missing or inconsistent scope origin")
	}
	r, err := artifact.ReadJSON[sourceWindowClock](ctx, store, *speech.ClockOrigin, maxArtifact)
	if err != nil || r.Schema != "agentfactory.source-window-clock/v1" || r.ScopedSource != id || r.Source == id {
		return errors.New("source window proof names different media")
	}
	pp, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, r.OriginalPlan, maxArtifact)
	if err != nil || pp.Source != r.Source || pp.Transcript != r.OriginalASR || pp.SourceReview != nil || pp.Semantic != nil || pp.Tail != nil || pp.SeamReview != nil {
		return errors.New("source window original ASR identity mismatch")
	}
	original, err := artifact.ReadJSON[videoingest.Speech](ctx, store, r.OriginalASR, maxArtifact)
	if err != nil || original.ClockOrigin != nil || !strings.HasPrefix(original.Provider, "faster-whisper/") || !strings.HasPrefix(original.Model, "sha256:") {
		return errors.New("missing original measured ASR")
	}
	tokens, err := videoingest.CutTokens(original, r.Source)
	if err != nil || !sameRecipeJSON(tokens, pp.Tokens) {
		return errors.New("original ASR ledger mismatch")
	}
	a, err := artifact.ReadJSON[autoCutAttempt](ctx, store, r.Attempt, maxArtifact)
	if err != nil || a.Audit.Status != "clean" {
		return errors.New("parent roughcut is not accepted")
	}
	m, err := capabilityRef(a.Results["roughcut"], "media")
	if err != nil || m != r.ParentMedia {
		return errors.New("parent media does not match reviewed attempt")
	}
	type acceptance struct {
		Schema  string       `json:"schema_version"`
		Passed  bool         `json:"passed"`
		Media   artifact.Ref `json:"media"`
		Attempt artifact.Ref `json:"actual_retake_attempt"`
	}
	v, err := artifact.ReadJSON[acceptance](ctx, store, r.RetentionReceipt, maxArtifact)
	if err != nil || !v.Passed || v.Schema != "agentfactory.roughcut-composition-verification/v1" || v.Attempt != r.Attempt || v.Media != m {
		return errors.New("missing actual parent media retention receipt")
	}
	meta, err := artifact.ReadJSON[compositionMedia](ctx, store, m, maxArtifact)
	if err != nil {
		return err
	}
	exp, err := artifact.ReadJSON[roughCutExport](ctx, store, meta.Export, maxArtifact)
	if err != nil || exp.Receipt.VideoSHA256 != meta.VideoSHA256 || exp.Approval != a.Approval {
		return errors.New("accepted parent export mismatch")
	}
	p, ap, err := loadCutDecisionInputs(ctx, store, exp.Plan, exp.Approval)
	if err != nil || p.Source != r.Source {
		return errors.New("parent source decision disagrees")
	}
	edl, err := videoingest.BuildRoughCutEDL(p, ap.IDs)
	if err != nil || !sameRecipeJSON(edl, exp.Receipt.EDL) {
		return errors.New("parent EDL is not the selected source edit")
	}
	expected, err := scopedSourceSpeech(original, r.Source, id, edl, r.FirstMS, r.EndMS)
	if err != nil {
		return err
	}
	expected.ClockOrigin = speech.ClockOrigin
	if !sameRecipeJSON(expected, speech) {
		return errors.New("scoped wording or timestamps differ from original clock")
	}
	return nil
}
