package videoingest

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"slices"
)

// RetakeSeamSignal is only a recall hint. WAV listening, not energy, decides
// whether these samples contain an abandoned syllable, natural breath or noise.
type RetakeSeamSignal struct {
	CandidateID string `json:"candidate_id"`
	StartMS     int64  `json:"candidate_start_ms"`
	EndMS       int64  `json:"candidate_end_ms"`
	RightMS     int64  `json:"render_right_ms"`
	NextWordMS  int64  `json:"next_ledger_word_start_ms"`
	NextWord    string `json:"next_ledger_word"`
	RMSDB       []int  `json:"right_20ms_rms_db"`
}

const seamSpeechDB = -49

// QuietEdgeMS proposes (never approves) the end of a heard old tail.
// Sampled speech must be followed by three quiet 20 ms bins, leaving
// a separate margin before the next retained ledger word.
func (s RetakeSeamSignal) QuietEdgeMS() (int64, bool) {
	speech, quiet := 0, 0
	for i, db := range s.RMSDB {
		if db >= seamSpeechDB {
			speech++
			quiet = 0
			continue
		}
		if speech < 2 {
			continue
		}
		quiet++
		if quiet == 3 {
			end := s.RightMS + int64(i+1)*20
			if end > s.EndMS && end-s.EndMS <= 500 && end+60 <= s.NextWordMS {
				return end, true
			}
			break
		}
	}
	return 0, false
}

func retakeEdgeRMS(pcm []byte, startMS, protectedMS int64) ([]int, bool) {
	// Leave 60 ms before the reviewed next word; a normal attack at its
	// measured start never becomes a tail proposal.
	start, end := startMS*16, min((protectedMS-60)*16, startMS*16+400*16)
	if start < 0 || end > int64(len(pcm)/2) || end-start < 640 {
		return nil, false
	}
	levels := []int{}
	speechLike := 0
	for a := start; a+320 <= end; a += 320 {
		var sum float64
		for i := a; i < a+320; i++ {
			x := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:i*2+2]))) / 32768
			sum += x * x
		}
		db := int(math.Round(10 * math.Log10(max(sum/320, 1e-10))))
		levels = append(levels, db)
		if db >= seamSpeechDB {
			speechLike++
		}
	}
	return levels, speechLike >= 2
}

// ScreenRoughcutRetakeSeams samples actual original-source PCM using the same
// normalized audio origin as rendering. It never changes the EDL or word ledger.
func ScreenRoughcutRetakeSeams(ctx context.Context, path string, tools FFmpegToolchain, plan RoughCutPlan, ids []string) ([]RetakeSeamSignal, error) {
	edl, err := BuildRoughCutEDL(plan, ids)
	if err != nil {
		return nil, err
	}
	before, err := RoughCutSource(ctx, path, tools)
	if err != nil || before != plan.Source {
		return nil, errors.New("retake seam screen source mismatch")
	}
	ff, _ := tools.binaries()
	pcm, _, err := runProcess(ctx, ff, []string{"-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe", "-copyts", "-start_at_zero", "-i", path,
		"-map", "0:a:0", "-vn", "-af", "aresample=16000:async=1:first_pts=0", "-ac", "1", "-c:a", "pcm_s16le", "-f", "s16le", "-"}, 64<<20)
	if err != nil || len(pcm) == 0 || len(pcm)%2 != 0 {
		return nil, errors.New("invalid PCM for retake seam screen")
	}
	after, err := RoughCutSource(ctx, path, tools)
	if err != nil || after != before {
		return nil, errors.New("source changed during seam screen")
	}
	var out []RetakeSeamSignal
	for _, c := range plan.Candidates {
		if !slices.Contains(ids, c.ID) || (c.Kind != "retake" && c.Kind != "semantic_retake") || len(c.Tokens) == 0 {
			continue
		}
		last := c.Tokens[len(c.Tokens)-1]
		if last < 0 || last >= len(plan.Tokens)-1 {
			continue
		}
		var right int64
		if len(edl.DeleteAudio) > 0 {
			if !slices.Contains(edl.DeleteAudio, SampleRange{Start: c.Range.StartMS * 48, End: c.Range.EndMS * 48}) {
				continue
			}
			right = c.Range.EndMS
		} else {
			r := FrameRange{Start: frameFloor(c.Range.StartMS), End: frameCeil(c.Range.EndMS)}
			if c.AcousticFrames != nil {
				r = *c.AcousticFrames
			}
			if !slices.Contains(edl.Delete, r) {
				continue
			}
			right = (r.End*1000 + 29) / 30
		}
		word := plan.Tokens[last+1]
		if levels, flag := retakeEdgeRMS(pcm, right, word.StartMS); flag {
			out = append(out, RetakeSeamSignal{CandidateID: c.ID, StartMS: c.Range.StartMS, EndMS: c.Range.EndMS, RightMS: right,
				NextWordMS: word.StartMS, NextWord: word.Text, RMSDB: levels})
		}
	}
	return out, nil
}
