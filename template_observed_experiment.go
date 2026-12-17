package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type syntheticNarrationApproval struct {
	Schema     string                   `json:"schema"`
	SourceSHA  string                   `json:"source_sha256"`
	RawASRSHA  string                   `json:"raw_asr_sha256"`
	Rate       int64                    `json:"sample_rate"`
	Utterances []syntheticNarrationLine `json:"utterances"`
}
type syntheticNarrationLine struct {
	Text  string `json:"text"`
	Start int64  `json:"voice_start_sample"`
	End   int64  `json:"voice_end_sample"`
}
type observedRevealExperiment struct {
	ApprovedRef    artifact.Ref
	Narration      syntheticNarrationApproval
	OriginalSpeech artifact.Ref
	OriginalAudio  videoingest.ASRAudioInput
	ExactCache     *observedReASRCache
	CacheRef       *artifact.Ref
	Facts          *observedFacts
	Windows        *observedWindows
}

func loadObservedRevealExperiment(ctx context.Context, store artifact.Store, voice, asr, source string, plan videoingest.RoughCutPlan) (*observedRevealExperiment, error) {
	var a syntheticNarrationApproval
	b, err := os.ReadFile(voice)
	if err != nil || len(b) > 48<<10 || decodeNarrative(b, &a) != nil || a.Schema != "agentfactory.approved-synthetic-narration/v1" || a.SourceSHA != plan.Source.SHA256 || a.Rate < 8000 || a.Rate > 96000 {
		return nil, errors.New("reviewed synthetic narration receipt does not bind this fixed source")
	}
	j, err := os.ReadFile(asr)
	if err != nil || len(j) > 4<<20 || digest(j) != a.RawASRSHA {
		return nil, errors.New("real original ASR file does not match approved voice receipt")
	}
	var original videoingest.Speech
	if err := decodeNarrative(j, &original); err != nil {
		return nil, err
	}
	existing, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
	if err != nil || !sameRecipeJSON(original, existing) || videoingest.ValidateSpeech(original, plan.Source) != nil {
		return nil, errors.New("approval would replace original ASR evidence rather than use it")
	}
	audio, err := videoingest.MeasureASRAudioInput(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil {
		return nil, err
	}
	if _, err := bindSyntheticNarration(a, original, plan.Source); err != nil {
		return nil, err
	}
	// Store exact user-approved receipt bytes, rather than normalizing its hash.
	ref, err := store.Put(ctx, strings.NewReader(string(b)), "application/json")
	if err != nil {
		return nil, err
	}
	return &observedRevealExperiment{ApprovedRef: ref, Narration: a, OriginalSpeech: plan.Transcript, OriginalAudio: audio}, nil
}
func bindSyntheticNarration(a syntheticNarrationApproval, s videoingest.Speech, id videoingest.Source) (videoingest.Speech, error) {
	if a.Rate < 8000 || len(s.Segments) == 0 || len(s.Segments) != len(a.Utterances) || len(a.Utterances) > 100 {
		return videoingest.Speech{}, errors.New("approved voice and measured ASR need one-to-one sentence observations")
	}
	out := s
	out.SourceSHA256 = id.SHA256
	out.DurationMS = id.DurationMS
	out.Provider = "approved-synthetic-script-on-measured-ASR-windows"
	out.Model = "transcript-override/v1"
	out.Segments = append([]videoingest.SpeechSegment(nil), s.Segments...)
	last := int64(0)
	for i, u := range a.Utterances {
		seg := &out.Segments[i]
		lo, hi := float64(u.Start)/float64(a.Rate), float64(u.End)/float64(a.Rate)
		overlap := math.Max(0, math.Min(hi, seg.End)-math.Max(lo, seg.Start))
		if u.Start < last || u.End <= u.Start || math.Abs(seg.Start-lo) > .65 || math.Abs(seg.End-hi) > .65 || overlap/math.Max(hi-lo, seg.End-seg.Start) < .87 ||
			strings.TrimSpace(u.Text) != u.Text || u.Text == "" || strings.ContainsAny(u.Text, "\r\n\x00") || utf8.RuneCountInString(u.Text) > videoingest.CaptionMaxRunes {
			return videoingest.Speech{}, fmt.Errorf("reviewed synthetic sentence %d does not fit its independently measured ASR window", i+1)
		}
		seg.Text = u.Text
		seg.Words = nil
		seg.WordTimingFallback = true
		last = u.End
	}
	return out, videoingest.ValidateSpeech(out, id)
}
func (e *observedRevealExperiment) apply(ctx context.Context, store artifact.Store, normalizedSource string, raw artifact.Ref) (artifact.Ref, error) {
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, e.OriginalSpeech, maxArtifact)
	if err != nil {
		return artifact.Ref{}, err
	}
	actual, err := videoingest.MeasureASRAudioInput(ctx, normalizedSource, videoingest.FFmpegToolchain{})
	if err != nil {
		return artifact.Ref{}, err
	}
	id, _, err := videoingest.InspectEditingSource(ctx, normalizedSource, videoingest.FFmpegToolchain{})
	if err != nil {
		return artifact.Ref{}, err
	}
	if !e.OriginalAudio.EqualAudio(actual) {
		return artifact.Ref{}, errors.New("normalized keep-mode audio differs from approved source PCM; cannot apply reviewed words")
	}
	revised, err := bindSyntheticNarration(e.Narration, speech, id)
	if err != nil {
		return artifact.Ref{}, err
	}
	// Even if re-ASR disagrees, retain its immutable reference in the experiment
	// log through the production DAG's ordinary transcript output.
	if _, err := artifact.ReadJSON[videoingest.Speech](ctx, store, raw, maxArtifact); err != nil {
		return artifact.Ref{}, err
	}
	return saveJSON(ctx, store, revised)
}

