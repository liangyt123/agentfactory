package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestVerifyChapterReferenceLayout(t *testing.T) {
	sh := strings.Repeat("a", 64)
	e, p := videoingest.PrivateChapterHeroBoxes()
	ebox, pbox := relativeChapterBoxOf(e), relativeChapterBoxOf(p)
	ok := chapterLayoutRequirement{chapterReferenceLayoutSchema, strings.Repeat("b", 64), sh, ebox, "visible", &pbox}
	if err := verifyChapterLayoutWithDocuments(ok, sh, false); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		change func(*chapterLayoutRequirement)
		err    string
	}{
		{"show is not hidden", func(v *chapterLayoutRequirement) { v.Presenter = nil; v.PresenterVisibility = "hidden" }, "reference hides presenter"},
		{"small card is not full sized guide", func(v *chapterLayoutRequirement) { v.Exhibit = relativeChapterBox{80, 190, 833, 473} }, "rectangle differs"},
		{"same scale at opposite position is different", func(v *chapterLayoutRequirement) { v.Exhibit.Y += 100 }, "rectangle differs"},
		{"missing visibility", func(v *chapterLayoutRequirement) { v.PresenterVisibility = ""; v.Presenter = nil }, "explicit presenter visibility"},
		{"stale rule", func(v *chapterLayoutRequirement) { v.RuleSHA = strings.Repeat("c", 64) }, "identities"},
		{"invalid canvas", func(v *chapterLayoutRequirement) { v.Exhibit.W = 1001 }, "bounded geometry"},
	} {
		t.Run(test.name, func(t *testing.T) {
			v := ok
			test.change(&v)
			if err := verifyChapterLayoutWithDocuments(v, sh, false); err == nil || !strings.Contains(err.Error(), test.err) {
				t.Fatalf("got %v, want %q", err, test.err)
			}
		})
	}
}

func TestPresenterFreeChapterNeedsExactShapeAndReplacement(t *testing.T) {
	const schema = chapterReferenceLayoutSchema
	sha := strings.Repeat("a", 64)
	v := chapterLayoutRequirement{Schema: schema, ReferenceSHA: sha, RuleSHA: sha, Exhibit: relativeChapterBoxOf(videoingest.PrivateChapterDocumentBox()), PresenterVisibility: "hidden"}
	if err := verifyChapterLayoutWithDocuments(v, sha, false); err == nil {
		t.Fatal("unsupported layout silently substituted")
	}
	if err := verifyChapterLayoutWithDocuments(v, sha, true); err != nil {
		t.Fatal(err)
	}
	v.Exhibit.Y -= 80
	if err := verifyChapterLayoutWithDocuments(v, sha, true); err == nil {
		t.Fatal("approved assets bypassed composition check")
	}
}
