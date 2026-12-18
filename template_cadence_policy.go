package main

import (
	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/productioncycle"
)

type templateCadencePolicy string

const (
	cadenceGate       templateCadencePolicy = "reference_band_gate"
	cadenceDiagnostic templateCadencePolicy = "diagnostic_only"
)

func templateCadenceFor(r hfPlanRecord) templateCadencePolicy {
	// The current normal fixed-rule director has a bound paragraph Skill.
	// Raw-template, legacy storyboard, and replica experiments keep their lane.
	if r.TemplateRule != nil && r.DirectorPolicy == audienceSkillStoryboardPolicy && r.ReplicaApproval == nil {
		return cadenceDiagnostic
	}
	return cadenceGate
}

func (p templateCadencePolicy) caseID() string {
	if p == cadenceDiagnostic {
		return "rhythm_evidence"
	}
	return "rhythm_screen"
}

func (p templateCadencePolicy) check(reference, candidate finevisual.Rhythm, videoSHA string) productioncycle.CaseResult {
	passed := finevisual.RhythmScreen(reference, candidate)
	if p == cadenceDiagnostic {
		// Observations must still come from both sources; their difference is
		// not a creative verdict. Do not substitute "pass" for a missed band.
		passed = canonicalEditorialHash(reference.SourceSHA) && canonicalEditorialHash(videoSHA) &&
			reference.SourceSHA != videoSHA && candidate.SourceSHA == videoSHA &&
			reference.Samples >= 4 && candidate.Samples >= 4
	}
	return productioncycle.CaseResult{ID: p.caseID(), Passed: passed}
}

func (p templateCadencePolicy) editorialPassed(items []sceneVisualVerdict, scenes int) bool {
	if !visualVerdictsPassed(items, scenes) {
		return false
	}
	if p == cadenceDiagnostic {
		for _, item := range items {
			if !item.hasBoundReviewSamples() {
				return false
			}
		}
	}
	return true
}
