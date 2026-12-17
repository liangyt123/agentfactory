package templaterules

import "errors"

const NarrativeOpening = "verified-opening/v1"
const NarrativeFusedOpening = "fused-opening/v2"

type NarrativeGroup struct {
	Policy     string          `json:"policy"`
	Evidence   Ref             `json:"private_evidence"`
	Steps      []NarrativeStep `json:"steps"`
	Unrecorded []string        `json:"unrecorded"`
}
type NarrativeStep struct {
	Role            string `json:"role"`
	Composition     string `json:"composition"`
	Optional        bool   `json:"optional"`
	PreserveSubject bool   `json:"preserve_subject,omitempty"`
}

func OpeningSteps() []NarrativeStep {
	return []NarrativeStep{
		{Role: "claim", Composition: "speaker"},
		{Role: "reported_claim", Composition: "subject_takeover", Optional: true},
		{Role: "reframe", Composition: "same_subject_dim_with_circular_speaker", Optional: true, PreserveSubject: true},
		{Role: "viewer_stakes", Composition: "full_speaker", Optional: true},
	}
}

// C1 verifies shared composition and visible presenter presence. It does
// not certify a mask geometry or luminance treatment for this transition.
func FusedOpeningSteps() []NarrativeStep {
	steps := OpeningSteps()
	steps[2].Composition = "same_subject_with_presenter"
	return steps
}
func (n *NarrativeGroup) validate() error {
	if n == nil {
		return nil
	}
	if (n.Policy != NarrativeOpening && n.Policy != NarrativeFusedOpening) || !shaFormat.MatchString(n.Evidence.SHA256) || n.Evidence.Size < 1 || n.Evidence.Size > 16<<10 || n.Evidence.MediaType != "application/json" {
		return errors.New("invalid narrative policy or private evidence")
	}
	valid := OpeningSteps()
	if n.Policy == NarrativeFusedOpening {
		valid = FusedOpeningSteps()
		if len(n.Steps) == 0 || n.Steps[0] != valid[0] || len(n.Steps) > len(valid) {
			return errors.New("fused opening must begin with verified claim")
		}
		at := 0
		wanted := []string{"subsequent_groups", "empirical_transition_timing"}
		reportMatched := false
		for _, s := range valid {
			if at < len(n.Steps) && n.Steps[at] == s {
				if s.Role == "reframe" && !reportMatched {
					return errors.New("fused reframe lacks verified report")
				}
				if s.Role == "reported_claim" {
					reportMatched = true
				}
				at++
			} else {
				wanted = append(wanted, s.Role)
			}
		}
		if at != len(n.Steps) || len(n.Unrecorded) != len(wanted) {
			return errors.New("invalid fused role order or missing unknown scope")
		}
		for i, u := range wanted {
			if u != n.Unrecorded[i] {
				return errors.New("unrecorded opening scope differs from verified roles")
			}
		}
		return nil
	}
	if len(n.Steps) != len(valid) || len(n.Unrecorded) != 2 || n.Unrecorded[0] != "subsequent_groups" || n.Unrecorded[1] != "empirical_transition_timing" {
		return errors.New("invalid opening sequence or unknown scope")
	}
	for i, s := range n.Steps {
		if s != valid[i] {
			return errors.New("unsupported narrative role or skip policy")
		}
	}
	return nil
}
