package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const exhibitTimingSchema = "agentfactory.exhibit-timing-witness/v1"
const exhibitWitnessPixels = 96 * 170 * 3

type measuredExhibitMarks struct {
	Start           int64  `json:"exhibit_start_frame"`
	PresenterEnters int64  `json:"masked_entry_start_frame"`
	Stable          int64  `json:"stable_start_frame"`
	Cut             int64  `json:"hard_cut_end_frame_exclusive"`
	DissolveStart   int64  `json:"related_dissolve_start_frame,omitempty"`
	DissolveEnd     int64  `json:"related_dissolve_end_frame,omitempty"`
	Limit           string `json:"scope_and_uncertainty"`
}
type measuredExhibitReceipt struct {
	Schema string               `json:"schema"`
	Source string               `json:"template_sha256"`
	Marks  measuredExhibitMarks `json:"observed"`
	Frames []artifact.Ref       `json:"frame_witnesses_in_approved_order"`
}

func (m measuredExhibitMarks) indices() ([]int64, error) {
	if m.Start < 1 || m.Start >= m.PresenterEnters || m.PresenterEnters >= m.Stable || m.Stable >= m.Cut ||
		m.Cut-m.Start > 1200 || m.Cut >= 72000 || !editorialReason(m.Limit, 400) {
		return nil, errors.New("invalid reviewed masked-entry and hard-cut marks")
	}
	r := []int64{m.Start - 1, m.Start, m.PresenterEnters - 1, m.PresenterEnters, m.Stable - 1, m.Stable, m.Cut - 1, m.Cut}
	if m.DissolveStart != 0 || m.DissolveEnd != 0 {
		if m.DissolveStart <= m.Cut || m.DissolveEnd-m.DissolveStart < 2 || m.DissolveEnd-m.DissolveStart > 30 || m.DissolveEnd >= 72000 {
			return nil, errors.New("invalid separate related dissolve marks")
		}
		r = append(r, m.DissolveStart-1, m.DissolveStart, (m.DissolveStart+m.DissolveEnd)/2, m.DissolveEnd-1, m.DissolveEnd)
	}
	return slices.Compact(r), nil
}

