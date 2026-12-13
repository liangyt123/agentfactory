package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Explicit operator-authorized local render worker. The receipt binds bytes,
// not a remotely attested execution. Never confers artistic approval.
type hfRenderRequest struct {
	Schema     string            `json:"schema"`
	Route      string            `json:"route"`
	Version    string            `json:"version"`
	Frames     int               `json:"frames"`
	SourceSHA  string            `json:"source_sha256"`
	Start      int               `json:"start_frame"`
	ProgramSHA string            `json:"program_sha256"`
	Files      map[string]string `json:"project_files"`
}
type hfRenderResponse struct {
	Schema           string `json:"schema"`
	RequestSHA       string `json:"request_sha256"`
	Version          string `json:"version"`
	VideoSHA         string `json:"video_sha256"`
	LintSHA          string `json:"lint_sha256"`
	CheckSHA         string `json:"check_sha256"`
	PromotionAllowed *bool  `json:"promotion_allowed"`
}

func hfCheckRenderResponse(req []byte, r hfRenderResponse) error {
	if r.Schema != "director-hf-render-response/v1" || r.RequestSHA != evolutionDigest(req) || r.Version != "0.10.30" || r.PromotionAllowed == nil || *r.PromotionAllowed {
		return errors.New("invalid or stale HF external render response")
	}
	for _, h := range []string{r.VideoSHA, r.LintSHA, r.CheckSHA} {
		if !directorMonitorHash.MatchString(h) {
			return errors.New("invalid render artifact digest")
		}
	}
	return nil
}
func hfRenderHandoff(ctx context.Context, s routeProbeSpec, cs []routeCandidate, root, prov, py string, parallel int) (bool, error) {
	var hf []routeCandidate
	for _, c := range cs {
		if c.HFProgram != nil {
			hf = append(hf, c)
		}
	}
	if len(hf) == 0 {
		return true, nil
	}
	receipts, e := hfCompileGraph(ctx, s, hf, root, prov, py, parallel)
	if e != nil {
		return false, e
	}
	ready := true
	for i, r := range receipts {
		if r.Route != hf[i].ID {
			return false, errors.New("unexpected compile order")
		}
		dir := filepath.Join(root, r.Route)
		req := hfRenderRequest{"director-hf-render-request/v1", r.Route, r.Version, s.End - s.Start, s.SourceSHA, s.Start, r.ProgramSHA, r.ProjectFiles}
		raw := evolutionJSON(req)
		if e = experimentWriteOrMatch(filepath.Join(dir, "render-request.json"), raw); e != nil {
			return false, e
		}
		if _, e = os.Stat(filepath.Join(dir, "render-response.json")); os.IsNotExist(e) {
			ready = false
			fmt.Fprintln(os.Stderr, "Authorized HF local render required:", filepath.Join(dir, "render-request.json"))
		} else if e != nil {
			return false, e
		} else {
			if _, e = hfValidateExternalRender(s, hf[i], dir); e != nil {
				return false, e
			}
			response, e := readDecision(filepath.Join(dir, "render-response.json"))
			if e != nil {
				return false, e
			}
			if e = experimentWriteOrMatch(filepath.Join(dir, "render-accepted.json"), response); e != nil {
				return false, e
			}
		}
	}
	return ready, nil
}
func hfValidateExternalRender(s routeProbeSpec, c routeCandidate, dir string) (hfRenderRequest, error) {
	var out hfRenderRequest
	req, e := readDecision(filepath.Join(dir, "render-request.json"))
	if e != nil {
		return out, e
	}
	var q hfRenderRequest
	if decodeDecision(req, &q) != nil || q.Schema != "director-hf-render-request/v1" || q.Route != c.ID || q.Version != "0.10.30" || q.Frames != s.End-s.Start || q.SourceSHA != s.SourceSHA || q.Start != s.Start || q.ProgramSHA != evolutionDigest(evolutionJSON(c.HFProgram)) {
		return out, errors.New("HF request binding mismatch")
	}
	raw, e := readDecision(filepath.Join(dir, "render-response.json"))
	if e != nil {
		return out, e
	}
	var r hfRenderResponse
	if decodeDecision(raw, &r) != nil {
		return out, errors.New("invalid HF worker response")
	}
	if e = hfCheckRenderResponse(req, r); e != nil {
		return out, e
	}
	project := filepath.Join(dir, "project")
	count := 0
	e = filepath.WalkDir(project, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("non-regular HF project file")
		}
		rel, err := filepath.Rel(project, path)
		if err != nil {
			return err
		}
		actual, err := jointFileHash(path)
		if err != nil || actual != q.Files[filepath.ToSlash(rel)] {
			return errors.New("HF project changed before import")
		}
		count++
		return nil
	})
	if e != nil || count != len(q.Files) {
		return out, errors.New("HF project inventory changed before import")
	}
	for f, h := range map[string]string{"external-visual.mp4": r.VideoSHA, "external-lint.json": r.LintSHA, "external-check.json": r.CheckSHA} {
		path := filepath.Join(dir, f)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return out, errors.New("non-regular HF worker artifact")
		}
		actual, e := jointFileHash(path)
		if e != nil || actual != h {
			return out, errors.New("HF worker artifact digest mismatch")
		}
	}
	// Check real upstream check and lint output separately from the receipt.
	var lint struct {
		ErrorCount   *int `json:"errorCount"`
		WarningCount *int `json:"warningCount"`
	}
	var check struct {
		OK             *bool `json:"ok"`
		BrowserSkipped *bool `json:"browserSkipped"`
	}
	b, e := readDecision(filepath.Join(dir, "external-lint.json"))
	if e != nil || json.Unmarshal(b, &lint) != nil || lint.ErrorCount == nil || *lint.ErrorCount != 0 || lint.WarningCount == nil || *lint.WarningCount != 0 {
		return out, errors.New("HF external lint failed")
	}
	b, e = readDecision(filepath.Join(dir, "external-check.json"))
	if e != nil || json.Unmarshal(b, &check) != nil || check.OK == nil || !*check.OK || check.BrowserSkipped == nil || *check.BrowserSkipped {
		return out, errors.New("HF external browser check missing or failed")
	}
	return q, nil
}
func hfImportRender(ctx context.Context, s routeProbeSpec, c routeCandidate, dir string) (routeProbeReceipt, error) {
	var out routeProbeReceipt
	started := time.Now()
	if h, e := jointFileHash(s.Source); e != nil || h != s.SourceSHA {
		return out, errors.New("HF speech source changed")
	}
	q, e := hfValidateExternalRender(s, c, dir)
	if e != nil {
		return out, e
	}
	// Validate full untrimmed worker video via ffprobe before mux; reject extra frames rather than hide them with -t.
	raw, e := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-count_frames", "-select_streams", "v:0", "-show_entries", "stream=width,height,nb_read_frames,r_frame_rate", "-of", "json", filepath.Join(dir, "external-visual.mp4")).Output()
	var probe struct {
		Streams []struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Frames string `json:"nb_read_frames"`
			Rate   string `json:"r_frame_rate"`
		} `json:"streams"`
	}
	if e != nil || json.Unmarshal(raw, &probe) != nil || len(probe.Streams) != 1 || probe.Streams[0].Width != 540 || probe.Streams[0].Height != 960 || probe.Streams[0].Frames != fmt.Sprint(q.Frames) || probe.Streams[0].Rate != "30/1" {
		return out, errors.New("HF external video frame contract failed")
	}
	// Re-attach speech only from the bound private source, never trust worker audio.
	tmp := filepath.Join(dir, ".mux-pending.mp4")
	defer os.Remove(tmp)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-y", "-i", filepath.Join(dir, "external-visual.mp4"), "-ss", fmt.Sprint(float64(s.Start)/30), "-i", s.Source, "-map", "0:v:0", "-map", "1:a:0", "-t", fmt.Sprint(float64(q.Frames)/30), "-c:v", "copy", "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", tmp)
	cmd.Stderr = os.Stderr
	if e = cmd.Run(); e != nil {
		return out, e
	}
	if h, e := jointFileHash(s.Source); e != nil || h != s.SourceSHA {
		return out, errors.New("HF speech source changed during import")
	}
	if _, e = hfValidateExternalRender(s, c, dir); e != nil {
		return out, e
	}
	path := filepath.Join(dir, "candidate.mp4")
	if e = os.Rename(tmp, path); e != nil {
		return out, e
	}
	h, e := jointFileHash(path)
	if e != nil {
		return out, e
	}
	no := false
	return routeProbeReceipt{"director-route-render/v1", c.ID, q.Frames, h, int(time.Since(started).Milliseconds()), &no}, nil
}