var revealEntryLabel = regexp.MustCompile(`(?:由|为|是)([\p{Han}]{2,11})(?:持有|负责|管理)[。！!，,。]?$`)

func autoOverviewCues(p videoingest.EditingPlan) (replicaComparisonApproval, error) {
	a := replicaComparisonApproval{Schema: comparisonReplicaSchema, ObservationID: templaterules.PatternReveal, Scope: editorialScope{Active: []string{"overview_then_reveal"}}}
	cue := func(i int) narrativePresentationCue {
		return narrativePresentationCue{Cue: i, Quote: p.Captions[i].Text}
	}
	for i, c := range p.Captions {
		if !strings.HasPrefix(c.Text, "其中") || i < 1 || i+2 >= len(p.Captions) {
			continue
		}
		next := p.Captions[i+1].Text
		if negatedVisual.MatchString(c.Text) || negatedVisual.MatchString(next) || strings.Contains(c.Text, "不由") || strings.Contains(next, "不由") {
			continue
		}
		if !strings.HasPrefix(next, "另外") && !strings.HasPrefix(next, "另有") {
			continue
		}
		x, y := revealEntryLabel.FindStringSubmatch(c.Text), revealEntryLabel.FindStringSubmatch(next)
		if len(x) != 2 || len(y) != 2 || x[1] == y[1] {
			continue
		}
		last := p.Captions[i+2].Text
		if !strings.Contains(last, "不是") && !strings.Contains(last, "不能") && !strings.Contains(last, "换") && !strings.Contains(last, "以上") {
			continue
		}
		base := -1
		for j := i - 1; j >= max(0, i-4); j-- {
			q := p.Captions[j].Text
			if strings.Contains(q, "同一张") || strings.Contains(q, "这张表") || strings.Contains(q, "这份清单") {
				base = j
				break
			}
		}
		if base < 0 {
			continue
		}
		a.Common = cue(base)
		a.First = replicaComparisonCondition{Cue: cue(i), Label: x[1], Action: "from_right"}
		a.Second = replicaComparisonCondition{Cue: cue(i + 1), Label: y[1], Action: "from_below"}
		a.Release = cue(i + 2)
		return a, nil
	}
	return a, errors.New("no-match: cannot derive overview, distinct evidence-backed enumeration and an explicit return from the approved source")
}

func buildObservedRevealApproval(ctx context.Context, store artifact.Store, record hfPlanRecord, facts *observedFacts, windows *observedWindows) (artifact.Ref, error) {
	if record.TemplateRule == nil {
		return artifact.Ref{}, errors.New("observed reveal experiment requires a pinned SQLite rule")
	}
	r, err := readRuleResolution(ctx, store, *record.TemplateRule)
	if err != nil {
		return artifact.Ref{}, err
	}
	a, err := autoOverviewCues(record.Plan)
	if err != nil {
		return artifact.Ref{}, err
	}
	if r.Selection.Rule.Observed == nil {
		return artifact.Ref{}, errors.New("selected SQLite row has no observed principles")
	}
	if facts == nil || facts.Approval.SourceSHA != record.Plan.SourceSHA256 {
		return artifact.Ref{}, errors.New("no verified official facts for this narration; do not draw an empty accounting graphic")
	}

	if r.Selection.Rule.Observed.Execution != nil {
		exec := r.Selection.Rule.Observed.Execution
		if exec.Ledger == nil {
			return artifact.Ref{}, errors.New("selected SQLite execution contract does not authorize dated ledger")
		}
		a.WindowExecution = exec.EvidenceWindows != nil
	} else if windows != nil {
		return artifact.Ref{}, errors.New("official evidence windows require an explicit immutable SQLite execution contract")
	}
	a.Windows = windows
	a.Facts = facts
	if err := verifyReplicaObservation(a, &r); err != nil {
		return artifact.Ref{}, err
	}
	if _, err := bindObservedFactBook(record.Plan, a); err != nil {
		return artifact.Ref{}, err
	}
	a.SourceSHA = record.Plan.SourceSHA256
	a.CaptionSHA, err = renderIdentityJSON(record.Plan.Captions)
	if err != nil {
		return artifact.Ref{}, err
	}
	a.ReferenceSHA, a.RuleSHA = r.Selection.TemplateSHA256, r.Selection.Digest
	a.Policy, err = saveJSON(ctx, store, editorialRules{Version: productionEditorialRuleSchema, WarningMaxFrames: 18, CaptionSafeY: 1000})
	if err != nil {
		return artifact.Ref{}, err
	}
	// Stable decorative frame for the approved balance table. The numbers
	// are timed foreground text, never baked into the shared visual.
	g := videoingest.SceneGraphic{Elements: []videoingest.SceneGraphicElement{
		{Kind: "rect", X: 0, Y: 0, Width: 1000, Height: 1000, Color: "#263A51", Stroke: "#75ADCC", StrokeWidth: 8},
		{Kind: "rect", X: 80, Y: 337, Width: 840, Height: 5, Color: "#6487A0"},
		{Kind: "rect", X: 80, Y: 626, Width: 840, Height: 5, Color: "#6487A0"},
	}}
	gref, err := saveJSON(ctx, store, g)
	if err != nil {
		return artifact.Ref{}, err
	}
	a.SubjectGraphic = &gref
	a.SubjectSHA, err = renderIdentityJSON(&g)
	if err != nil {
		return artifact.Ref{}, err
	}
	return saveJSON(ctx, store, a)
}

