package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type decisionMedia struct {
	Bytes []byte
	Type  string
	Role  string
}

type decisionAttachment struct {
	Name   string `json:"name"`
	Type   string `json:"media_type"`
	Role   string `json:"role"`
	SHA256 string `json:"sha256"`
}

func stageDecisionMedia(dir string, media []decisionMedia) ([]decisionAttachment, error) {
	if len(media) > 32 {
		return nil, errors.New("decision attachment count exceeds budget")
	}
	var out []decisionAttachment
	total := 0
	for i, m := range media {
		total += len(m.Bytes)
		if len(m.Bytes) == 0 || len(m.Bytes) > 4<<20 || total > 24<<20 || len(m.Role) == 0 || len(m.Role) > 160 {
			return nil, errors.New("decision attachment exceeds bounds")
		}
		var ext string
		switch m.Type {
		case "image/jpeg":
			ext = "jpg"
		case "audio/wav":
			ext = "wav"
		case "video/mp4":
			ext = "mp4"
		default:
			return nil, errors.New("unknown decision attachment type")
		}
		name := fmt.Sprintf("evidence-%02d.%s", i+1, ext)
		if err := os.WriteFile(filepath.Join(dir, name), m.Bytes, 0600); err != nil {
			return nil, err
		}
		out = append(out, decisionAttachment{Name: name, Type: m.Type, Role: m.Role, SHA256: digest(m.Bytes)})
	}
	return out, nil
}

func checkDecisionMedia(dir string, attachments []decisionAttachment) error {
	for _, a := range attachments {
		path := filepath.Join(dir, a.Name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 4<<20 {
			return errors.New("decision attachment missing or invalid")
		}
		raw, err := os.ReadFile(path)
		if err != nil || digest(raw) != a.SHA256 {
			return errors.New("decision attachment changed")
		}
	}
	return nil
}
