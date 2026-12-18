package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type localCutEmbedder struct {
	endpoint string
	client   *http.Client
}

func newLocalCutEmbedder(endpoint string) (*localCutEmbedder, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("embedding endpoint must be local HTTP on 127.0.0.1")
	}
	return &localCutEmbedder{endpoint: strings.TrimSuffix(endpoint, "/"), client: &http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   120 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("embedding redirects forbidden")
		},
	}}, nil
}

func (e *localCutEmbedder) request(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, e.endpoint+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("local embedding API returned HTTP %d", res.StatusCode)
	}
	const limit = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit {
		return errors.New("invalid or oversized embedding response")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return err
	}
	return nil
}

func (e *localCutEmbedder) identity(ctx context.Context, model string) (string, error) {
	var out struct {
		Models []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if err := e.request(ctx, http.MethodGet, "/api/tags", nil, &out); err != nil {
		return "", err
	}
	for _, entry := range out.Models {
		if entry.Name == model {
			return entry.Digest, nil
		}
	}
	return "", errors.New("embedding model not installed locally; use its exact installed tag")
}

func (e *localCutEmbedder) embed(ctx context.Context, model string, texts []string) ([][]float32, error) {
	var out struct {
		Model      string      `json:"model"`
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := e.request(ctx, http.MethodPost, "/api/embed", map[string]any{
		"model": model, "input": texts, "truncate": false,
	}, &out); err != nil {
		return nil, err
	}
	if out.Model != model || len(out.Embeddings) != len(texts) {
		return nil, errors.New("embedding response does not match request")
	}
	return out.Embeddings, nil
}

// Rebuild the acoustic base from the original source and the semantic
// extension from the immutable vector ledger. No model call during render.
func rebuildRoughCutPlan(ctx context.Context, store artifact.Store, source string, tools videoingest.FFmpegToolchain, speech videoingest.Speech, plan videoingest.RoughCutPlan) (videoingest.RoughCutPlan, error) {
	if speech.ClockOrigin != nil || speech.Provider == rawWindowProvider {
		if err := verifyScopedSourceClock(ctx, store, plan.Source, speech); err != nil {
			return videoingest.RoughCutPlan{}, err
		}
	}
	if plan.Tail != nil {
		basePlan := plan
		basePlan.Tail = nil
		rebuilt, err := rebuildRoughCutPlan(ctx, store, source, tools, speech, basePlan)
		if err != nil {
			return rebuilt, err
		}
		approval, err := bindSourceTailApproval(ctx, store, rebuilt, source, tools, *plan.Tail)
		if err != nil {
			return rebuilt, err
		}
		rebuilt.Tail = &approval
		return rebuilt, nil
	}
	if plan.SeamReview != nil {
		return replayRoughcutSeams(ctx, store, source, tools, plan, speech, *plan.SeamReview)
	}
	base, err := videoingest.PlanRoughCut(ctx, source, tools, speech, plan.Transcript, plan.Policy)
	if err != nil {
		return base, err
	}
	if plan.SourceReview != nil {
		e, err := artifact.ReadJSON[sourceReviewEvidence](ctx, store, *plan.SourceReview, maxArtifact)
		if err != nil {
			return base, err
		}
		prior, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, e.Base, maxArtifact)
		if err != nil || prior.SourceReview != nil || e.ReviewedTokens != len(base.Tokens) || e.Proposals == nil {
			return base, errors.New("invalid source review evidence")
		}
		rebuilt, err := rebuildRoughCutPlan(ctx, store, source, tools, speech, prior)
		if err != nil {
			return base, fmt.Errorf("rebuild reviewed source-plan base: %w", err)
		}
		if !sameRoughcutPlanExceptToolVersions(rebuilt, prior) {
			return base, fmt.Errorf("source review base differs from original evidence; changed fields: %v", jsonTopLevelDifferences(prior, rebuilt))
		}
		if e.ReusedFrom != nil {
			old, err := loadReusableSourceReview(ctx, store, rebuilt, *e.ReusedFrom)
			if err != nil || !sameRecipeJSON(old.Proposals, e.Proposals) {
				return base, errors.New("reused source review differs from prior decisions")
			}
		}
		return videoingest.ApplySourceReview(ctx, source, tools, rebuilt, e.Proposals, *plan.SourceReview)
	}
	if plan.Semantic == nil {
		return base, nil
	}
	evidence, err := artifact.ReadJSON[videoingest.SemanticEvidence](ctx, store, *plan.Semantic, maxArtifact)
	if err != nil {
		return base, err
	}
	stored, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, evidence.Base, maxArtifact)
	if err != nil || !sameRecipeJSON(base, stored) {
		return base, errors.New("semantic base does not match remeasured source")
	}
	return videoingest.ApplySemanticEvidence(base, evidence, *plan.Semantic)
}

