package main

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
)

type chapterDocumentBinding struct {
	AssetID     string `json:"asset_id"`
	SourceSHA   string `json:"source_sha256"`
	DocumentSHA string `json:"document_sha256"`
}

type chapterDocumentInput struct {
	chapterDocumentBinding
	File string `json:"file"`
}

type chapterDocumentVariant struct {
	Binding chapterDocumentBinding
	Doc     videoingest.PrivateChapterDocument
}

func readChapterDocumentVariants(path string, p videoingest.EditingPlan, windows []privateCarryWindow) (map[int]chapterDocumentVariant, error) {
	var input struct {
		Schema string                 `json:"schema"`
		Assets []chapterDocumentInput `json:"assets"`
	}
	if err := readNarrativeFile(path, 16<<10, &input); err != nil {
		return nil, err
	}
	if input.Schema != "agentfactory.chapter-document-assets/v1" || len(input.Assets) < 2 || len(input.Assets) > 6 {
		return nil, errors.New("document manifest lacks bounded layout derivatives")
	}
	eligible := map[string]int{}
	for _, w := range windows {
		if w.Asset < 1 || w.Asset > len(p.Assets) {
			return nil, errors.New("document manifest requires an approved image family")
		}
		a := p.Assets[w.Asset-1]
		if a.SHA != w.AssetSHA {
			return nil, errors.New("document manifest original differs from pinned carry state")
		}
		eligible[a.ID] = w.Asset
	}
	out, seen := map[int]chapterDocumentVariant{}, map[string]bool{}
	for _, d := range input.Assets {
		idx, ok := eligible[d.AssetID]
		if !ok || d.SourceSHA != p.Assets[idx-1].SHA || !validDecisionSHA256(d.DocumentSHA) ||
			seen[d.DocumentSHA] || out[idx].Doc.SHA256 != "" || d.File == "" || filepath.Base(d.File) != d.File || filepath.Ext(d.File) != ".jpg" {
			return nil, errors.New("invalid chapter document provenance or duplicate derivative")
		}
		file := filepath.Join(filepath.Dir(path), d.File)
		st, err := os.Lstat(file)
		if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > 256<<10 {
			return nil, errors.New("chapter document must be a bounded regular JPEG next to its manifest")
		}
		raw, err := os.ReadFile(file)
		if err != nil || int64(len(raw)) != st.Size() || digest(raw) != d.DocumentSHA {
			return nil, fmt.Errorf("document bytes do not match the exact pin for %s", d.AssetID)
		}
		info, err := jpeg.DecodeConfig(bytes.NewReader(raw))
		if err != nil || info.Width != 600 || info.Height != 600 {
			return nil, errors.New("chapter derivative must be purpose-built for the 600×600 exhibit; no stretching")
		}
		if _, err = jpeg.Decode(bytes.NewReader(raw)); err != nil {
			return nil, err
		}
		seen[d.DocumentSHA] = true
		out[idx] = chapterDocumentVariant{d.chapterDocumentBinding, videoingest.PrivateChapterDocument{SHA256: d.DocumentSHA, JPEG: raw}}
	}
	return out, nil
}
