package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func gameGenerationFixture(t *testing.T) gameGenerationOutput {
	t.Helper()
	project := validGameProjectFixture()
	files := []gameGenerationFile{
		{Path: "index.html", Encoding: "utf8", Content: "<html><body>Prototype</body></html>"},
		{Path: "game.js", Encoding: "utf8", Content: "console.log('prototype')"},
		{Path: "style.css", Encoding: "utf8", Content: "body{margin:0}"},
	}
	for i := range project.Assets {
		asset := &project.Assets[i]
		asset.SHA256 = ""
		img := image.NewRGBA(image.Rect(0, 0, asset.Width, asset.Height))
		img.Set(0, 0, color.White)
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		files = append(files, gameGenerationFile{Path: asset.Path, Encoding: "base64", Content: base64.StdEncoding.EncodeToString(b.Bytes())})
	}
	raw, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	return gameGenerationOutput{ProjectJSON: string(raw), Files: files}
}

func TestGameGenerationComputesAssetDigests(t *testing.T) {
	out := gameGenerationFixture(t)
	project, files, err := validateGameGeneration(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, asset := range project.Assets {
		if asset.SHA256 != digest(files[asset.Path]) {
			t.Fatal("asset digest was not derived from bytes")
		}
	}
}

func TestGameGenerationRejectsUnsafeOrMissingFiles(t *testing.T) {
	for name, mutate := range map[string]func(*gameGenerationOutput){
		"traversal":      func(out *gameGenerationOutput) { out.Files[0].Path = "../index.html" },
		"duplicate":      func(out *gameGenerationOutput) { out.Files = append(out.Files, out.Files[0]) },
		"missing source": func(out *gameGenerationOutput) { out.Files = out.Files[1:] },
		"missing asset":  func(out *gameGenerationOutput) { out.Files = out.Files[:len(out.Files)-1] },
		"invalid PNG":    func(out *gameGenerationOutput) { out.Files[3].Content = "YQ==" },
		"unknown file": func(out *gameGenerationOutput) {
			out.Files = append(out.Files, gameGenerationFile{Path: "run.sh", Encoding: "utf8", Content: "echo test"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			out := gameGenerationFixture(t)
			mutate(&out)
			if _, _, err := validateGameGeneration(out); err == nil {
				t.Fatal("invalid generated bundle accepted")
			}
		})
	}
}

func TestGameGenerationRejectsFalseAssetHash(t *testing.T) {
	out := gameGenerationFixture(t)
	var project GameProject
	if err := json.Unmarshal([]byte(out.ProjectJSON), &project); err != nil {
		t.Fatal(err)
	}
	project.Assets[0].SHA256 = "fake"
	raw, err := json.Marshal(project)
	if err != nil {
		t.Fatal(err)
	}
	out.ProjectJSON = string(raw)
	if _, _, err := validateGameGeneration(out); err == nil {
		t.Fatal("false asset digest accepted")
	}
}
