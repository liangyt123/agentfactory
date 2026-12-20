package main

import (
	"errors"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
)

// Restrict the two derived quantities to inputs pinned by independently
// reviewed exact source rows. Observation of numeric typography never
// authorizes a conversion or a new factual claim.
func sourceMetricTreatment(a assetRevealImage, anchor, captions string) (*videoingest.SourceMetricTreatment, error) {
	doc := a.SourceEvidence
	if doc == nil || len(doc.Rows) == 0 {
		return nil, errors.New("recovery needs an independently reviewed original source row")
	}
	d := doc.Display
	var m videoingest.SourceMetricTreatment
	witness := func(id string) bool {
		for _, r := range doc.Rows {
			if r.Source.SHA256 == id {
				return true
			}
		}
		return false
	}
	switch d.Job {
	case videoingest.EvidenceForward:
		m.Mode = videoingest.MetricForwardTarget
	case videoingest.EvidenceActual:
		// The audited p8 row expressly identifies eight customers' lifetime
		// TCV at floor pricing. The similar-looking $91.1bn RPO is excluded.
		if doc.Origin != "https://investor.sandisk.com/static-files/9023ed3e-9baf-44f1-944d-dbe81121ea31#page=8" || !witness("1b78a29dbd4132d6a4de30bc4396d9f05414c2512829eff449fdc442ebcdfa93") ||
			!strings.Contains(captions, anchor) || len(anchor) == 0 {
			return nil, errors.New("no reviewed exact–spoken TCV rounding proof; hold conflicting dual headline")
		}
		m.Mode, m.Spoken = videoingest.MetricFloorFootnote, anchor
	case videoingest.EvidenceOperation:
		if doc.Origin != "https://www1.hkexnews.hk/listedco/listconews/sehk/2026/0813/2026081300353.pdf#page=5" || !witness("d6a070c82501f9e4da4fa7cc7802d9bceefb42f7abd7ba17e2510f6b5fa7b24a") ||
			d.Period != "2Q26" {
			return nil, errors.New("no reviewed capacity denominator; cannot display a remaining-capacity bar")
		}
		n, e := videoingest.CapacityTenths(d.Value)
		if e != nil {
			return nil, e
		}
		m.Mode, m.UsedTenths, m.RemainingTenths = videoingest.MetricFixedUtilized, n, 1000-n
	default:
		return nil, nil // No recovered styling exists for this metric meaning.
	}
	if e := m.Validate(d); e != nil {
		return nil, e
	}
	return &m, nil
}
