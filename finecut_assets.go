package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type fineAssetConfig struct {
	EditorialAcquisition []fineassets.Acquisition `json:"editorial_acquisition,omitempty"`
	Assignments          []fineassets.Assignment  `json:"assignments,omitempty"`
	Library              artifact.Ref             `json:"library"`
	Model                string                   `json:"model,omitempty"`
	Endpoint             string                   `json:"endpoint,omitempty"`
	MaxCalls             int                      `json:"max_calls,omitempty"`
	CommonsUserAgent     string                   `json:"commons_user_agent,omitempty"`
	Generate             bool                     `json:"generate,omitempty"`
	Motion               bool                     `json:"motion,omitempty"`
	SceneOnly            bool                     `json:"scene_only,omitempty"`
	SceneCueCoverage     bool                     `json:"scene_cue_coverage,omitempty"`
	RevealApproval       *artifact.Ref            `json:"reveal_approval,omitempty"`

	CarryApproval *artifact.Ref `json:"carry_approval,omitempty"`

	ImageProvider      string `json:"image_provider,omitempty"`
	ImageEndpoint      string `json:"image_endpoint,omitempty"`
	ImageModel         string `json:"image_model,omitempty"`
	ImageMaxCalls      int    `json:"image_max_calls,omitempty"`
	ImageLocalCaptions bool   `json:"image_local_captions,omitempty"`
}
type fineAssetEvidence struct {
	Schema         string                   `json:"schema"`
	Library        artifact.Ref             `json:"library"`
	Base           artifact.Ref             `json:"base"`
	Ledger         fineassets.Ledger        `json:"ledger"`
	Acquisition    []fineassets.Acquisition `json:"acquisition,omitempty"`
	SceneOnly      bool                     `json:"scene_only,omitempty"`
	RevealApproval *artifact.Ref            `json:"reveal_approval,omitempty"`
	CarryApproval  *artifact.Ref            `json:"carry_approval,omitempty"`
}

func configuredImageGenerator(c fineAssetConfig) (fineassets.ImageGenerator, error) {
	key := ""
	if c.ImageProvider == "images-api" {
		key = os.Getenv("AGENTFACTORY_IMAGE_API_KEY")
	}
	return fineassets.NewImageGenerator(fineassets.ImageConfig{Provider: c.ImageProvider, Endpoint: c.ImageEndpoint, Model: c.ImageModel, Key: key})
}

func privateEditingImageOnly(c fineAssetConfig) bool {
	return c.Library != (artifact.Ref{}) && c.Library.Validate() == nil && c.Model == "" && c.MaxCalls == 0 &&
		c.CommonsUserAgent == "" && !c.Generate && !c.Motion && c.ImageProvider == "" && c.ImageEndpoint == "" &&
		c.ImageModel == "" && c.ImageMaxCalls == 0 && !c.ImageLocalCaptions
}

