package templaterules

import "strings"

// DirectorHints is the JSON-shaped policy provided to a production director:
// only transferable timing, structure and editorial dimensions. Evidence refs,
// source snippets, private reference timecodes and target geometry are excluded.
func DirectorHints(r Rule) map[string]any {
	out := map[string]any{"policy": r.Policy, "median_shot_frames": r.MedianShotFrames, "mechanisms": r.Mechanisms}
	if r.Cadence != nil {
		out["sustained_cadence"] = r.Cadence
	}
	if len(r.Details) > 0 {
		type hint struct {
			Attribute string `json:"attribute"`
			Value     string `json:"value"`
		}
		hints := make([]hint, 0, len(r.Details))
		for _, d := range r.Details {
			hints = append(hints, hint{d.Attribute, d.Value})
		}
		out["reviewed_structural_details"] = hints
	}
	if len(r.QualityChecks) > 0 {
		out["quality_checks"] = append([]string(nil), r.QualityChecks...)
	}
	if len(r.Unknown) > 0 {
		out["unknown_details"] = r.Unknown
	}
	return out
}

func DirectorStyle(r Rule) map[string]any {
	if r.Style == nil {
		return nil
	}
	s := map[string]any{}
	if c := r.Style.SceneColors; c != nil {
		colors := map[string]any{"unknown_policy": "preserve source light and material; do not invent a replacement accent"}
		for _, k := range []string{RevealAccent, EvidenceMain} {
			if p := r.Style.PaletteFor(k); p != nil {
				colors[k] = map[string]string{"background": p.Background, "accent": p.Accent}
			}
		}
		if c.Environment != "" {
			colors[PresenterEnvironment] = "observation only; no recoloring"
		}
		if c.Secondary != "" {
			colors[EvidenceSecondary] = "observation only; distinct from the main value"
		}
		s["scene_color_roles"] = colors
	}
	if p := r.Style.Palette; p != nil {
		c := p.Fallback()
		s["semantic_palette"] = map[string]string{"background": c.Background, "primary": c.Primary, "body": c.Body, "accent": c.Accent}
	}
	if a := r.Style.Asset; a != nil {
		s["asset_role"] = a.Role
		s["target_trigger"] = a.Trigger
		s["missing_asset"] = a.Missing
	}
	if c := r.Style.Continuity; c != nil {
		s["continuity"] = strings.ReplaceAll(c.Role, "-", " ")
		s["target_handoff_frames"] = c.Frames
		s["handoff_mode"] = c.Mode
		s["handoff_provenance"] = c.Origin
	}
	return s
}
