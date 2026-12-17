package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type routeCaption struct {
	Start int    `json:"start"`
	Text  string `json:"text"`
}

type routeHFFile struct {
	Path string `json:"path"`
	SHA  string `json:"sha256"`
}
type routeHFProvider struct {
	Node    routeHFFile `json:"node"`
	Entry   routeHFFile `json:"entry"`
	GSAP    routeHFFile `json:"gsap"`
	Browser routeHFFile `json:"browser"`
}

func (h *routeHFProvider) validate() error {
	if h == nil {
		return nil
	}
	for _, f := range []routeHFFile{h.Node, h.Entry, h.GSAP, h.Browser} {
		if !filepath.IsAbs(f.Path) || !directorMonitorHash.MatchString(f.SHA) {
			return errors.New("invalid HyperFrames binding")
		}
		actual, e := jointFileHash(f.Path)
		if e != nil || actual != f.SHA {
			return errors.New("HyperFrames runtime digest mismatch")
		}
	}
	return nil
}

type routeProbeSpec struct {
	HyperFrames  *routeHFProvider `json:"hyperframes,omitempty"`
	Scene        string           `json:"scene"`
	Title        string           `json:"title"`
	UpperLabel   string           `json:"upper_label"`
	LowerLabel   string           `json:"lower_label"`
	Captions     []routeCaption   `json:"captions"`
	CaptionFile  string           `json:"caption_file"`
	CaptionSHA   string           `json:"caption_sha256"`
	Source       string           `json:"source"`
	SourceSHA    string           `json:"source_sha256"`
	Baseline     string           `json:"baseline"`
	BaselineSHA  string           `json:"baseline_sha256"`
	Asset        string           `json:"asset"`
	AssetSHA     string           `json:"asset_sha256"`
	Reference    string           `json:"reference"`
	ReferenceSHA string           `json:"reference_sha256"`
	Font         string           `json:"font"`
	Start        int              `json:"start"`
	End          int              `json:"end"`
	Switch       int              `json:"switch"`
}

func validateRouteProbeSpec(s routeProbeSpec) error {
	if e := s.HyperFrames.validate(); e != nil {
		return e
	}
	if (s.Scene != "compute_flash" && s.Scene != "wafer_expansion") || s.Title == "" || len([]rune(s.Title)) > 18 || s.UpperLabel == "" || len([]rune(s.UpperLabel)) > 12 || s.LowerLabel == "" || len([]rune(s.LowerLabel)) > 12 || len(s.Captions) < 1 || len(s.Captions) > 5 || s.Start < 0 || s.End-s.Start < 90 || s.End-s.Start > 150 || s.Switch <= s.Start || s.Switch >= s.End || !filepath.IsAbs(s.Font) {
		return errors.New("require a bounded 3–5 second source beat")
	}
	last := s.Start - 1
	for _, c := range s.Captions {
		if c.Start <= last || c.Start >= s.End || c.Text == "" || len([]rune(c.Text)) > 32 {
			return errors.New("invalid source-bound caption cue")
		}
		last = c.Start
	}
	if s.Captions[0].Start != s.Start {
		return errors.New("missing initial caption cue")
	}
	for _, v := range [][2]string{{s.CaptionFile, s.CaptionSHA}, {s.Source, s.SourceSHA}, {s.Baseline, s.BaselineSHA}, {s.Asset, s.AssetSHA}, {s.Reference, s.ReferenceSHA}} {
		if !filepath.IsAbs(v[0]) || !directorMonitorHash.MatchString(v[1]) {
			return errors.New("invalid source path or digest")
		}
		h, e := jointFileHash(v[0])
		if e != nil || h != v[1] {
			return errors.New("route input digest mismatch")
		}
	}
	return nil
}

type routeProbeReceipt struct {
	Schema           string `json:"schema"`
	Route            string `json:"route"`
	Frames           int    `json:"frames"`
	VideoSHA         string `json:"video_sha256"`
	ElapsedMS        int    `json:"elapsed_ms"`
	PromotionAllowed *bool  `json:"promotion_allowed"`
}

