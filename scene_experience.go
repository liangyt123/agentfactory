package main

import (
	_ "embed"
	"encoding/json"
)

// Shared with the original Resource2Skill adapter. Observations and failures
// remain reference-only until a real independent skill evaluation admits them.
//
//go:embed tools/research/video_experience.json
var sceneExperienceJSON []byte

func sceneExperience() []map[string]string {
	var out []map[string]string
	if err := json.Unmarshal(sceneExperienceJSON, &out); err != nil || len(out) == 0 {
		panic("invalid embedded production experience")
	}
	return out
}
