package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const openingVettedStyleSchema = "agentfactory.approved-native-opening-style/v1"

type openingStyleWitness struct {
	Frame int    `json:"frame"`
	SHA   string `json:"sha256"`
}
type openingNativeStyleApproval struct {
	Schema          string                             `json:"schema"`
	ReferenceSHA    string                             `json:"reference_sha256"`
	Before          openingStyleWitness                `json:"same_asset_before"`
	Foreground      openingStyleWitness                `json:"same_asset_with_foreground"`
	ForegroundStyle videoingest.OpeningForegroundStyle `json:"explicit_editorial_projection"`
}

func bindNativeOpeningStyle(ctx context.Context, store artifact.Store, approved openingNativeApproval, reference, db, selector string, id videoingest.Source) (*videoingest.OpeningForegroundStyle, error) {
	if approved.Style == nil {
		if reference != "" {
			return nil, errors.New("style reference supplied without explicit approved projection")
		}
		return nil, nil
	}
	s := approved.Style
	if s.Schema != openingVettedStyleSchema || reference == "" || s.Before.Frame < 0 || s.Foreground.Frame <= s.Before.Frame ||
		s.Foreground.Frame >= 750 || s.Foreground.Frame-s.Before.Frame > 150 || s.Before.SHA == s.Foreground.SHA {
		return nil, errors.New("invalid exact opening style witness")
	}
	_, version, err := resolveTemplateRuleProduction(ctx, store, db, selector)
	if err != nil || version.Selection.Digest != approved.RuleSHA || version.Selection.TemplateSHA256 != s.ReferenceSHA {
		return nil, errors.New("opening style witness does not match the selected reference rule")
	}
	src, err := videoingest.RoughCutSource(ctx, reference, videoingest.FFmpegToolchain{})
	if err != nil || src.SHA256 != s.ReferenceSHA {
		return nil, errors.New("opening style reference changed")
	}
	for _, proof := range []openingStyleWitness{s.Before, s.Foreground} {
		raw, e := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-i", reference,
			"-vf", fmt.Sprintf("select=eq(n\\,%d),scale=360:640", proof.Frame), "-frames:v", "1", "-threads", "1", "-c:v", "png", "-f", "image2pipe", "pipe:1").Output()
		if e != nil || len(raw) == 0 || len(raw) > 4<<20 || digest(raw) != proof.SHA {
			return nil, errors.New("opening style still differs from verified reference witness")
		}
	}
	out := s.ForegroundStyle
	out.SourceWidth, out.SourceHeight = id.Width, id.Height
	return &out, nil
}