func runRoughCutSemantic(args []string) error {
	fs := flag.NewFlagSet("roughcut-semantic", flag.ContinueOnError)
	from := fs.String("from", "", "immutable original roughcut plan reference")
	endpoint := fs.String("endpoint", "http://127.0.0.1:11434", "trusted local Ollama endpoint")
	model := fs.String("model", "", "exact installed embedding model tag")
	threshold := fs.Float64("threshold", 0.88, "cosine recall threshold")
	budget := fs.Int("max-calls", 0, "explicit embedding batch budget")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *from == "" || *model == "" || len(*model) > 128 ||
		strings.Contains(*model, "cloud") || strings.Contains(*model, "/") ||
		*budget < 1 || *budget > 32 || !(*threshold >= 0.75 && *threshold <= 0.99) {
		return errors.New("semantic recall requires an explicit local model, threshold and 1..32 batch budget")
	}
	ref, err := parseRecipeArtifactRef(*from)
	if err != nil || ref == nil {
		return errors.New("invalid roughcut plan reference")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	base, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, *ref, maxArtifact)
	if err != nil {
		return err
	}
	if base.Semantic != nil {
		return errors.New("start from the original lexical plan")
	}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, base.Transcript, maxArtifact)
	if err != nil {
		return err
	}
	tokens, err := videoingest.CutTokens(speech, base.Source)
	if err != nil || !sameRecipeJSON(tokens, base.Tokens) {
		return errors.New("plan tokens differ from source transcript")
	}
	utterances, err := videoingest.SemanticUtterances(base.Tokens)
	if err != nil {
		return err
	}
	const batch = 16
	if len(utterances) < 2 || (len(utterances)+batch-1)/batch > *budget {
		return errors.New("utterance count is too small or exceeds embedding budget")
	}
	provider, err := newLocalCutEmbedder(*endpoint)
	if err != nil {
		return err
	}
	identity, err := provider.identity(ctx, *model)
	if err != nil {
		return err
	}
	if len(identity) != 64 {
		return errors.New("installed model has no usable digest")
	}
	evidence := videoingest.SemanticEvidence{SchemaVersion: videoingest.SemanticSchema, Base: *ref,
		Provider: "ollama-local", Model: *model, ModelDigest: identity, Threshold: *threshold, Utterances: utterances}
	for i := 0; i < len(utterances); i += batch {
		texts := []string{}
		for _, u := range utterances[i:min(i+batch, len(utterances))] {
			texts = append(texts, u.Text)
		}
		vectors, err := provider.embed(ctx, *model, texts)
		if err != nil {
			return err
		}
		for _, row := range vectors {
			if len(row) < 2 || len(row) > 2048 {
				return errors.New("embedding dimension exceeds supported bound")
			}
		}
		evidence.Vectors = append(evidence.Vectors, vectors...)
	}
	after, err := provider.identity(ctx, *model)
	if err != nil || after != identity {
		return errors.New("embedding model identity changed")
	}
	evidenceRef, err := saveJSON(ctx, store, evidence)
	if err != nil {
		return err
	}
	plan, err := videoingest.ApplySemanticEvidence(base, evidence, evidenceRef)
	if err != nil {
		return err
	}
	planRef, err := saveJSON(ctx, store, plan)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Ref  artifact.Ref             `json:"ref"`
		Plan videoingest.RoughCutPlan `json:"plan"`
	}{planRef, plan})
}
