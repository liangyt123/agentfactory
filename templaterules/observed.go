package templaterules

import (
	"errors"
	"slices"
	"strings"
)

const ObservedPolicy = "observed-editorial-candidates/v1"

const (
	PatternSameObject       = "same_object_two_conditions"
	PatternCommentary       = "layered_commentary"
	PatternSplit            = "stable_presenter_changing_evidence"
	PatternReveal           = "overview_then_reveal"
	PatternPresenterRelease = "presenter_question_and_release"
	SupportOriginal         = "reference_observation"
	SupportManual           = "manual_experiment"
	SupportCompiler         = "production_compiler_fixture"
)

// ObservedPatterns is non-normative metadata on the same immutable rule row.
// Specific cue strings, windows, people and case facts stay in private CAS.
type ObservedPatterns struct {
	Policy    string             `json:"policy"`
	Evidence  Ref                `json:"research_manifest"`
	Items     []ObservedPattern  `json:"patterns"`
	Execution *ObservedExecution `json:"scoped_execution,omitempty"`
}

// ObservedExecution is explicit operator approval of supported compiler
// contracts for scoped experiments, independent of rule promotion or target facts.
type ObservedExecution struct {
	Version         string                           `json:"version"`
	Ledger          *ObservedLedgerContract          `json:"ledger,omitempty"`
	EvidenceWindows *ObservedEvidenceWindowsContract `json:"evidence_windows,omitempty"`
}

type ObservedLedgerContract struct {
	Rule            string   `json:"rule"`
	SubjectRelation string   `json:"subject_relation"`
	RequiredFields  []string `json:"required_fields"`
	Retention       string   `json:"retention"`
	FactSource      string   `json:"fact_source"`
}

type ObservedEvidenceWindowsContract struct {
	Rule           string                  `json:"rule"`
	Presenter      string                  `json:"presenter"`
	WindowSwitch   string                  `json:"window_switch"`
	FactSource     string                  `json:"fact_source"`
	VerifiedAssets []ObservedVerifiedAsset `json:"verified_assets,omitempty"`
}

// ObservedVerifiedAsset records reviewed bytes and source applicability only.
// The director chooses whether, when, and how to use an asset.
type ObservedVerifiedAsset struct {
	ID           string `json:"asset_id"`
	SourceSHA256 string `json:"narration_source_sha256"`
	Kind         string `json:"source_kind"`
	URL          string `json:"source_url"`
	Document     Ref    `json:"cas_document"`
}

const ObservedExecutionPolicy = "scoped-observed-render/v1"

func (e *ObservedExecution) Validate(items []ObservedPattern) error {
	if e == nil {
		return nil
	}
	has := func(pattern string) bool {
		for _, r := range items {
			if r.ID == pattern {
				return true
			}
		}
		return false
	}
	if e.Version != ObservedExecutionPolicy || (e.Ledger == nil && e.EvidenceWindows == nil) {
		return errors.New("unsupported or empty observed scoped execution")
	}
	if l := e.Ledger; l != nil {
		if l.Rule != PatternReveal || !has(l.Rule) || l.SubjectRelation != "same_metric_and_holding_basis" ||
			!slices.Equal(l.RequiredFields, []string{"date", "metric", "unit", "total", "dated_components"}) ||
			l.Retention != "retain_prior_items_and_report_context_until_release" || l.FactSource != "per_run_exact_official_source" {
			return errors.New("invalid scoped dated ledger contract")
		}
	}
	if w := e.EvidenceWindows; w != nil {
		if w.Rule != PatternSplit || !has(w.Rule) || w.Presenter != "fixed_within_explanation" || w.WindowSwitch != "at_approved_semantic_cue" || w.FactSource != "per_run_exact_official_source" {
			return errors.New("invalid scoped official evidence windows contract")
		}
		if len(w.VerifiedAssets) > 3 {
			return errors.New("too many verified evidence assets")
		}
		prior := ""
		for _, a := range w.VerifiedAssets {
			if !identifier.MatchString(a.ID) || a.ID <= prior || !shaFormat.MatchString(a.SourceSHA256) ||
				!identifier.MatchString(a.Kind) || !strings.HasPrefix(a.URL, "https://") || len(a.URL) > 300 ||
				!shaFormat.MatchString(a.Document.SHA256) ||
				!oneOf(a.Document.MediaType, "text/html", "application/pdf") ||
				a.Document.Size < 1024 || a.Document.Size > 8<<20 {
				return errors.New("invalid verified evidence asset reference")
			}
			prior = a.ID
		}
	}
	return nil
}

type ObservedPattern struct {
	ID             string   `json:"id"`
	Principle      string   `json:"principle"`
	Stage          string   `json:"stage"`
	Support        []string `json:"support_layers"`
	RealProduction string   `json:"real_production"`
	BlindTransfer  string   `json:"blind_transfer"`
}

func ObservedPrinciple(id string) string {
	switch id {
	case PatternSameObject:
		return "When contrasting different conditions of the same object, retain its identity, scene and position; change only the local actions that help explain the supported condition, at its spoken cue."
	case PatternCommentary:
		return "Establish the topic base before a separate attributed reaction layer; a warranted warning is a brief overlay on that same evidence; return to the presenter at the rhetorical pivot."
	case PatternSplit:
		return "Hold the presenter and the supporting layout stable within one explanation; replace only the evidence window when its next source-supported meaning is introduced."
	case PatternReveal:
		return "Establish the overview and shared visual anchor, then reveal supported items one at a time as the narration advances; no premature facts or invented values."
	case PatternPresenterRelease:
		return "Return to the same presenter when a spoken question or change of topic ends the explanatory stage; do not treat an unfulfilled required visual as that planned release."
	default:
		return ""
	}
}

func (p *ObservedPatterns) validate() error {
	if p == nil {
		return nil
	}
	if p.Policy != ObservedPolicy || !shaFormat.MatchString(p.Evidence.SHA256) || p.Evidence.Size < 1 || p.Evidence.Size > 48<<10 || p.Evidence.MediaType != "application/json" || len(p.Items) < 1 || len(p.Items) > 5 {
		return errors.New("invalid observed-pattern metadata or private manifest")
	}
	prev := ""
	for _, v := range p.Items {
		if v.ID <= prev || ObservedPrinciple(v.ID) == "" || v.Principle != ObservedPrinciple(v.ID) || v.Stage != "candidate_only" || v.RealProduction != "not_verified" || v.BlindTransfer != "not_verified" || len(v.Support) < 1 || len(v.Support) > 3 || !slices.Contains(v.Support, SupportOriginal) {
			return errors.New("invalid observed pattern or unsupported maturity claim")
		}
		prev = v.ID
		last := ""
		for _, s := range v.Support {
			if s <= last || !oneOf(s, SupportOriginal, SupportManual, SupportCompiler) {
				return errors.New("invalid or duplicate observed support layer")
			}
			last = s
		}
	}
	return p.Execution.Validate(p.Items)
}
