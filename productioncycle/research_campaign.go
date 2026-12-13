package productioncycle

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ResearchCampaignSpec freezes the conditions before the first trial. Units
// are dispatch reservations, not a claim of measured token or GPU consumption.
type ResearchCampaignSpec struct {
	Baseline                      ResearcherSnapshot
	Suites                        ResearchSuiteSpec
	Deadline                      time.Time
	ResearchUnits, EvolutionUnits uint64
}

// SourceObservation is the development-only evidence packet supplied by the
// trusted source adapter. The optimizer is not given transfer specifications.
type SourceObservation struct {
	Trial       ResearchTrial
	Development json.RawMessage
}

// ResearchCampaignAdapter must resolve and verify snapshot assets, create a
// fresh workspace per trial, enforce actual limits and authenticate receipts.
// Implementations are trusted; these Go interfaces are not a sandbox.
type ResearchCampaignAdapter interface {
	Source(context.Context, ResearcherSnapshot, ResearchTrialSpec) (SourceObservation, error)
	Evolve(context.Context, ResearcherSnapshot, []SourceObservation) (ResearcherSnapshot, error)
	Transfer(context.Context, ResearcherSnapshot, ResearchTrialSpec) (ResearchTrial, error)
}

type ResearchCampaignReport struct {
	Status                    string
	Failure                   string
	BaselineSHA, CandidateSHA string
	Source                    []SourceObservation
	Candidate                 *ResearcherSnapshot
	Baseline, Evolved         []ResearchTrial
	Comparison                *ResearchComparison
	ReservedUnits             uint64
	PromotionAllowed          bool
}

func (s ResearchCampaignSpec) budget() (ResearchBudgetSpec, error) {
	if _, err := s.Baseline.Digest(); err != nil {
		return ResearchBudgetSpec{}, err
	}
	if err := s.Suites.Validate(); err != nil {
		return ResearchBudgetSpec{}, err
	}
	if s.Deadline.IsZero() || s.ResearchUnits == 0 || s.EvolutionUnits == 0 || s.ResearchUnits > 1000000 || s.EvolutionUnits > 1000000 {
		return ResearchBudgetSpec{}, fmt.Errorf("invalid campaign budget")
	}
	id, err := researchHash(s)
	return ResearchBudgetSpec{id, s.Deadline.UTC(), uint64(len(s.Suites.Source)+2*len(s.Suites.Transfer))*s.ResearchUnits + s.EvolutionUnits}, err
}

func validCampaignTrial(t ResearchTrial, spec ResearchTrialSpec, researcher string) bool {
	return t.ResearchTrialSpec == spec && t.ResearcherSHA == researcher && researchDigest(t.ReceiptSHA) && t.Status == "completed" && t.Score >= 0 && t.Score <= 1000000
}

// campaignPhase is called by the existing StepHarbor DAG. Each phase is
// finite, consumes its reserved budget and exposes no transfer data to Evolve.
// No phase is replayed on an ambiguous failure; callers must start fresh.
func campaignPhase(ctx context.Context, spec ResearchCampaignSpec, adapter ResearchCampaignAdapter, budget *ResearchBudget, report ResearchCampaignReport, phase string) (ResearchCampaignReport, error) {
	fail := func(err error) (ResearchCampaignReport, error) {
		report.Status = "incomplete"
		report.Failure = phase + ": " + err.Error()
		report.ReservedUnits = budget.Used()
		return report, err
	}
	reserve := func(n uint64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return budget.Reserve(n)
	}
	ctx, cancel := context.WithDeadline(ctx, spec.Deadline)
	defer cancel()
	seen := map[string]bool{}
	for _, x := range report.Source {
		seen[x.Trial.ReceiptSHA] = true
	}
	for _, x := range report.Baseline {
		seen[x.ReceiptSHA] = true
	}
	for _, x := range report.Evolved {
		seen[x.ReceiptSHA] = true
	}
	switch phase {
	case "source":
		if report.Status != "prepared" {
			return fail(fmt.Errorf("invalid source phase"))
		}
		total := 0
		for _, trial := range spec.Suites.Source {
			if err := reserve(spec.ResearchUnits); err != nil {
				return fail(err)
			}
			x, err := adapter.Source(ctx, spec.Baseline, trial)
			if err != nil {
				return fail(err)
			}
			if !validCampaignTrial(x.Trial, trial, report.BaselineSHA) || seen[x.Trial.ReceiptSHA] || len(x.Development) == 0 || len(x.Development) > 64<<10 || !json.Valid(x.Development) {
				return fail(fmt.Errorf("invalid source observation"))
			}
			total += len(x.Development)
			if total > 128<<10 {
				return fail(fmt.Errorf("source evidence exceeds campaign bounds"))
			}
			seen[x.Trial.ReceiptSHA] = true
			x.Development = append(json.RawMessage(nil), x.Development...)
			report.Source = append(report.Source, x)
		}
		report.Status = "source_complete"
	case "evolve":
		if report.Status != "source_complete" || len(report.Source) != len(spec.Suites.Source) {
			return fail(fmt.Errorf("invalid evolution phase"))
		}
		if err := reserve(spec.EvolutionUnits); err != nil {
			return fail(err)
		}
		// Copy the evidence so the callback cannot mutate the archived report.
		evidence := append([]SourceObservation(nil), report.Source...)
		for i := range evidence {
			evidence[i].Development = append(json.RawMessage(nil), evidence[i].Development...)
		}
		child, err := adapter.Evolve(ctx, spec.Baseline, evidence)
		if err != nil {
			return fail(err)
		}
		if err := CheckMethodRevision(spec.Baseline, child); err != nil {
			return fail(err)
		}
		report.CandidateSHA, _ = child.Digest()
		report.Candidate = &child
		report.Status = "candidate_frozen"
	case "transfer":
		if report.Status != "candidate_frozen" || report.Candidate == nil {
			return fail(fmt.Errorf("invalid transfer phase"))
		}
		for _, trial := range spec.Suites.Transfer {
			for _, arm := range []struct {
				snapshot ResearcherSnapshot
				id       string
				rows     *[]ResearchTrial
			}{{spec.Baseline, report.BaselineSHA, &report.Baseline}, {*report.Candidate, report.CandidateSHA, &report.Evolved}} {
				if err := reserve(spec.ResearchUnits); err != nil {
					return fail(err)
				}
				x, err := adapter.Transfer(ctx, arm.snapshot, trial)
				if err != nil {
					return fail(err)
				}
				if !validCampaignTrial(x, trial, arm.id) || seen[x.ReceiptSHA] {
					return fail(fmt.Errorf("invalid transfer observation"))
				}
				seen[x.ReceiptSHA] = true
				*arm.rows = append(*arm.rows, x)
			}
		}
		comparison, err := CompareResearchTrials(ResearchComparisonSpec{report.BaselineSHA, report.CandidateSHA, spec.Suites.Transfer}, report.Baseline, report.Evolved)
		if err != nil {
			return fail(err)
		}
		report.Comparison = &comparison
		report.Status = "comparison_complete"
	default:
		return fail(fmt.Errorf("unknown campaign phase"))
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	report.ReservedUnits = budget.Used()
	return report, nil
}
