package videoingest

import (
	_ "embed"
	"encoding/json"
	"strings"
	"unicode"
)

//go:embed clean_overlay.yaml
var overlayPolicy string

// OverlayPolicyJSON supplies the same authored-copy rules to the embedded renderer.
func OverlayPolicyJSON() string { return overlayPolicy }

var blockedOverlays = func() []string {
	var policy struct{ Blocked []string }
	if err := json.Unmarshal([]byte(overlayPolicy), &policy); err != nil || len(policy.Blocked) == 0 {
		panic("invalid embedded overlay policy")
	}
	return policy.Blocked
}()

// Caption tracks and attribution records never pass through this check.
func draftOverlay(text string) bool {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, text)
	for _, phrase := range blockedOverlays {
		if strings.Contains(clean, phrase) {
			return true
		}
	}
	return false
}
