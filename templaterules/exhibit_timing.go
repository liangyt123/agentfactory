package templaterules

import "errors"

// ExhibitTiming holds only durations derived from reviewed original frames.
type ExhibitTiming struct {
	Evidence Ref   `json:"evidence"`
	Dwell    int64 `json:"exhibit_first_frames_30fps"`
	Enter    int64 `json:"masked_entry_frames_30fps"`
	Stable   int64 `json:"stable_frames_30fps"`
	Dissolve int64 `json:"related_material_to_host_dissolve_frames_30fps,omitempty"`
}

func (x *ExhibitTiming) validate() error {
	if x == nil {
		return nil
	}
	if !shaFormat.MatchString(x.Evidence.SHA256) || x.Evidence.Size < 1 || x.Evidence.Size > 32<<10 || x.Evidence.MediaType != "application/json" || x.Dwell < 1 || x.Dwell > 300 || x.Enter < 1 || x.Enter > 30 || x.Stable < 12 || x.Stable > 900 || x.Dissolve < 0 || x.Dissolve > 30 {
		return errors.New("invalid measured exhibit timing")
	}
	return nil
}
