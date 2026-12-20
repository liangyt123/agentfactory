package videoingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/fineassets"
)

const (
	nativeRouteGate               = "agentfactory.native-route-pixels/v1"
	nativeRoutePhase              = "after-narration-before-release"
	NativeRoutePixelFactsFilename = "native-route-pixel-facts.json"
)

// NativeRoutePixelReport is an inspectable record, never an authority that
// can be deserialized and supplied to the editorial gate.
type NativeRoutePixelReport struct {
	Gate         string                   `json:"gate"`
	Phase        string                   `json:"phase"`
	SourceSHA256 string                   `json:"source_sha256"`
	PlanSHA256   string                   `json:"editing_plan_sha256"`
	MediaSHA256  string                   `json:"media_sha256"`
	Status       string                   `json:"status"`
	Defect       *NativeRoutePixelDefect  `json:"defect,omitempty"`
	Observations []fineassets.Observation `json:"observations,omitempty"`
}

// IsVisualRejection never classifies technical errors, unrecognized gates
// or a report without a decoded, frame-local finding as Skill feedback.
func (r NativeRoutePixelReport) IsVisualRejection() bool {
	if r.Gate != nativeRouteGate || r.Phase != nativeRoutePhase || r.Status != "visual_rejection" ||
		r.Defect == nil || r.Defect.Frame < 0 || r.Defect.Detail == "" ||
		len(r.SourceSHA256) != 64 || len(r.PlanSHA256) != 64 || len(r.MediaSHA256) != 64 {
		return false
	}
	switch r.Defect.Code {
	case "motion_route_exit", "motion_route_readability", "motion_route_timing", "motion_route_early", "motion_route_question_priority":
		return true
	}
	return false
}

type NativeRoutePixelDefect struct {
	Code   string `json:"code"`
	Frame  int64  `json:"frame"`
	Detail string `json:"detail"`
}

type nativeRouteVisualError struct{ defect NativeRoutePixelDefect }

func (e *nativeRouteVisualError) Error() string { return e.defect.Detail }

func routeVisualRejection(code string, frame int64, detail string) error {
	return &nativeRouteVisualError{NativeRoutePixelDefect{Code: code, Frame: frame, Detail: detail}}
}

// NativeRoutePixelFacts are minted only by observing the actual, exact
// renderer bytes. This process-local witness cannot be supplied as JSON.
type NativeRoutePixelFacts struct{ report NativeRoutePixelReport }

func (f *NativeRoutePixelFacts) Report() NativeRoutePixelReport {
	r := f.report
	if r.Defect != nil {
		d := *r.Defect
		r.Defect = &d
	}
	r.Observations = append([]fineassets.Observation(nil), r.Observations...)
	return r
}

func nativeRoutePlanSHA(p EditingPlan) (string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return fineassets.Digest(raw), nil
}

func hasNativeRoute(p EditingPlan) bool {
	for _, r := range p.PrivateImageRanges {
		if r.NativeRoute != nil {
			return true
		}
	}
	return false
}

type nativeRouteMeasurement struct {
	expectedMedia string
	facts         *NativeRoutePixelFacts
}

func (m *nativeRouteMeasurement) measure(ctx context.Context, ffmpeg, output, video string, p EditingPlan) ([]fineassets.Observation, error) {
	if m == nil || !hasNativeRoute(p) {
		return VerifyNativeRoutePixels(ctx, ffmpeg, video, p)
	}
	media, _, err := hashSource(video, defaultMaxSource)
	if err != nil || media != m.expectedMedia {
		return nil, errors.New("native route proof media differs from the inspected render")
	}
	plan, err := nativeRoutePlanSHA(p)
	if err != nil {
		return nil, err
	}
	obs, measureErr := VerifyNativeRoutePixels(ctx, ffmpeg, video, p)
	after, _, err := hashSource(video, defaultMaxSource)
	if err != nil || after != media {
		return nil, errors.New("native route proof media changed during measurement")
	}
	report := NativeRoutePixelReport{Gate: nativeRouteGate, Phase: nativeRoutePhase, SourceSHA256: p.SourceSHA256, PlanSHA256: plan, MediaSHA256: media, Status: "passed", Observations: obs}
	if measureErr != nil {
		var visual *nativeRouteVisualError
		if !errors.As(measureErr, &visual) {
			return nil, measureErr
		}
		defect := visual.defect
		report.Status, report.Defect = "visual_rejection", &defect
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	if err = os.WriteFile(filepath.Join(output, NativeRoutePixelFactsFilename), append(raw, '\n'), 0600); err != nil {
		return nil, fmt.Errorf("preserve native route pixel evidence: %w", err)
	}
	m.facts = &NativeRoutePixelFacts{report: report}
	return obs, measureErr
}

// CheckNativeRoutePixels shares one trusted observation with the editorial
// hook. A fresh independent check without that live observation still measures
// every required frame. A supplied mismatched witness is never a bypass.
func CheckNativeRoutePixels(ctx context.Context, ffmpeg, path string, p EditingPlan, facts *NativeRoutePixelFacts) ([]fineassets.Observation, error) {
	if facts == nil {
		return VerifyNativeRoutePixels(ctx, ffmpeg, path, p)
	}
	r := facts.report
	plan, err := nativeRoutePlanSHA(p)
	if err != nil {
		return nil, err
	}
	media, _, err := hashSource(path, defaultMaxSource)
	if err != nil {
		return nil, err
	}
	if !hasNativeRoute(p) || r.Gate != nativeRouteGate || r.Phase != nativeRoutePhase || r.SourceSHA256 != p.SourceSHA256 ||
		r.PlanSHA256 != plan || r.MediaSHA256 != media || r.Status != "passed" || r.Defect != nil || len(r.Observations) == 0 {
		return nil, errors.New("native route pixel facts do not belong to this verified plan, media, or gate phase")
	}
	return append([]fineassets.Observation(nil), r.Observations...), nil
}
