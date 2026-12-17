package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestChapterDocumentDerivativesAreBoundToOneApprovedState(t *testing.T) {
	dir := t.TempDir()
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	p := videoingest.EditingPlan{Assets: []fineassets.Placement{{ID: "approved-a", SHA: a}, {ID: "approved-b", SHA: b}}}
	ws := []privateCarryWindow{{Asset: 1, AssetSHA: a}, {Asset: 2, AssetSHA: b}}
	var items []chapterDocumentInput
	for i, id := range []string{"approved-a", "approved-b"} {
		im := image.NewRGBA(image.Rect(0, 0, 600, 600))
		im.SetRGBA(20, 20, color.RGBA{R: 255, G: uint8(i * 120), B: 32, A: 255})
		var out bytes.Buffer
		if err := jpeg.Encode(&out, im, nil); err != nil {
			t.Fatal(err)
		}
		name := id + ".jpg"
		if err := os.WriteFile(filepath.Join(dir, name), out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		items = append(items, chapterDocumentInput{chapterDocumentBinding{AssetID: id, SourceSHA: p.Assets[i].SHA, DocumentSHA: digest(out.Bytes())}, name})
	}
	path := filepath.Join(dir, "manifest.json")
	save := func() {
		d, err := json.Marshal(map[string]any{"schema": "agentfactory.chapter-document-assets/v1", "assets": items})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, d, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save()
	got, err := readChapterDocumentVariants(path, p, ws)
	if err != nil || len(got) != 2 || got[2].Binding.SourceSHA != b {
		t.Fatalf("invalid mapping %v %v", got, err)
	}
	items[1].SourceSHA = a
	save()
	if _, err := readChapterDocumentVariants(path, p, ws); err == nil {
		t.Fatal("variant accepted for another approved image")
	}
	items[1].SourceSHA = b
	items[1].DocumentSHA = strings.Repeat("d", 64)
	save()
	if _, err := readChapterDocumentVariants(path, p, ws); err == nil {
		t.Fatal("wrong derivative digest accepted")
	}
}