func runDirectorRouteProbe(args []string) error {
	fs := flag.NewFlagSet("director-route-probe", flag.ContinueOnError)
	specPath := fs.String("spec", "", "private source-bound prototype spec")
	output := fs.String("output", "", "new private output directory")
	provider := fs.String("provider", "", "absolute trusted video provider")
	python := fs.String("python", "", "absolute trusted Python")
	parallel := fs.Int("parallel", 2, "parallel branches (1..2)")
	minutes := fs.Int("minutes", 5, "bounded experiment deadline (1..15)")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 || *specPath == "" || !filepath.IsAbs(*output) || !filepath.IsAbs(*provider) || !filepath.IsAbs(*python) || *parallel < 1 || *parallel > 2 || *minutes < 1 || *minutes > 15 {
		return errors.New("invalid route experiment arguments")
	}
	raw, e := readDecision(*specPath)
	if e != nil {
		return e
	}
	var s routeProbeSpec
	if e = decodeDecision(raw, &s); e != nil {
		return e
	}
	if e = validateRouteProbeSpec(s); e != nil {
		return e
	}
	pd, e := directorProviderDigest(*provider)
	if e != nil {
		return e
	}
	if e = os.Mkdir(*output, 0700); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*minutes)*time.Minute)
	defer cancel()
	routes := []string{"baseline", "layered", "integrated"}
	if s.Scene == "wafer_expansion" {
		routes = []string{"baseline", "layered"}
	}
	if s.HyperFrames != nil {
		routes = append(routes, "hyperframes")
	}
	graph, handlers := evolutionGraph(routes, func(ctx context.Context, i int) (json.RawMessage, error) {
		dir := filepath.Join(*output, routes[i])
		var req map[string]any
		_ = json.Unmarshal(raw, &req)
		req["route"] = routes[i]
		req["output"] = dir
		cmd := exec.CommandContext(ctx, *python, "-I", filepath.Join(*provider, "director_route_probe.py"))
		cmd.Stdin = bytes.NewReader(evolutionJSON(req))
		cmd.Stderr = os.Stderr
		b, e := cmd.Output()
		if e != nil {
			return nil, e
		}
		var r routeProbeReceipt
		if len(b) > directorStateLimit || decodeDecision(b, &r) != nil || r.Schema != "director-route-render/v1" || r.Route != routes[i] || r.Frames != s.End-s.Start || r.ElapsedMS < 0 || r.PromotionAllowed == nil || *r.PromotionAllowed || !directorMonitorHash.MatchString(r.VideoSHA) {
			return nil, errors.New("invalid render receipt")
		}
		h, e := jointFileHash(filepath.Join(dir, "candidate.mp4"))
		if e != nil || h != r.VideoSHA {
			return nil, errors.New("route output mismatch")
		}
		return b, nil
	})
	res, _, e := executeBoundProductionParallel(ctx, graph, "director", productionValues{}, handlers, time.Duration(*minutes)*time.Minute, *parallel)
	if e != nil {
		return e
	}
	var report struct {
		Rows []routeProbeReceipt `json:"rows"`
	}
	if json.Unmarshal(res["evolution-join"]["report"], &report) != nil || len(report.Rows) != len(routes) {
		return errors.New("incomplete competition")
	}
	var rows []json.RawMessage
	var audio string
	for i, r := range report.Rows {
		if r.Route != routes[i] {
			return errors.New("route order mismatch")
		}
		cmd := exec.CommandContext(ctx, *python, "-I", filepath.Join(*provider, "director_route_verify.py"))
		cmd.Stdin = bytes.NewReader(evolutionJSON(map[string]any{"path": filepath.Join(*output, r.Route, "candidate.mp4"), "sha256": r.VideoSHA, "frames": r.Frames}))
		cmd.Stderr = os.Stderr
		b, e := cmd.Output()
		if e != nil {
			return e
		}
		var v struct {
			Schema string  `json:"schema"`
			SHA    string  `json:"video_sha256"`
			Audio  string  `json:"audio_pcm_sha256"`
			Frames int     `json:"frames"`
			Motion float64 `json:"median_frame_delta"`
			Edge   float64 `json:"median_edge_density"`
		}
		if len(b) > directorStateLimit || decodeDecision(b, &v) != nil || v.Schema != "director-route-verify/v1" || v.SHA != r.VideoSHA || v.Frames != r.Frames || !directorMonitorHash.MatchString(v.Audio) {
			return errors.New("invalid independent verification")
		}
		if i == 0 {
			audio = v.Audio
		} else if audio != v.Audio {
			return errors.New("audio differs across route outputs")
		}
		rows = append(rows, b)
	}
	if e = validateRouteProbeSpec(s); e != nil {
		return e
	}
	d, e := directorProviderDigest(*provider)
	if e != nil || d != pd {
		return errors.New("provider changed during competition")
	}
	result := map[string]any{"schema": "director-route-competition/v1", "scene": s.Scene, "status": "prototype_review_required", "spec_sha256": evolutionDigest(raw), "provider_sha256": pd, "render_receipts": report.Rows, "independent_decode": rows, "generated_video_composite": "not_executed_no_configured_provider", "production_approved": false, "promotion_allowed": false, "limitations": []string{"One same-topic prototype beat; no independent holdout or art acceptance.", "Existing scene image is illustrative; source captions are drafts.", "Layered and integrated routes are task-local prototypes, not admitted reusable skills."}}
	b := evolutionJSON(result)
	if e = experimentWriteOrMatch(filepath.Join(*output, "competition.json"), b); e != nil {
		return e
	}
	fmt.Println(string(b))
	return nil
}