func validateFineAssetConfig(c fineAssetConfig) error {
	if len(c.EditorialAcquisition) > 0 && len(c.Assignments) == 0 {
		return errors.New("editorial acquisition requires exact assignments")
	}
	if len(c.Assignments) > 0 && (!c.SceneCueCoverage || c.RevealApproval == nil) {
		return errors.New("exact editorial assignments require reveal approval")
	}
	if c.RevealApproval != nil && (!c.SceneCueCoverage || c.RevealApproval.Validate() != nil) {
		return errors.New("image reveal approval requires exact caption staging and a valid local proof")
	}
	if (c.SceneOnly || c.SceneCueCoverage) && (!privateEditingImageOnly(c) || !c.SceneOnly) {
		return errors.New("scene-bound image replacement accepts only an explicit private image library")
	}
	if c.ImageProvider == "" {
		if c.ImageEndpoint != "" || c.ImageModel != "" || c.ImageMaxCalls != 0 || c.ImageLocalCaptions {
			return errors.New("image options require an explicit image provider")
		}
	} else {
		if c.ImageMaxCalls < 1 || c.ImageMaxCalls > 8 {
			return errors.New("image generation requires 1..8 calls")
		}
		if c.ImageLocalCaptions && !strings.HasPrefix(c.ImageEndpoint, "http://127.0.0.1:") && !strings.HasPrefix(c.ImageEndpoint, "http://[::1]:") {
			return errors.New("local captions require a loopback HTTP image endpoint")
		}
		if _, err := configuredImageGenerator(c); err != nil {
			return err
		}
	}
	if c.Library == (artifact.Ref{}) && c.CommonsUserAgent == "" && !c.Generate && c.ImageProvider == "" {
		return errors.New("asset mode requires a source or generated concept illustrations")
	}
	if c.Library != (artifact.Ref{}) && c.Library.Validate() != nil {
		return errors.New("invalid asset library reference")
	}
	if c.Model == "" {
		if c.MaxCalls != 0 {
			return errors.New("lexical mode does not call an embedding model")
		}
		return nil
	}
	if len(c.Model) > 128 || strings.Contains(c.Model, "cloud") || strings.Contains(c.Model, "/") || c.MaxCalls < 1 || c.MaxCalls > 8 {
		return errors.New("require exact installed local embedding tag and 1..8 call budget")
	}
	return nil
}
func buildFineAssetPlan(ctx context.Context, store artifact.Store, base hfPlanRecord, c fineAssetConfig) (hfPlanRecord, error) {
	if err := validateFineAssetConfig(c); err != nil {
		return base, err
	}
	if base.AssetEvidence != nil || len(base.Plan.Assets) > 0 {
		return base, errors.New("start with a base plan without illustrations")
	}
	lib := fineassets.Library{Schema: fineassets.Schema, Assets: []fineassets.Asset{}}
	if c.Library != (artifact.Ref{}) {
		var err error
		lib, err = artifact.ReadJSON[fineassets.Library](ctx, store, c.Library, maxArtifact)
		if err != nil {
			return base, err
		}
		if err := lib.Validate(); err != nil {
			return base, err
		}
	}
	ranker := fineassets.VisualRanker
	if c.SceneCueCoverage {
		ranker = fineassets.SceneCaptionRanker
	}
	q, err := fineAssetQueries(base.Plan, c.SceneOnly, ranker)
	if err != nil {
		return base, err
	}
	acquisition := c.EditorialAcquisition
	if len(c.Assignments) > 0 {
		if err := fineassets.ValidateEditorialOrigins(lib, acquisition); err != nil {
			return base, err
		}
	}
	if c.CommonsUserAgent != "" {
		provider, err := fineassets.NewCommons(c.CommonsUserAgent)
		if err != nil {
			return base, err
		}
		acqCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		lib, acquisition, err = fineassets.Acquire(acqCtx, provider, q, lib)
		if err != nil {
			return base, err
		}
	}
	if c.ImageProvider != "" {
		provider, err := configuredImageGenerator(c)
		if err != nil {
			return base, err
		}
		genCtx, cancel := context.WithTimeout(ctx, 8*time.Minute)
		defer cancel()
		var generated []fineassets.Acquisition
		lib, generated, err = fineassets.GenerateAI(genCtx, provider, q, lib, c.ImageMaxCalls, c.ImageLocalCaptions)
		if err != nil {
			return base, err
		}
		acquisition = append(acquisition, generated...)
	}
	if c.Generate || c.ImageProvider != "" {
		var generated []fineassets.Acquisition
		lib, generated, err = fineassets.GenerateConcepts(ctx, q, lib, acquisition)
		if err != nil {
			return base, err
		}
		acquisition = append(acquisition, generated...)
	}
	ledger := fineassets.Ledger{Schema: fineassets.Schema, Method: "lexical", Ranker: ranker, Motion: c.Motion, Queries: q, Assignments: c.Assignments}
	if c.Model != "" && len(lib.Assets) != 0 && len(q) != 0 {
		provider, err := newLocalCutEmbedder(c.Endpoint)
		if err != nil {
			return base, err
		}
		id, err := provider.identity(ctx, c.Model)
		if err != nil {
			return base, err
		}
		texts := fineassets.Texts(lib, q)
		if (len(texts)+15)/16 > c.MaxCalls {
			return base, errors.New("asset embedding budget exceeded")
		}
		ledger.Method, ledger.Model, ledger.ModelDigest = "ollama-local", c.Model, id
		for i := 0; i < len(texts); i += 16 {
			v, err := provider.embed(ctx, c.Model, texts[i:min(i+16, len(texts))])
			if err != nil {
				return base, err
			}
			ledger.Vectors = append(ledger.Vectors, v...)
		}
		after, err := provider.identity(ctx, c.Model)
		if err != nil || after != id {
			return base, errors.New("asset embedding identity changed")
		}
	}
	placements, err := matchFineAssets(lib, q, ledger)
	if err != nil {
		return base, err
	}
	libraryRef, err := saveJSON(ctx, store, lib)
	if err != nil {
		return base, err
	}
	baseRef, err := saveJSON(ctx, store, base)
	if err != nil {
		return base, err
	}
	e, err := saveJSON(ctx, store, fineAssetEvidence{Schema: fineassets.Schema, Library: libraryRef, Base: baseRef, Ledger: ledger, Acquisition: acquisition, SceneOnly: c.SceneOnly, RevealApproval: c.RevealApproval, CarryApproval: c.CarryApproval})
	if err != nil {
		return base, err
	}
	base.AssetEvidence = &e
	base.Plan.Assets = placements
	base.Plan.SceneImagesOnly = c.SceneOnly
	if c.SceneCueCoverage {
		base.Plan.SceneAssetQueryPolicy = ranker
	}
	return base, base.Plan.Validate()
}

