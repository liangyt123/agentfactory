package templaterules

import "fmt"

const ExcludeThenReveal = "exclude_then_reveal"
const PresenterOnlyRhetorical = "presenter_only_no_competing_visual"
const EditorialRecoveryV1 = "source_bound_editorial_recovery_v1"

type RhetoricalWindow struct {
	First int64 `json:"first_frame"`
	End   int64 `json:"end_frame_exclusive"`
}

type RhetoricalWitness struct {
	State   string             `json:"state"`
	Windows []RhetoricalWindow `json:"reference_windows,omitempty"`
	Reason  string             `json:"reason,omitempty"`
}

// RhetoricalPresentation records observed behavior, not the original project
// settings. Reference windows are never copied onto the target audio timeline.
type RhetoricalPresentation struct {
	Kind                string             `json:"kind"`
	Evidence            Ref                `json:"evidence"`
	Trigger             RhetoricalWitness  `json:"sentence_trigger"`
	Camera              RhetoricalWitness  `json:"push_and_return"`
	Label               RhetoricalWitness  `json:"emphasis_layers"`
	Dwell               RhetoricalWitness  `json:"readable_dwell"`
	Exit                RhetoricalWitness  `json:"exit"`
	Color               RhetoricalWitness  `json:"scoped_color"`
	Source              RhetoricalWitness  `json:"source_preservation"`
	Parallel            RhetoricalWitness  `json:"ordinary_parallel"`
	Recovery            string             `json:"editorial_recovery,omitempty"`
	Composition         *RhetoricalWitness `json:"presenter_only_composition,omitempty"`
	PushFrames          int                `json:"push_frames,omitempty"`
	ScalePercent        int                `json:"scale_percent,omitempty"`
	EnterFrames         int                `json:"emphasis_enter_frames,omitempty"`
	ReferenceHoldFrames int64              `json:"reference_readable_frames,omitempty"`
}

func (r *RhetoricalPresentation) Validate() error {
	if r == nil {
		return nil
	}
	if r.Kind != ExcludeThenReveal || !shaFormat.MatchString(r.Evidence.SHA256) || r.Evidence.MediaType != "application/json" || r.Evidence.Size < 1 || r.Evidence.Size > 128<<10 {
		return fmt.Errorf("invalid rhetorical evidence identity")
	}
	if r.Recovery != "" && (r.Recovery != EditorialRecoveryV1 || !r.Executable() || !r.PresenterOnly()) {
		return fmt.Errorf("recovered composition requires a separately witnessed presenter-only mechanism")
	}
	checks := []RhetoricalWitness{r.Trigger, r.Camera, r.Label, r.Dwell, r.Exit, r.Color, r.Source, r.Parallel}
	if r.Composition != nil {
		checks = append(checks, *r.Composition)
	}
	for _, w := range checks {
		switch w.State {
		case "learned":
			if len(w.Windows) < 1 || len(w.Windows) > 6 {
				return fmt.Errorf("rhetorical learning needs bounded source frame evidence")
			}
		case "unknown", "not_applicable":
			if w.Reason == "" || len(w.Reason) > 280 || len(w.Windows) > 6 {
				return fmt.Errorf("rhetorical gap needs a bounded reason")
			}
		default:
			return fmt.Errorf("missing or unknown rhetorical check state")
		}
		previous := int64(-1)
		for _, v := range w.Windows {
			if v.First < 0 || v.First < previous || v.End <= v.First || v.End > 864000 || v.End-v.First > 1800 {
				return fmt.Errorf("invalid rhetorical reference frame window")
			}
			previous = v.End
		}
	}
	if r.PresenterOnly() {
		if !r.Executable() || r.Composition.Reason != PresenterOnlyRhetorical || len(r.Composition.Windows) != len(r.Trigger.Windows) {
			return fmt.Errorf("presenter-only composition must be witnessed for every phase of the complete rhetorical behavior")
		}
		for i, phase := range r.Trigger.Windows {
			if r.Composition.Windows[i] != phase {
				return fmt.Errorf("presenter-only witness does not cover the same source phase")
			}
		}
	}
	if r.Parallel.State != "not_applicable" {
		return fmt.Errorf("ordinary parallel comparison is not exclusion and replacement")
	}
	if r.Camera.State == "learned" {
		if r.PushFrames < 2 || r.PushFrames > 24 || r.ScalePercent < 106 || r.ScalePercent > 145 {
			return fmt.Errorf("invalid witnessed camera motion")
		}
	} else if r.PushFrames != 0 || r.ScalePercent != 0 {
		return fmt.Errorf("unknown camera has executable values")
	}
	if r.Label.State == "learned" {
		if r.EnterFrames < 2 || r.EnterFrames > 30 {
			return fmt.Errorf("invalid witnessed label entrance")
		}
	} else if r.EnterFrames != 0 {
		return fmt.Errorf("unknown label has executable values")
	}
	if r.Dwell.State == "learned" {
		if r.ReferenceHoldFrames < 12 || r.ReferenceHoldFrames > 600 {
			return fmt.Errorf("invalid measured stable dwell")
		}
	} else if r.ReferenceHoldFrames != 0 {
		return fmt.Errorf("unknown dwell has executable values")
	}
	return nil
}

func (r *RhetoricalPresentation) Executable() bool {
	return r != nil && r.Trigger.State == "learned" && r.Camera.State == "learned" && r.Label.State == "learned" &&
		r.Dwell.State == "learned" && r.Exit.State == "learned" && r.Color.State == "learned" && r.Source.State == "learned"
}

func (r *RhetoricalPresentation) PresenterOnly() bool {
	return r != nil && r.Composition != nil && r.Composition.State == "learned"
}
