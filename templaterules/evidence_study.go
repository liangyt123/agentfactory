package templaterules

import "errors"

// EvidenceStudy is a measured display mechanism, not a claim or font choice.
type EvidenceStudy struct {
	Witness Ref    `json:"witness"`
	Surface string `json:"surface"`
}

func (v *EvidenceStudy) Validate() error {
	if v == nil {
		return nil
	}
	if v.Surface != "scene-wide-evidence" || !shaFormat.MatchString(v.Witness.SHA256) ||
		v.Witness.MediaType != "application/json" || v.Witness.Size < 1 || v.Witness.Size > 4096 {
		return errors.New("invalid evidence-scene layout witness")
	}
	return nil
}