type observedReASRCache struct {
	Schema      string `json:"schema"`
	MediaSHA    string `json:"media_sha256"`
	RawSHA      string `json:"prior_actual_reasr_sha256"`
	AdapterSHA  string `json:"asr_adapter_sha256"`
	Provider    string `json:"provider"`
	Model       string `json:"model"`
	Language    string `json:"language"`
	Device      string `json:"device"`
	ComputeType string `json:"compute_type"`
	MeasuredRun string `json:"earlier_real_stage"`
}

func (e *observedRevealExperiment) loadExactCache(ctx context.Context, store artifact.Store, manifest, priorRaw, python, model, language string) error {
	var a observedReASRCache
	b, err := os.ReadFile(manifest)
	if err != nil || len(b) > 16<<10 || decodeNarrative(b, &a) != nil || a.Schema != "agentfactory.observed-exact-reasr-cache/v1" || a.MediaSHA != e.Narration.SourceSHA || a.RawSHA != e.Narration.RawASRSHA ||
		a.AdapterSHA != digest(roughCutASRScript) || a.Language != language || a.MeasuredRun == "" {
		return errors.New("measured re-ASR cache is not bound to this exact source, adapter and approved ASR evidence")
	}
	raw, err := os.ReadFile(priorRaw)
	if err != nil || len(raw) > 4<<20 || digest(raw) != a.RawSHA {
		return errors.New("earlier measured re-ASR cache bytes differ")
	}
	var prior videoingest.Speech
	if err := decodeNarrative(raw, &prior); err != nil {
		return err
	}
	rawRecord, err := artifact.ReadJSON[videoingest.Speech](ctx, store, e.OriginalSpeech, maxArtifact)
	if err != nil || !sameRecipeJSON(rawRecord, prior) || prior.Provider != a.Provider || prior.Model != a.Model || prior.Language != a.Language {
		return errors.New("cached re-ASR differs from the actually recorded approved recognition")
	}
	device, compute, err := asrExecutionConfig()
	if err != nil || device != a.Device || compute != a.ComputeType {
		return errors.New("live ASR device/compute do not match measured cache")
	}
	f, err := os.Open(filepath.Join(model, "model.bin"))
	if err != nil {
		return err
	}
	h := sha256.New()
	n, rerr := io.Copy(h, io.LimitReader(f, (4<<30)+1))
	err = errors.Join(rerr, f.Close())
	if err != nil || n < 1 || n > 4<<30 || a.Model != fmt.Sprintf("sha256:%x", h.Sum(nil)) {
		return errors.New("installed ASR model differs from cache")
	}
	ver, err := exec.CommandContext(ctx, python, "-c", "from importlib.metadata import version; print(version('faster-whisper'))").Output()
	if err != nil || a.Provider != "faster-whisper/"+strings.TrimSpace(string(ver)) {
		return errors.New("installed ASR provider version differs from cache")
	}
	stored, err := store.Put(ctx, strings.NewReader(string(b)), "application/json")
	if err != nil {
		return err
	}
	e.ExactCache = &a
	e.CacheRef = &stored
	return nil
}
func (e *observedRevealExperiment) reuseExact(ctx context.Context, store artifact.Store, resources productionResources, media artifact.Ref) (productionValues, error) {
	if e.ExactCache == nil {
		return nil, errors.New("missing exact cache")
	}
	_, path, _, _, err := loadCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), media)
	if err != nil {
		return nil, err
	}
	current, err := videoingest.MeasureASRAudioInput(ctx, path, videoingest.FFmpegToolchain{})
	if err != nil || current != e.OriginalAudio || current.MediaSHA256 != e.ExactCache.MediaSHA {
		return nil, errors.New("refusing cache reuse: complete file, PCM, samples or duration differs")
	}
	return capabilityOutput("transcript", e.OriginalSpeech)
}
