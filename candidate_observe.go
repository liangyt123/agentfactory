package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

const observationWidth, observationHeight = 54, 96

type candidateEdge struct {
	Start  int    `json:"start_frame"`
	End    int    `json:"end_exclusive"`
	Peak   int    `json:"peak_frame"`
	Before string `json:"before_raster_sha256"`
	After  string `json:"after_raster_sha256"`
	Bands  [4]int `json:"band_luma_delta_percent"`
}
type candidateObservation struct {
	Cues      []candidateRefCue `json:"reference_utterances,omitempty"`
	SpeechSHA string            `json:"reference_speech_file_sha256,omitempty"`
	Schema    string            `json:"schema"`
	Source    string            `json:"source_sha256"`
	Frames    int               `json:"decoded_frames_30fps"`
	RasterSHA string            `json:"ordered_rasters_sha256"`
	Edges     []candidateEdge   `json:"change_windows"`
	Scope     string            `json:"scope"`
}

// A transition candidate is not a cut, face or proof of editorial purpose.
// Each support interval refers to changed frames, never to ASR seconds.
// Hash all reduced rasters including quiet frames.
func scanCandidateRasters(r io.Reader, maxFrames int) (candidateObservation, error) {
	out := candidateObservation{Schema: "agentfactory.candidate-observations/v1", Edges: []candidateEdge{}, Scope: "every normalized 30fps analysis raster in requested prefix; band luma changes only, not semantics or aesthetic acceptance"}
	if maxFrames < 2 || maxFrames > 3600 {
		return out, errors.New("prefix must have 2..3600 frames")
	}
	prev := make([]byte, observationWidth*observationHeight)
	cur := make([]byte, len(prev))
	h := sha256.New()
	for f := 0; f < maxFrames; f++ {
		_, err := io.ReadFull(r, cur)
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, fmt.Errorf("reference_decode [%d,%d): %w", f, f+1, err)
		}
		h.Write(cur)
		out.Frames++
		if f > 0 {
			var sums [4]int
			for i, v := range cur {
				d := int(v) - int(prev[i])
				if d < 0 {
					d = -d
				}
				sums[4*i/len(cur)] += d
			}
			peak := 0
			for j := range sums {
				sums[j] = (100*sums[j] + len(cur)*255/8) / (len(cur) * 255 / 4)
				peak = max(peak, sums[j])
			}
			if peak >= 12 {
				n := len(out.Edges)
				if n > 0 && out.Edges[n-1].End == f {
					p := &out.Edges[n-1]
					p.End = f + 1
					if peak > max(p.Bands[0], p.Bands[1], p.Bands[2], p.Bands[3]) {
						p.Peak = f
						p.Bands = sums
					}
					p.After = digest(cur)
				} else {
					out.Edges = append(out.Edges, candidateEdge{f, f + 1, f, digest(prev), digest(cur), sums})
				}
			}
		}
		prev, cur = cur, prev
	}
	if out.Frames < 2 {
		return out, errors.New("reference_decode: fewer than two complete frames")
	}
	out.RasterSHA = fmt.Sprintf("%x", h.Sum(nil))
	return out, nil
}
func observeCandidate(ctx context.Context, path, pin string, n int) (candidateObservation, error) {
	var empty candidateObservation
	if !canonicalEditorialHash(pin) || n < 2 || n > 3600 {
		return empty, errors.New("reference source pin and bounded frame count required")
	}
	if err := checkMediaDigest(path, pin); err != nil {
		return empty, err
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:v:0", "-an", "-sn", "-vf", "fps=30:start_time=0,scale=54:96:flags=area", "-frames:v", fmt.Sprint(n), "-pix_fmt", "gray", "-threads", "1", "-f", "rawvideo", "pipe:1")
	p, err := cmd.StdoutPipe()
	if err != nil {
		return empty, err
	}
	if err = cmd.Start(); err != nil {
		return empty, err
	}
	out, readErr := scanCandidateRasters(p, n)
	if readErr != nil {
		_ = p.Close()
	}
	if e := errors.Join(readErr, cmd.Wait()); e != nil {
		return empty, e
	}
	if e := checkMediaDigest(path, pin); e != nil {
		return empty, e
	}
	out.Source = pin
	return out, nil
}
func runCandidateObserve(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-candidate-observe", flag.ContinueOnError)
	path := f.String("reference", "", "private template MP4")
	pin := f.String("reference-sha256", "", "source pin")
	speech := f.String("reference-speech", "", "optional private source-bound ASR receipt")
	speechPin := f.String("reference-speech-sha256", "", "independent receipt file SHA256")
	n := f.Int("frames", 750, "bounded prefix on normalized 30fps clock")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return errors.New("unexpected positional argument")
	}
	ctx, c := context.WithTimeout(context.Background(), 4*time.Minute)
	defer c()
	out, e := observeCandidate(ctx, *path, *pin, *n)
	if e != nil {
		return e
	}
	if *speech != "" || *speechPin != "" {
		if e := attachCandidateSpeech(ctx, *path, *speech, *speechPin, &out); e != nil {
			return e
		}
	}
	b, e := strictyaml.Encode(out)
	if e == nil {
		_, e = w.Write(b)
	}
	return e
}
