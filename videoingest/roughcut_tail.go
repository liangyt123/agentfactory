package videoingest

import (
	"errors"
	"strings"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// SourceTailApproval describes an explicit local editor's terminal cut on
// immutable source media. A measured/reference silence is not an approval.
type SourceTailApproval struct {
	Schema       string       `json:"schema"`
	SourceSHA256 string       `json:"source_sha256"`
	LastWord     string       `json:"last_word"`
	SpeechEndMS  int64        `json:"speech_end_ms"`
	CutFrame     int64        `json:"cut_frame"`
	NoiseMS      int64        `json:"noise_ms"`
	AudioSHA256  string       `json:"audio_sha256"`
	FrameSHA256  string       `json:"frame_sha256"`
	Audio        artifact.Ref `json:"audio,omitzero"`
	Frame        artifact.Ref `json:"frame,omitzero"`
}

func ValidateSourceTail(plan RoughCutPlan, a SourceTailApproval) error {
	if a.Schema != "agentfactory.source-tail-approval/v1" || a.SourceSHA256 != plan.Source.SHA256 ||
		len(plan.Tokens) == 0 || a.SpeechEndMS < 1000 || a.NoiseMS >= plan.Source.DurationMS ||
		plan.Source.DurationMS-a.SpeechEndMS > 10000 || a.CutFrame <= 0 || a.CutFrame >= frameCeil(plan.Source.DurationMS) ||
		a.CutFrame < frameCeil(a.SpeechEndMS+200) || a.NoiseMS < frameMS(a.CutFrame)+100 ||
		!validDigest(a.AudioSHA256) || !validDigest(a.FrameSHA256) {
		return errors.New("invalid explicit source-tail approval or terminal timing")
	}
	last := plan.Tokens[len(plan.Tokens)-1]
	if strings.TrimSpace(last.Text) != strings.TrimSpace(a.LastWord) || strings.TrimSpace(a.LastWord) == "" ||
		a.SpeechEndMS < last.EndMS-200 || a.SpeechEndMS > last.EndMS+200 ||
		a.CutFrame < frameCeil(last.EndMS+200) {
		return errors.New("source-tail approval differs from last complete retained word or safety margin")
	}
	return nil
}

func applySourceTail(plan RoughCutPlan, out RoughCutEDL) (RoughCutEDL, error) {
	a := *plan.Tail
	if err := ValidateSourceTail(plan, a); err != nil {
		return out, err
	}
	if a.Audio.Validate() != nil || a.Frame.Validate() != nil || a.Audio.MediaType != "audio/wav" || a.Frame.MediaType != "image/jpeg" ||
		a.Audio.SHA256 != a.AudioSHA256 || a.Frame.SHA256 != a.FrameSHA256 {
		return out, errors.New("source-tail approval is missing measured original audio/frame evidence")
	}
	for _, n := range out.DeletedWords {
		if n == len(plan.Tokens)-1 {
			return out, errors.New("source-tail approval lost the approved last word")
		}
	}
	cut := a.CutFrame
	cutSamples := cut * samplesPerFrame
	keepWord := false
	for i, s := range out.Keep {
		lastWord := plan.Tokens[len(plan.Tokens)-1]
		_, _, kept := s.MapSourceRange(lastWord.StartMS, lastWord.EndMS)
		keepWord = keepWord || kept
		if cut <= s.Source.Start || cut > s.Source.End {
			continue
		}
		if !keepWord {
			return out, errors.New("source-tail cut precedes the last retained word")
		}
		n := cut - s.Source.Start
		s.Source.End = cut
		s.Output.End = s.Output.Start + n
		if s.AudioSource != nil {
			x := *s.AudioSource
			x.End = min(x.End, cutSamples)
			if x.End <= x.Start || (x.End-x.Start+samplesPerFrame-1)/samplesPerFrame != n {
				return out, errors.New("source tail cut cannot align source picture and sample clocks at selected frame")
			}
			s.AudioSource = &x
			// Earlier media cuts retain exactly the same sample coordinates.
			j := 0
			for ; j < len(out.DeleteAudio) && out.DeleteAudio[j].End <= x.End; j++ {
			}
			out.DeleteAudio = append(out.DeleteAudio[:j], SampleRange{x.End, out.SourceFrames * samplesPerFrame})
		}
		out.Keep = append(out.Keep[:i], s)
		j := 0
		for ; j < len(out.Delete) && out.Delete[j].End <= cut; j++ {
		}
		out.Delete = append(out.Delete[:j], FrameRange{cut, out.SourceFrames})
		out.OutputFrames = s.Output.End
		if out.OutputFrames < roughCutFPS || out.OutputFrames*4 < out.SourceFrames*3 {
			return out, errors.New("source-tail cut exceeds duration budget")
		}
		return out, nil
	}
	return out, errors.New("source-tail cut frame is not inside a retained source span")
}
