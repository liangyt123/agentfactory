package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const verifiedAssetCommand = "template-rule-assets"

func verifiedAssets(o *templaterules.ObservedPatterns) []templaterules.ObservedVerifiedAsset {
	if o == nil || o.Execution == nil || o.Execution.EvidenceWindows == nil {
		return nil
	}
	return o.Execution.EvidenceWindows.VerifiedAssets
}

func verifyObservedAsset(ctx context.Context, store artifact.Store, c *templaterules.ObservedVerifiedAsset, templateSHA string) ([]byte, error) {
	if c == nil {
		return nil, nil
	}
	if c.SourceSHA256 == templateSHA {
		return nil, errors.New("verified asset target cannot be the reference")
	}
	spec, known := observedWindowSpecFor(c.Kind)
	if !known || spec.mime != c.Document.MediaType {
		return nil, errors.New("verified asset source kind or MIME mismatch")
	}
	raw, err := readProductionBlob(ctx, store, narrativeArtifact(c.Document), 8<<20)
	if err != nil {
		return nil, fmt.Errorf("verified asset CAS bytes missing or changed: %w", err)
	}
	if err := verifyObservedWindowSource(ctx, spec, observedWindowSource{Kind: c.Kind, SHA: c.Document.SHA256, URL: c.URL}, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func importVerifiedAsset(ctx context.Context, store artifact.Store, approval, dir, kind string) (*templaterules.ObservedVerifiedAsset, error) {
	var a observedWindowApproval
	if err := readNarrativeFile(approval, 8<<10, &a); err != nil {
		return nil, err
	}
	if a.Schema != "agentfactory.observed-window-sources/v1" || !canonicalEditorialHash(a.SourceSHA) ||
		len(a.Documents) < 1 || len(a.Documents) > len(observedWindowSources) {
		return nil, errors.New("verified asset import needs a bounded reviewed source approval")
	}
	var match *observedWindowSource
	for _, d := range a.Documents {
		if d.Kind != kind {
			continue
		}
		if match != nil {
			return nil, errors.New("ambiguous approved asset")
		}
		match = &d
	}
	if match == nil || !canonicalEditorialHash(match.SHA) {
		return nil, errors.New("no reviewed and pinned source asset")
	}
	spec, known := observedWindowSpecFor(match.Kind)
	if !known {
		return nil, errors.New("no verifier for approved asset kind")
	}
	raw, err := readScopedAssetLocal(filepath.Join(dir, match.SHA), 8<<20)
	if err != nil {
		return nil, err
	}
	if err := verifyObservedWindowSource(ctx, spec, *match, raw); err != nil {
		return nil, err
	}
	ref, err := store.Put(ctx, bytes.NewReader(raw), spec.mime)
	if err != nil {
		return nil, err
	}
	return &templaterules.ObservedVerifiedAsset{
		ID: match.Kind, SourceSHA256: a.SourceSHA, Kind: match.Kind, URL: match.URL,
		Document: templaterules.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType},
	}, nil
}

func readScopedAssetLocal(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > limit {
		return nil, errors.New("missing or oversized regular scoped asset input")
	}
	fp, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fp.Close()
	raw, err := io.ReadAll(io.LimitReader(fp, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() {
		return nil, errors.New("scoped asset input changed during read")
	}
	return raw, nil
}

func registerVerifiedAsset(ctx context.Context, store artifact.Store, baseDB, base, outputDB, version, approval, dir, kind string) (templaterules.Resolved, error) {
	var empty templaterules.Resolved
	if _, err := os.Lstat(outputDB); !errors.Is(err, os.ErrNotExist) {
		return empty, errors.New("verified asset registration requires a fresh isolated SQLite output")
	}
	dest, err := templaterules.Parse(version)
	if err != nil {
		return empty, err
	}
	baseSel, err := templaterules.Parse(base)
	if err != nil || dest.Name != baseSel.Name || dest.Version == baseSel.Version {
		return empty, errors.New("asset trial requires a distinct version of the same rule")
	}
	_, resolved, err := resolveTemplateRuleProduction(ctx, store, baseDB, base)
	if err != nil {
		return empty, fmt.Errorf("verify inherited rule: %w", err)
	}
	v := resolved.Selection.Version
	o := v.Rule.Observed
	if o == nil || o.Execution == nil || o.Execution.EvidenceWindows == nil || len(verifiedAssets(o)) != 0 {
		return empty, errors.New("verified existing observed evidence-windows contract required")
	}
	c, err := importVerifiedAsset(ctx, store, approval, dir, kind)
	if err != nil {
		return empty, err
	}
	// Install only after project-and-CAS verification, using the original
	// application SQLite API; no scratch schema or new graph node.
	v.Version = dest.Version
	o.Execution.EvidenceWindows.VerifiedAssets = []templaterules.ObservedVerifiedAsset{*c}
	if err := o.Execution.Validate(o.Items); err != nil {
		return empty, err
	}
	if _, err := replayObservedExecution(ctx, store, o, v.TemplateSHA256); err != nil {
		return empty, err
	}
	return templaterules.Register(ctx, outputDB, v)
}

type observedAssetBinding struct {
	Schema           string                              `json:"schema"`
	Rule             artifact.Ref                        `json:"resolved_rule"`
	Version          string                              `json:"version"`
	RuleSHA          string                              `json:"rule_sha256"`
	SourceSHA        string                              `json:"narration_source_sha256"`
	ApprovalSHA      string                              `json:"clock_approval_sha256"`
	ASRSHA           string                              `json:"measured_asr_sha256"`
	Cue              int                                 `json:"approved_cue_index"`
	StartSeconds     float64                             `json:"start_seconds"`
	EndSeconds       float64                             `json:"end_seconds"`
	Clock            string                              `json:"clock"`
	Card             templaterules.ObservedVerifiedAsset `json:"card"`
	Materialized     string                              `json:"verified_materialized_file"`
	RenderStatus     string                              `json:"render_status"`
	Choice           observedAssetChoice                 `json:"director_choice"`
	ChoiceSHA        string                              `json:"director_choice_sha256"`
	PromotionAllowed bool                                `json:"promotion_allowed"`
}

// AssetChoice is a narrowly typed director handoff. No semantic parsing
// happens here and a plan does not claim that those layers have rendered.
type observedAssetChoice struct {
	Schema          string `json:"schema"`
	SourceSHA       string `json:"narration_source_sha256"`
	RuleSHA         string `json:"rule_sha256"`
	AssetID         string `json:"asset_id"`
	TargetCue       int    `json:"target_cue_index"`
	RetainLayerID   string `json:"retain_layer_id"`
	IncomingLayerID string `json:"incoming_layer_id"`
	Release         string `json:"release_on"`
}

var observedPlanLayerID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func validateObservedAssetChoice(v observedAssetChoice, sourceSHA, ruleSHA string, cueCount int) error {
	if v.Schema != "agentfactory.observed-asset-choice/v1" || v.SourceSHA != sourceSHA || v.RuleSHA != ruleSHA ||
		!observedPlanLayerID.MatchString(v.AssetID) || v.TargetCue < 0 || v.TargetCue >= cueCount ||
		!observedPlanLayerID.MatchString(v.RetainLayerID) || !observedPlanLayerID.MatchString(v.IncomingLayerID) ||
		v.RetainLayerID == v.IncomingLayerID || v.Release != "incoming_layer_entry" {
		return errors.New("invalid or out-of-scope director asset choice")
	}
	return nil
}

func prepareVerifiedAsset(ctx context.Context, store artifact.Store, db, version, source, approval, asr, choice, dir string) (observedAssetBinding, error) {
	var empty observedAssetBinding
	ref, r, err := resolveTemplateRuleProduction(ctx, store, db, version)
	if err != nil {
		return empty, err
	}
	assets := verifiedAssets(r.Selection.Rule.Observed)
	if len(assets) == 0 {
		return empty, errors.New("requested version has no verified assets")
	}
	id, _, err := videoingest.InspectEditingSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil {
		return empty, err
	}
	choiceRaw, err := readScopedAssetLocal(choice, 8<<10)
	if err != nil {
		return empty, err
	}
	var selected observedAssetChoice
	if err = decodeNarrative(choiceRaw, &selected); err != nil {
		return empty, err
	}
	var c *templaterules.ObservedVerifiedAsset
	for _, asset := range assets {
		if asset.ID == selected.AssetID {
			a := asset
			c = &a
		}
	}
	if c == nil {
		return empty, errors.New("director selected an asset absent from this rule version")
	}

	if id.SHA256 != c.SourceSHA256 {
		return empty, errors.New("asset is not authorized for this approved narration source")
	}
	raw, err := readScopedAssetLocal(approval, 48<<10)
	if err != nil {
		return empty, err
	}
	var a syntheticNarrationApproval
	if decodeNarrative(raw, &a) != nil || a.Schema != "agentfactory.approved-synthetic-narration/v1" ||
		a.SourceSHA != id.SHA256 || a.Rate < 8000 || a.Rate > 96000 {
		return empty, errors.New("target cue approval does not bind this narration source")
	}
	speechRaw, err := readScopedAssetLocal(asr, 4<<20)
	if err != nil || digest(speechRaw) != a.RawASRSHA {
		return empty, errors.New("target measured ASR differs from approved clock evidence")
	}
	var measured videoingest.Speech
	if decodeNarrative(speechRaw, &measured) != nil || videoingest.ValidateSpeech(measured, id) != nil {
		return empty, errors.New("invalid source-bound measured ASR")
	}
	approved, err := bindSyntheticNarration(a, measured, id)
	if err != nil {
		return empty, err
	}
	if err := validateObservedAssetChoice(selected, id.SHA256, r.Selection.Digest, len(approved.Segments)); err != nil {
		return empty, err
	}
	i := selected.TargetCue

	doc, err := verifyObservedAsset(ctx, store, c, r.Selection.TemplateSHA256)
	if err != nil {
		return empty, err
	}
	out := observedAssetBinding{
		Schema: "agentfactory.scoped-verified-asset/v1", Rule: ref, Version: version, RuleSHA: r.Selection.Digest,
		SourceSHA: id.SHA256, ApprovalSHA: digest(raw), ASRSHA: digest(speechRaw), Cue: i,
		StartSeconds: measured.Segments[i].Start, EndSeconds: measured.Segments[i].End,
		Clock: "approved_target_asr_segment", Card: *c, Materialized: "verified-document.blob", RenderStatus: "not_run", Choice: selected, ChoiceSHA: digest(choiceRaw),
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return empty, fmt.Errorf("verified asset output must be a fresh private directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, out.Materialized), doc, 0600); err != nil {
		return empty, err
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return empty, err
	}
	if err := os.WriteFile(filepath.Join(dir, "verified-asset-binding.json"), append(b, '\n'), 0600); err != nil {
		return empty, err
	}
	return out, nil
}

func runFirstOfficialCard(args []string, w io.Writer) error {
	if len(args) < 1 || args[0] != "register" && args[0] != "prepare" {
		return errors.New("choose template-rule-assets register or prepare")
	}
	f := flag.NewFlagSet(verifiedAssetCommand+" "+args[0], flag.ContinueOnError)
	cas := f.String("artifacts", "", "existing private CAS")
	db := f.String("db", "", "template-rule SQLite")
	version := f.String("rule", "", "exact name@version")
	if args[0] == "register" {
		base := f.String("base-rule", "", "exact inherited name@version from -db")
		out := f.String("trial-db", "", "new isolated SQLite output")
		approval := f.String("sources", "", "reviewed official source approval")
		dir := f.String("source-assets", "", "directory with exact digest-named public evidence")
		kind := f.String("asset-id", "", "one reviewed source kind to register as an asset")
		if err := f.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if f.NArg() != 0 || *db == "" || *version == "" || *cas == "" || *base == "" || *out == "" || *approval == "" || *dir == "" || *kind == "" {
			return errors.New("register requires explicit DB, exact versions, CAS and reviewed official evidence")
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		store, err := artifact.NewFilesystem(*cas, maxArtifact)
		if err != nil {
			return err
		}
		r, err := registerVerifiedAsset(ctx, store, *db, *base, *out, *version, *approval, *dir, *kind)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(r)
	}
	source := f.String("source", "", "actual bare-narration source")
	approval := f.String("approved-narration", "", "approved target narration")
	asr := f.String("target-asr", "", "measured target ASR")
	choice := f.String("director-choice", "", "typed director selection bound to this rule and narration")
	dir := f.String("out", "", "fresh private work directory")
	if err := f.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || *db == "" || *version == "" || *cas == "" || *source == "" || *approval == "" || *asr == "" || *dir == "" || *choice == "" {
		return errors.New("prepare requires exact rule, CAS, actual narration/clock and a fresh work directory")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	r, err := prepareVerifiedAsset(ctx, store, *db, *version, *source, *approval, *asr, *choice, *dir)
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(r)
}
