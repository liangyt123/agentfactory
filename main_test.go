package main

import "testing"

func TestCoverage(t *testing.T) {
	inv, err := inventory(nil, nil, []byte("# Eight directions\nFive rows, eight frames per row.\n<img src=\"https://example.org/walk.png\">\n# Idle\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Objects) != 5 {
		t.Fatalf("got %d objects", len(inv.Objects))
	}
	c := Candidate{Claims: []Claim{{
		ID: "walk", Statement: "five rows", Origin: "source",
		Evidence: []Evidence{{inv.Objects[1].ID, "Five rows"}},
		PreservedDetails: []PreservedDetail{{
			Kind: "parameter", Text: "Five rows, eight frames per row.",
			Evidence: []Evidence{{inv.Objects[1].ID, "Five rows, eight frames per row."}},
		}},
	}}}
	for _, o := range inv.Objects {
		c.Coverage = append(c.Coverage, Disposition{o.ID, "unknown", "not inspected"})
	}
	c.Coverage[1].Status = "extracted"
	if err = check(inv, c); err != nil {
		t.Fatal(err)
	}
	c.Coverage = c.Coverage[:4]
	if check(inv, c) == nil {
		t.Fatal("missing idle accepted")
	}
	c.Coverage = append(c.Coverage, Disposition{inv.Objects[4].ID, "unknown", "pending"})
	c.Claims[0].Evidence[0].Quote = "eight rows"
	if check(inv, c) == nil {
		t.Fatal("fabricated quote accepted")
	}
	c.Claims[0].Evidence[0].Quote = "Five rows"
	c.Claims[0].Evidence[0].ObjectID = "invented"
	if check(inv, c) == nil {
		t.Fatal("invented evidence accepted")
	}
}
func TestTranscript(t *testing.T) {
	s := []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n")
	j := []byte(`{"segments":[{"start":1,"end":2,"text":"Hello","words":[{"start":1,"end":1.5,"text":"Hel"},{"start":1.5,"end":2,"text":"lo"}]}]}`)
	inv, e := inventory(s, j, nil)
	if e != nil || len(inv.Objects) != 1 {
		t.Fatalf("%v %+v", e, inv)
	}
	if len(inv.Objects[0].Words) != 2 || inv.Objects[0].Words[1].Start != 1.5 {
		t.Fatalf("word-level timestamps were dropped: %+v", inv.Objects[0].Words)
	}
	if _, e = inventory(s, []byte(`{"segments":[{"start":1,"end":2,"text":"Hello","words":[{"start":0.5,"end":1.5,"text":"bad"}]}]}`), nil); e == nil {
		t.Fatal("out-of-segment word timing accepted")
	}
	if _, e = inventory(s, []byte(`{"segments":[{"start":1,"end":3,"text":"Hello"}]}`), nil); e == nil {
		t.Fatal("timestamp mismatch accepted")
	}
}

func TestTuningSensitiveEvidenceCannotBeDroppedOrGeneralized(t *testing.T) {
	text := "调整碰撞锚点为 12 px；改为圆形碰撞体。"
	inv, err := inventory(nil, nil, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	object := inv.Objects[0]
	claim := Claim{
		ID: "collision-tuning", Statement: "The collision anchor is adjusted and a circular collider is used.",
		Origin: "source", Evidence: []Evidence{{ObjectID: object.ID, Quote: text}},
		PreservedDetails: []PreservedDetail{
			{Kind: "parameter", Text: "12 px", Evidence: []Evidence{{ObjectID: object.ID, Quote: text}}},
			{Kind: "condition", Text: "圆形碰撞体", Evidence: []Evidence{{ObjectID: object.ID, Quote: text}}},
		},
	}
	valid := Candidate{Claims: []Claim{claim}, Coverage: []Disposition{{ObjectID: object.ID, Status: "extracted"}}}
	if err := check(inv, valid); err != nil {
		t.Fatal("exact tuning details should pass:", err)
	}
	dropped := Candidate{Claims: []Claim{claim}, Coverage: []Disposition{{ObjectID: object.ID, Status: "irrelevant", Reason: "generic collision"}}}
	if err := check(inv, dropped); err == nil {
		t.Fatal("tuning-sensitive source was silently discarded")
	}
	withoutDetails := valid
	withoutDetails.Claims = []Claim{{ID: claim.ID, Statement: claim.Statement, Origin: claim.Origin, Evidence: claim.Evidence}}
	if err := check(inv, withoutDetails); err == nil {
		t.Fatal("tuning-sensitive source passed without preserved details")
	}
	altered := valid
	altered.Claims = []Claim{claim}
	altered.Claims[0].PreservedDetails = append([]PreservedDetail(nil), claim.PreservedDetails...)
	altered.Claims[0].PreservedDetails[0].Text = "10 px"
	if err := check(inv, altered); err == nil {
		t.Fatal("model-invented parameter value passed exact evidence validation")
	}
}

func TestPreservationSignalsCoverSourceSpecificGameTuning(t *testing.T) {
	for _, source := range []string{
		"八方位行走圖",
		"地圖太小，需要放大",
		"陰影太實，需要調整",
		"每格素材不能超出格子",
		"角色戰鬥姿勢",
		"去除煙霧光效並保留黑色描邊",
		"這個物件沒有碰撞",
	} {
		if !preservationSignal.MatchString(source) {
			t.Fatalf("source-specific tuning phrase was not protected: %q", source)
		}
	}
}