// Replay never queries the provider or the original asset folder. All images
// and vector observations are in the content-addressed private store.
func readFineAssetEvidence(ctx context.Context, store artifact.Store, ref artifact.Ref) (fineAssetEvidence, error) {
	var evidence fineAssetEvidence
	if ref.MediaType != "application/json" {
		return evidence, errors.New("asset evidence requires a JSON artifact")
	}
	data, err := readProductionBlob(ctx, store, ref, maxArtifact)
	if err != nil {
		return evidence, err
	}
	if err := decodeNarrative(data, &evidence); err != nil {
		return evidence, fmt.Errorf("asset receipt no longer matches the current format; start a fresh run: %w", err)
	}
	if evidence.Schema != fineassets.Schema {
		return evidence, errors.New("invalid asset evidence")
	}
	return evidence, nil
}

func replayFineAssets(ctx context.Context, store artifact.Store, base hfPlanRecord, ref artifact.Ref) (hfPlanRecord, error) {
	e, err := readFineAssetEvidence(ctx, store, ref)
	if err != nil {
		return base, err
	}
	stored, err := artifact.ReadJSON[hfPlanRecord](ctx, store, e.Base, maxArtifact)
	if err != nil || !sameRecipeJSON(stored, base) {
		return base, errors.New("asset evidence differs from rebuilt base plan")
	}
	lib, err := artifact.ReadJSON[fineassets.Library](ctx, store, e.Library, maxArtifact)
	if err != nil {
		return base, err
	}
	if e.Ledger.Ranker == fineassets.SceneCaptionRanker {
		if len(lib.Assets) == 0 || (len(e.Acquisition) > 0 && (len(e.Ledger.Assignments) == 0 || e.RevealApproval == nil)) {
			return base, errors.New("dense scene staging requires a nonempty reviewed library")
		}
		if len(e.Ledger.Assignments) > 0 {
			if err := fineassets.ValidateEditorialOrigins(lib, e.Acquisition); err != nil {
				return base, err
			}
		}
	}
	q, err := fineAssetQueries(base.Plan, e.SceneOnly, e.Ledger.Ranker)
	if err != nil {
		return base, err
	}
	base.Plan.Assets, err = matchFineAssets(lib, q, e.Ledger)
	if err != nil {
		return base, err
	}
	base.AssetEvidence = &ref
	base.Plan.SceneImagesOnly = e.SceneOnly
	if e.Ledger.Ranker == fineassets.SceneCaptionRanker {
		base.Plan.SceneAssetQueryPolicy = e.Ledger.Ranker
	}
	return base, base.Plan.Validate()
}

