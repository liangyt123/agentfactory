package main

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/videoingest"
)

// Evidence layouts display these exact fields together. The author's focus
// phrase is a locator, never a substitute for the actual reading load.
func sourceReadingFields(e videoingest.SourceEvidenceScene) ([]string, error) {
	if err := e.ValidateFields(); err != nil {
		return nil, err
	}
	group := []string{e.Period, e.Metric, e.Context}
	if !e.PublisherAsTitle {
		group = append([]string{e.Title}, group...)
	}
	if e.Job == videoingest.EvidenceCompare {
		g := func(n int64) string { return fmt.Sprintf("%d.%d", n/10, n%10) }
		return append(group, e.PriorPeriod, g(e.PriorTenths), g(e.CurrentTenths), e.ComparisonChange()), nil
	}
	return append(group, e.Value), nil
}

// An engineering floor, not a reading-speed measurement. Use character
// groups for non-Latin words, and small chunks of Latin/number runs so
// punctuation and source formatting alone do not inflate the budget.
func readingUnits(s string) int64 {
	var out, run int64
	flush := func() {
		out += (run + 4) / 5
		run = 0
	}
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Latin, r), unicode.IsNumber(r):
			run++
		case r == ',' || r == '.':
			// Group separators do not create another word or number.
		case unicode.IsLetter(r):
			flush()
			out++
		default:
			flush()
		}
	}
	flush()
	return out
}

func sourceReadingFrames(e videoingest.SourceEvidenceScene, captions []videoingest.DisplayCaption, start, end int64) (base, competition int64, err error) {
	fields, err := sourceReadingFields(e)
	if err != nil {
		return 0, 0, err
	}
	base, competition = sourceFieldReadingFrames(fields, captions, start, end)
	if e.Job == videoingest.EvidenceCompare {
		base += 6
	}
	return base, competition, nil
}

func sourceFieldReadingFrames(fields []string, captions []videoingest.DisplayCaption, start, end int64) (base, competition int64) {
	var units int64
	for _, field := range fields {
		units += readingUnits(field)
	}
	base = 18 + 2*units
	for _, c := range captions {
		overlap := min(c.EndFrame, end) - max(c.StartFrame, start)
		if overlap <= 0 {
			continue
		}
		words := c.Text
		for _, field := range fields {
			words = strings.ReplaceAll(words, field, "")
		}
		// A single changing subtitle competes with reading the chart.
		// Cap its contribution and prorate very short intersections.
		competition += min(int64(8), min((readingUnits(words)+1)/2, (overlap+3)/4))
	}
	return base, min(competition, int64(14))
}

func validateSourceReading(m audienceMoment, e videoingest.SourceEvidenceScene, captions []videoingest.DisplayCaption) error {
	q := m.ProjectProof
	if q == nil || q.Window == nil || q.Window.Ready == nil || q.Window.Until == nil {
		return errors.New("source reading requires a declared stable window")
	}
	a, b := *q.Window.Ready, *q.Window.Until
	base, captionsCost, err := sourceReadingFrames(e, captions, a, b)
	if err != nil {
		return err
	}
	if b-a < base+captionsCost {
		return fmt.Errorf("locked %s needs %d stable frames (source fields %d + visible captions %d); got %d at [%d,%d), after entry and before exit; simplify verified content or allocate more same-topic time without moving the claim", e.Job, base+captionsCost, base, captionsCost, b-a, a, b)
	}
	return nil
}
