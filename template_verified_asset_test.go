package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestVerifiedAssetChoiceOnlyBindsIdentityAndClock(t *testing.T) {
	sha, rule := strings.Repeat("a", 64), strings.Repeat("b", 64)
	v := observedAssetChoice{Schema: "agentfactory.observed-asset-choice/v1", SourceSHA: sha, RuleSHA: rule,
		AssetID: "proof_7", TargetCue: 0, RetainLayerID: "speaker", IncomingLayerID: "source-a", Release: "incoming_layer_entry"}
	if err := validateObservedAssetChoice(v, sha, rule, 1); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []func(*observedAssetChoice){
		func(v *observedAssetChoice) { v.TargetCue = 1 },
		func(v *observedAssetChoice) { v.SourceSHA = rule },
		func(v *observedAssetChoice) { v.RuleSHA = sha },
		func(v *observedAssetChoice) { v.AssetID = "../proof" },
		func(v *observedAssetChoice) { v.IncomingLayerID = v.RetainLayerID },
		func(v *observedAssetChoice) { v.Release = "absolute_seconds" },
	} {
		w := v
		bad(&w)
		if err := validateObservedAssetChoice(w, sha, rule, 1); err == nil {
			t.Fatal("accepted invalid binding")
		}
	}
}

func TestObservedVerifiedAssetFollowsExactCASReference(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := artifact.NewFilesystem(root, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	// A minimal primary-source witness fixture, explicitly not the real TIC page.
	m := append([]byte("Major Foreign Holders of Treasury Securities. Holdings at end of time period. Billions of dollars."), bytes.Repeat([]byte(" "), 1024)...)
	ref, err := s.Put(ctx, bytes.NewReader(m), "text/html")
	if err != nil {
		t.Fatal(err)
	}
	spec, _ := observedWindowSpecFor("foreign_holders")
	c := &templaterules.ObservedVerifiedAsset{ID: "any-reviewed-id", SourceSHA256: strings.Repeat("a", 64), Kind: spec.kind, URL: spec.url,
		Document: templaterules.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType}}
	if got, err := verifyObservedAsset(ctx, s, c, strings.Repeat("b", 64)); err != nil || !bytes.Equal(got, m) {
		t.Fatalf("%v", err)
	}
	if _, err := verifyObservedAsset(ctx, s, c, c.SourceSHA256); err == nil {
		t.Fatal("accepted reference as target")
	}
	file := filepath.Join(root, ref.SHA256)
	if err := os.WriteFile(file, bytes.Repeat([]byte("x"), len(m)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyObservedAsset(ctx, s, c, strings.Repeat("b", 64)); err == nil {
		t.Fatal("accepted changed bytes")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyObservedAsset(ctx, s, c, strings.Repeat("b", 64)); err == nil {
		t.Fatal("accepted missing bytes")
	}
}