func runTemplateExhibitTiming(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-rule-add-exhibit-timing", flag.ContinueOnError)
	a := f.String("artifacts", "data/artifacts", "private CAS")
	db := f.String("template-rule-db", "", "local SQLite")
	before := f.String("base-rule", "", "existing immutable rule")
	target := f.String("template-rule", "", "new rule name@version")
	src := f.String("source", "", "exact original reference, extraction only")
	marks := f.String("reviewed-timing", "", "readable reviewed original frame roles")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || *db == "" || *before == "" || *src == "" || *marks == "" || strings.EqualFold(*before, *target) {
		return errors.New("need distinct rule versions and reviewed original timing")
	}
	s, err := templaterules.Parse(*target)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*a, maxArtifact)
	if err != nil {
		return err
	}
	_, base, err := resolveTemplateRuleProduction(ctx, store, *db, *before)
	if err != nil {
		return err
	}
	id, err := videoingest.RoughCutSource(ctx, *src, videoingest.FFmpegToolchain{})
	if err != nil || id.SHA256 != base.Selection.TemplateSHA256 {
		return errors.New("reference is not the base rule's original")
	}
	var m measuredExhibitMarks
	if err = readNarrativeFile(*marks, 8192, &m); err != nil {
		return err
	}
	frames, err := m.indices()
	if err != nil {
		return err
	}
	rate, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe", "-select_streams", "v:0", "-show_entries", "stream=avg_frame_rate,start_time", "-of", "csv=p=0", *src).Output()
	if err != nil || strings.TrimSpace(string(rate)) != "30/1,0.000000" {
		return fmt.Errorf("requires a zero-start original 30fps clock, got %q", string(rate))
	}
	r := measuredExhibitReceipt{Schema: exhibitTimingSchema, Source: id.SHA256, Marks: m}
	// Seek only to a whole-second witness lead-in; original zero-start 30 fps
	// clocks give exact indexes. No images are sent to a model or renderer.
	for first := 0; first < len(frames); {
		last := first + 1
		for last < len(frames) && frames[last]-frames[last-1] <= 1200 {
			last++
		}
		group := frames[first:last]
		start := max(0, group[0]/30-2)
		var terms []string
		for _, n := range group {
			terms = append(terms, fmt.Sprintf("eq(n,%d)", n-start*30))
		}
		vf := "select='" + strings.Join(terms, "+") + "',scale=96:170:flags=area,format=rgb24"
		end := fmt.Sprintf("%.6f", float64(group[len(group)-1]+2-start*30)/30)
		raw, e := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-ss", strconv.FormatInt(start, 10), "-threads", "2", "-i", *src, "-t", end, "-vf", vf, "-fps_mode", "passthrough", "-an", "-sn", "-dn", "-frames:v", strconv.Itoa(len(group)), "-threads", "1", "-f", "rawvideo", "pipe:1").Output()
		if e != nil || len(raw) != len(group)*exhibitWitnessPixels {
			return errors.New("did not extract every exact original witness frame")
		}
		for i := range group {
			ref, e := store.Put(ctx, bytes.NewReader(raw[i*exhibitWitnessPixels:(i+1)*exhibitWitnessPixels]), "application/octet-stream")
			if e != nil {
				return e
			}
			witness, err := readProductionBlob(ctx, store, ref, exhibitWitnessPixels)
			if err != nil || digest(witness) != ref.SHA256 ||
				!bytes.Equal(witness, raw[i*exhibitWitnessPixels:(i+1)*exhibitWitnessPixels]) {
				return errors.New("original frame witness could not be verified in CAS")
			}
			r.Frames = append(r.Frames, ref)
		}
		first = last
	}
	ev, err := saveJSON(ctx, store, r)
	if err != nil {
		return err
	}
	v := base.Selection.Version
	v.Name, v.Version = s.Name, s.Version
	v.Rule.ExhibitTiming, err = replayExhibitTiming(ctx, store, templaterules.Ref{SHA256: ev.SHA256, Size: ev.Size, MediaType: ev.MediaType}, v.TemplateSHA256)
	if err != nil {
		return err
	}
	registered, err := templaterules.Register(ctx, *db, v)
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(registered)
}

// Production only verifies the small observation JSON; it has no original
// MP4 path and does not open the reference pixels.
func replayExhibitTiming(ctx context.Context, store artifact.Store, ref templaterules.Ref, sha string) (*templaterules.ExhibitTiming, error) {
	a := artifact.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType}
	raw, err := readProductionBlob(ctx, store, a, 32<<10)
	if err != nil || digest(raw) != a.SHA256 || a.MediaType != "application/json" {
		return nil, errors.New("absent or changed exhibit timing evidence")
	}
	var r measuredExhibitReceipt
	if err = decodeNarrative(raw, &r); err != nil || r.Schema != exhibitTimingSchema || r.Source != sha {
		return nil, errors.New("exhibit timing belongs to another reference")
	}
	f, err := r.Marks.indices()
	if err != nil || len(f) != len(r.Frames) {
		return nil, errors.New("missing ordered exhibit witnesses")
	}
	for _, q := range r.Frames {
		if q.Validate() != nil || q.Size != exhibitWitnessPixels || q.MediaType != "application/octet-stream" {
			return nil, errors.New("invalid original witness identity")
		}
	}
	m := r.Marks
	return &templaterules.ExhibitTiming{Evidence: ref, Dwell: m.PresenterEnters - m.Start, Enter: m.Stable - m.PresenterEnters, Stable: m.Cut - m.Stable, Dissolve: m.DissolveEnd - m.DissolveStart}, nil
}
