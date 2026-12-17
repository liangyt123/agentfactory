package main

import (
	"encoding/json"
	"testing"
)

func exampleHFProgram() hfProgram {
	return hfProgram{Background: "dark", Layers: []hfLayer{{Kind: "image", Asset: "upper", Tone: "teal", X: 24, Y: 310, W: 492, H: 260, Start: 0, End: 144, Enter: "none", Motion: "drift"}, {Kind: "card", Text: "Source cue", Tone: "paper", X: 24, Y: 590, W: 492, H: 100, Start: 71, End: 144, Enter: "rise", Motion: "none"}}}
}
func TestHFAuthorNoveltyAndBounds(t *testing.T) {
	p := exampleHFProgram()
	v := hfAuthorResponse{[]hfProposal{{"causal layout", p}}}
	cs, e := validateHFAuthor(v, 144, map[string]bool{})
	if e != nil || len(cs) != 1 || cs[0].HFProgram == nil {
		t.Fatalf("valid program rejected %v", e)
	}
	if _, e = validateHFAuthor(v, 144, map[string]bool{cs[0].ID: true}); e == nil {
		t.Fatal("repeat accepted")
	}
	v.Proposals = append(v.Proposals, hfProposal{"different hypothesis same program", p})
	if _, e = validateHFAuthor(v, 144, map[string]bool{}); e == nil {
		t.Fatal("duplicate accepted")
	}
	for _, tc := range []struct {
		name   string
		change func(*hfLayer)
	}{{"path", func(x *hfLayer) { x.Asset = "../../secret" }}, {"outside", func(x *hfLayer) { x.Y = 300 }}, {"late", func(x *hfLayer) { x.End = 145 }}, {"zero", func(x *hfLayer) { x.End = x.Start }}, {"animation", func(x *hfLayer) { x.Enter = "eval" }}, {"html", func(x *hfLayer) { x.Kind = "html" }}, {"nonimage-motion", func(x *hfLayer) { x.Kind = "card"; x.Asset = ""; x.Text = "text" }}} {
		t.Run(tc.name, func(t *testing.T) {
			p := exampleHFProgram()
			tc.change(&p.Layers[0])
			if validateHFProgram(p, 144) == nil {
				t.Fatal("invalid layer accepted")
			}
		})
	}
	var bad hfAuthorResponse
	if decodeDecision([]byte(`{"proposals":[{"hypothesis":"x","program":{"background":"dark","layers":[],"javascript":"fetch('secret')"}}]}`), &bad) == nil {
		t.Fatal("unknown field accepted")
	}
	b, _ := json.Marshal(v)
	if decodeDecision(b, &bad) != nil {
		t.Fatal("valid typed response failed decode")
	}
}
