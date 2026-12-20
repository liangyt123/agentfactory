package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Reviewed regions are supplied to the existing registration workflow. Unknown
// is explicit; it cannot be filled with a default. Private evidence is a bound
// snapshot of the witness, not executable instruction or reusable media.
type rhetoricalCalibration struct {
	SourceSHA       string                               `json:"source_sha256"`
	ApprovedExcerpt []string                             `json:"reviewed_excerpt"`
	Dimensions      templaterules.RhetoricalPresentation `json:"dimensions"`
}

type rhetoricalCalibrationReceipt struct {
	Calibration rhetoricalCalibration  `json:"calibration"`
	Frames      map[int64]artifact.Ref `json:"decoded_frames"`
}

func inspectRhetoricalCalibration(ctx context.Context, store artifact.Store, sourceSHA, source, filename string) (*templaterules.RhetoricalPresentation, error) {
	var c rhetoricalCalibration
	if err := readNarrativeFile(filename, 128<<10, &c); err != nil {
		return nil, err
	}
	if checkMediaDigest(source, sourceSHA) != nil || c.SourceSHA != sourceSHA {
		return nil, errors.New("rhetorical calibration requires the exact source template")
	}
	c.Dimensions.Evidence = templaterules.Ref{SHA256: sourceSHA, MediaType: "application/json", Size: 1}
	if err := c.Dimensions.Validate(); err != nil {
		return nil, err
	}
	if c.Dimensions.Trigger.State == "learned" {
		if len(c.ApprovedExcerpt) < 2 || len(c.ApprovedExcerpt) > 3 || !witnessedExclusion(c.ApprovedExcerpt) {
			return nil, errors.New("reviewed source utterance does not exclude an answer and introduce a replacement")
		}
	}
	r := rhetoricalCalibrationReceipt{Calibration: c, Frames: map[int64]artifact.Ref{}}
	selected := map[int64]bool{}
	for _, w := range rhetoricalWitnesses(c.Dimensions) {
		for _, v := range w.Windows {
			selected[v.First] = true
			selected[v.End-1] = true
		}
	}
	if c.Dimensions.PresenterOnly() {
		for _, v := range c.Dimensions.Composition.Windows {
			selected[v.First+(v.End-v.First)/2] = true
		}
	}
	if len(selected) == 0 || len(selected) > 32 {
		return nil, errors.New("rhetorical calibration needs up to 32 individual decoded witnesses")
	}
	nums := make([]int64, 0, len(selected))
	for n := range selected {
		nums = append(nums, n)
	}
	slices.Sort(nums)
	filters := make([]string, len(nums))
	for i, n := range nums {
		filters[i] = "eq(n," + strconv.FormatInt(n, 10) + ")"
	}
	filter := "select='" + strings.Join(filters, "+") + "',scale=180:320:flags=area,format=rgb24"
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", source, "-map", "0:v:0", "-an", "-filter_threads", "1", "-vf", filter, "-frames:v", strconv.Itoa(len(nums)), "-fps_mode", "passthrough", "-f", "rawvideo", "-threads", "1", "pipe:1")
	raw, e := cmd.Output()
	const stride = 180 * 320 * 3
	if e != nil || len(raw) != stride*len(nums) {
		return nil, fmt.Errorf("rhetorical evidence decode count differs from %d verified frames: %v", len(nums), e)
	}
	for i, n := range nums {
		ref, e := store.Put(ctx, bytes.NewReader(raw[i*stride:(i+1)*stride]), "application/octet-stream")
		if e != nil {
			return nil, e
		}
		r.Frames[n] = ref
	}
	if err := checkMediaDigest(source, sourceSHA); err != nil {
		return nil, err
	}
	ref, err := saveJSON(ctx, store, r)
	if err != nil {
		return nil, err
	}
	out := c.Dimensions
	out.Evidence = templaterules.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType}
	return &out, out.Validate()
}

func replayRhetoricalCalibration(ctx context.Context, store artifact.Store, sha string, ref templaterules.Ref) (*templaterules.RhetoricalPresentation, error) {
	raw, err := readProductionBlob(ctx, store, artifact.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType}, 128<<10)
	if err != nil || digest(raw) != ref.SHA256 {
		return nil, errors.New("rhetorical calibration receipt missing")
	}
	var r rhetoricalCalibrationReceipt
	if err = json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	if r.Calibration.SourceSHA != sha || len(r.Frames) == 0 || len(r.Frames) > 32 {
		return nil, errors.New("rhetorical calibration source or decoded evidence differs")
	}
	out := r.Calibration.Dimensions
	if out.Trigger.State == "learned" && !witnessedExclusion(r.Calibration.ApprovedExcerpt) {
		return nil, errors.New("rhetorical witness has no verified sentence structure")
	}
	for _, w := range rhetoricalWitnesses(out) {
		for _, v := range w.Windows {
			if r.Frames[v.First].SHA256 == "" || r.Frames[v.End-1].SHA256 == "" {
				return nil, errors.New("rhetorical witness frame receipt incomplete")
			}
		}
	}
	if out.PresenterOnly() {
		for _, v := range out.Composition.Windows {
			if r.Frames[v.First+(v.End-v.First)/2].SHA256 == "" {
				return nil, errors.New("presenter-only composition midpoint missing from the approved template frames")
			}
		}
	}
	for n, f := range r.Frames {
		const size = 180 * 320 * 3
		if n < 0 || n >= 864000 || f.Size != size || f.MediaType != "application/octet-stream" {
			return nil, errors.New("bad rhetorical source pixel reference")
		}
		raw, e := readProductionBlob(ctx, store, f, size)
		if e != nil || digest(raw) != f.SHA256 {
			return nil, fmt.Errorf("rhetorical source pixels at frame %d missing or altered", n)
		}
	}
	out.Evidence = ref
	return &out, out.Validate()
}

func witnessedExclusion(parts []string) bool {
	if len(parts) < 2 {
		return false
	}
	return exclusionPhrase(parts[0]) && replacementStart(strings.Join(parts[1:], "")) != ""
}

func rhetoricalWitnesses(r templaterules.RhetoricalPresentation) []templaterules.RhetoricalWitness {
	out := []templaterules.RhetoricalWitness{r.Trigger, r.Camera, r.Label, r.Dwell, r.Exit, r.Color, r.Source, r.Parallel}
	if r.Composition != nil {
		out = append(out, *r.Composition)
	}
	return out
}