func fineAssetQueries(plan videoingest.EditingPlan, sceneOnly bool, ranker string) ([]fineassets.Query, error) {
	if ranker == fineassets.SceneCaptionRanker {
		if !sceneOnly {
			return nil, errors.New("dense scene staging requires scene-only images")
		}
		plan.SceneImagesOnly = true
		plan.SceneAssetQueryPolicy = ranker
	}
	return videoingest.EditingAssetQueries(plan)
}

// Empty acquisition is an explicit no-image outcome, not missing evidence.
func matchFineAssets(lib fineassets.Library, q []fineassets.Query, ledger fineassets.Ledger) ([]fineassets.Placement, error) {
	if len(lib.Assets) == 0 {
		if lib.Schema != fineassets.Schema || ledger.Schema != fineassets.Schema || ledger.Method != "lexical" || (ledger.Ranker != "" && ledger.Ranker != fineassets.VisualRanker) || ledger.Model != "" || ledger.ModelDigest != "" || len(ledger.Vectors) != 0 || len(ledger.Assignments) != 0 || !sameRecipeJSON(q, ledger.Queries) {
			return nil, errors.New("invalid empty acquisition evidence")
		}
		return nil, nil
	}
	return fineassets.Match(lib, q, ledger)
}

func runFineAssets(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	root := fs.String("root", "", "authorized asset folder")
	manifest := fs.String("manifest", "", "local asset manifest JSON")
	from := fs.String("from", "", "base HyperFrames plan reference")
	library := fs.String("library", "", "asset library reference")
	source := fs.String("source", "", "normalized source video")
	model := fs.String("model", "", "installed local Ollama embedding model (optional)")
	endpoint := fs.String("endpoint", "http://127.0.0.1:11434", "local Ollama")
	calls := fs.Int("max-calls", 0, "explicit embedding batch budget")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected asset arguments")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	emit := func(v any) error {
		ref, err := saveJSON(ctx, store, v)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(ref)
	}
	switch command {
	case "finecut-assets-index":
		if *root == "" || *manifest == "" || *from != "" || *library != "" || *source != "" || *model != "" || *calls != 0 {
			return errors.New("index requires root and manifest only")
		}
		var items []fineassets.Input
		if err := decodeCutFile(*manifest, &items); err != nil {
			return err
		}
		lib, err := fineassets.Index(*root, items)
		if err != nil {
			return err
		}
		return emit(lib)
	case "finecut-assets-attach":
		if *source == "" || *from == "" || *library == "" || *root != "" || *manifest != "" {
			return errors.New("attach requires source, base plan and library")
		}
		r, err := parseRecipeArtifactRef(*from)
		if err != nil || r == nil {
			return errors.New("invalid base plan reference")
		}
		l, err := parseRecipeArtifactRef(*library)
		if err != nil || l == nil {
			return errors.New("invalid asset library reference")
		}
		record, err := artifact.ReadJSON[hfPlanRecord](ctx, store, *r, maxArtifact)
		if err != nil {
			return err
		}
		if record.Media != nil {
			return errors.New("standalone attach requires a direct plan")
		}
		rebuilt, err := compileHFPlan(ctx, store, *source, record.Transcript, nil, record.Plan.Title, record.Plan.Layout)
		if err != nil || !sameRecipeJSON(record, rebuilt) {
			return errors.New("base plan differs from source or already contains illustrations")
		}
		out, err := buildFineAssetPlan(ctx, store, rebuilt, fineAssetConfig{Library: *l, Model: *model, Endpoint: *endpoint, MaxCalls: *calls})
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Selected %d illustrative assets; semantic relevance is not certified.\n", len(out.Plan.Assets))
		return emit(out)
	default:
		return errors.New("unknown finecut asset command")
	}
}
