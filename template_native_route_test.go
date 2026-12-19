package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestSceneBaseDigestUsesNativeRouteApprovalNotItsRebuiltMotionBytes(t *testing.T) {
	ref := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 1680, MediaType: "application/yaml"}
	r := hfPlanRecord{NativeRoute: &ref}
	base, err := sceneBaseDigest(r)
	if err != nil {
		t.Fatal(err)
	}
	r.Plan.NativeRouteMotionMP4 = "locally derived at authoritative replay"
	replayed, err := sceneBaseDigest(r)
	if err != nil || base != replayed {
		t.Fatalf("rebuilt motion created a second storyboard base: %q vs %q, %v", base, replayed, err)
	}
	ref.SHA256 = strings.Repeat("b", 64)
	changed, err := sceneBaseDigest(r)
	if err != nil || changed == base {
		t.Fatalf("changed approved route escaped the base pin: %q, %v", changed, err)
	}
}
