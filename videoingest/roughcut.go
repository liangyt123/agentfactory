package videoingest

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const roughCutSchema = "agentfactory.roughcut-plan/v1"
const roughCutFPS = int64(30)

// RoughCutMaxDurationMS is the shared input duration limit for client admission and production.
const RoughCutMaxDurationMS = int64(30 * 60 * 1000)

const roughCutMaxDuration = RoughCutMaxDurationMS

type CutRange struct {
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
}

type CutToken struct {
	Index   int     `json:"index"`
	Segment int     `json:"segment"`
	Text    string  `json:"text"`
	StartMS int64   `json:"start_ms"`
	EndMS   int64   `json:"end_ms"`
	Score   float64 `json:"probability"`
}

type CutCandidate struct {
	ID             string      `json:"id"`
	Kind           string      `json:"kind"`
	Range          CutRange    `json:"proposed_range"`
	Tokens         []int       `json:"delete_tokens,omitempty"`
	Compare        []int       `json:"compare_tokens,omitempty"`
	Reason         string      `json:"reason"`
	AcousticFrames *FrameRange `json:"acoustic_frames,omitempty"`
}

type RoughCutPolicy struct {
	NoiseDB                float64 `json:"noise_db"`
	MinSilenceMS           int64   `json:"min_silence_ms"`
	PauseMS                int64   `json:"pause_ms"`
	LongPauseMS            int64   `json:"long_pause_ms"`
	GuardMS                int64   `json:"word_guard_ms"`
	RepairRetakeBoundaries bool    `json:"repair_retake_boundaries,omitempty"`
	RecallRetakeSequences  bool    `json:"recall_retake_sequences,omitempty"`
}

type RoughCutPlan struct {
	Tail          *SourceTailApproval `json:"source_tail_approval,omitempty"`
	SeamReview    *artifact.Ref       `json:"seam_review,omitempty"`
	SourceReview  *artifact.Ref       `json:"source_review,omitempty"`
	Semantic      *artifact.Ref       `json:"semantic,omitempty"`
	SchemaVersion string              `json:"schema_version"`
	Source        Source              `json:"source"`
	Transcript    artifact.Ref        `json:"transcript"`
	ToolVersions  ToolVersions        `json:"tool_versions"`
	Policy        RoughCutPolicy      `json:"policy"`
	Tokens        []CutToken          `json:"tokens"`
	Silences      []CutRange          `json:"measured_silences"`
	Candidates    []CutCandidate      `json:"candidates"`
	Limitations   []string            `json:"limitations"`
}

func DefaultRoughCutPolicy() RoughCutPolicy {
	return RoughCutPolicy{NoiseDB: -35, MinSilenceMS: 1200, PauseMS: 450, LongPauseMS: 800, GuardMS: 80, RepairRetakeBoundaries: true}
}

func (p RoughCutPolicy) validate() error {
	if !finite(p.NoiseDB) || p.NoiseDB < -65 || p.NoiseDB > -20 ||
		p.MinSilenceMS < 500 || p.MinSilenceMS > 5000 || p.PauseMS < 200 ||
		p.PauseMS >= p.MinSilenceMS || p.LongPauseMS < p.PauseMS ||
		p.LongPauseMS >= 2000 || p.GuardMS < 40 || p.GuardMS > 250 {
		return errors.New("invalid rough cut policy")
	}
	return nil
}

func normalizedSpeech(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// Retain provider tokens verbatim. Do not fabricate character timestamps by
// interpolating multi-character words. Reject ambiguous token coverage.
func CutTokens(s Speech, source Source) ([]CutToken, error) {
	if err := ValidateSpeech(s, source); err != nil {
		return nil, err
	}
	tokens := []CutToken{}
	var last int64
	for i, segment := range s.Segments {
		var text strings.Builder
		if len(segment.Words) == 0 {
			return nil, errors.New("rough cut requires word timestamps for every speech segment")
		}
		for _, word := range segment.Words {
			a, b := int64(math.Round(word.Start*1000)), int64(math.Round(word.End*1000))
			if a < last || b <= a || b > source.DurationMS {
				return nil, errors.New("overlapping or out-of-range word timestamps require review")
			}
			last = b
			text.WriteString(word.Text)
			tokens = append(tokens, CutToken{Index: len(tokens), Segment: i, Text: word.Text, StartMS: a, EndMS: b, Score: word.Probability})
			if len(tokens) > 60000 {
				return nil, errors.New("word count exceeds rough cut budget")
			}
		}
		if normalizedSpeech(text.String()) != normalizedSpeech(segment.Text) {
			return nil, errors.New("raw word stream differs from segment text")
		}
	}
	if len(tokens) == 0 {
		return nil, errors.New("no recognized speech tokens")
	}
	return tokens, nil
}

// Measure actual 10ms RMS windows on 16kHz mono signed PCM. Only complete
// quiet windows count. This is acoustic quiet, not proof of absent speech.
func MeasureSilences(pcm []byte, p RoughCutPolicy) ([]CutRange, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	if len(pcm) == 0 || len(pcm)%2 != 0 || len(pcm) > 64<<20 {
		return nil, errors.New("invalid normalized PCM")
	}
	const window = 320
	threshold := math.Pow(10, p.NoiseDB/20)
	ranges := []CutRange{}
	start := int64(-1)
	closeRange := func(end int64) {
		if start >= 0 && end-start >= p.MinSilenceMS {
			ranges = append(ranges, CutRange{StartMS: start, EndMS: end})
		}
		start = -1
	}
	for i := 0; i+window <= len(pcm); i += window {
		var sum float64
		for j := i; j < i+window; j += 2 {
			x := float64(int16(binary.LittleEndian.Uint16(pcm[j:j+2]))) / 32768
			sum += x * x
		}
		t := int64(i/window) * 10
		if math.Sqrt(sum/160) <= threshold {
			if start < 0 {
				start = t
			}
		} else {
			closeRange(t)
		}
	}
	closeRange(int64(len(pcm)/window) * 10)
	return ranges, nil
}

func overlap(a, b CutRange) bool {
	return a.StartMS < b.EndMS && b.StartMS < a.EndMS
}

// Generate review-only candidates. Acoustic silence is intersected with
// gaps in the original word ledger; a quiet word is still protected.
func RoughCutCandidates(tokens []CutToken, silences []CutRange, p RoughCutPolicy, duration int64) ([]CutCandidate, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	out := []CutCandidate{}
	add := func(c CutCandidate) {
		c.ID = fmt.Sprintf("cut-%04d", len(out)+1)
		out = append(out, c)
	}
	for _, s := range silences {
		if s.StartMS < 0 || s.EndMS > duration || s.EndMS <= s.StartMS {
			return nil, errors.New("invalid measured silence interval")
		}
		// Preserve head/tail silence; a caller may want lead-in or fade-out.
		i := sort.Search(len(tokens), func(i int) bool { return tokens[i].EndMS > s.StartMS })
		start := s.StartMS
		for j := i; j <= len(tokens); j++ {
			end := s.EndMS
			if j < len(tokens) {
				end = min(end, tokens[j].StartMS-p.GuardMS)
			}
			if j > 0 {
				start = max(start, tokens[j-1].EndMS+p.GuardMS)
			}
			if j > 0 && j < len(tokens) && end-start >= p.MinSilenceMS {
				keep := p.PauseMS
				if end-start >= 2000 {
					keep = p.LongPauseMS
				}
				a, b := start+keep/2, end-(keep-keep/2)
				if b-a >= 100 {
					add(CutCandidate{Kind: "pause", Range: CutRange{a, b},
						Reason: "Measured quiet interval between protected speech tokens; retain a pause."})
				}
			}
			if j == len(tokens) || tokens[j].StartMS >= s.EndMS {
				break
			}
			start = max(start, tokens[j].EndMS+p.GuardMS)
		}
	}

	type utterance struct {
		first, last int
		text        []rune
	}
	var phrases []utterance
	for i := 0; i < len(tokens); {
		j := i + 1
		var b strings.Builder
		b.WriteString(tokens[i].Text)
		for j < len(tokens) && tokens[j].Segment == tokens[i].Segment {
			b.WriteString(tokens[j].Text)
			j++
		}
		phrases = append(phrases, utterance{i, j - 1, []rune(normalizedSpeech(b.String()))})
		i = j
	}
	for i, a := range phrases {
		if len(a.text) < 4 || len(a.text) > 80 {
			continue
		}
		if tokens[a.last].EndMS-tokens[a.first].StartMS < int64(len(a.text))*60 {
			continue
		}
		// Choose at most one nearby comparison per earlier utterance.
		best, bestScore := -1, 0.0
		for j := i + 1; j < min(i+5, len(phrases)); j++ {
			b := phrases[j]
			gap := tokens[b.first].StartMS - tokens[a.last].EndMS
			if gap > 15000 {
				break
			}
			if gap < 0 || len(b.text) < 4 || len(b.text) > 120 ||
				tokens[b.last].EndMS-tokens[b.first].StartMS < int64(len(b.text))*60 {
				continue
			}
			score := retakeSimilarity(a.text, b.text)
			if score >= 0.78 && score > bestScore {
				best, bestScore = j, score
			}
		}
		if best < 0 {
			continue
		}
		b := phrases[best]
		c := CutCandidate{Kind: "retake", Range: CutRange{tokens[a.first].StartMS, tokens[a.last].EndMS},
			Reason: fmt.Sprintf("Nearby utterance similarity %.2f; review whether the earlier take is genuinely superseded.", bestScore)}
		for k := a.first; k <= a.last; k++ {
			c.Tokens = append(c.Tokens, k)
		}
		for k := b.first; k <= b.last; k++ {
			c.Compare = append(c.Compare, k)
		}
		add(c)
	}
	for _, phrase := range phrases {
		if len(phrase.text) == 0 || len(phrase.text) > 24 {
			continue
		}
		// A lexically suspected filler or abandoned fragment is never
		// permission to delete. Full original token intervals are retained.
		kind := suspectFragment(string(phrase.text))
		if kind == "" {
			continue
		}
		c := CutCandidate{Kind: kind, Range: CutRange{tokens[phrase.first].StartMS, tokens[phrase.last].EndMS},
			Reason: "Possible standalone filler or false start; preserve if it has meaning in context."}
		for k := phrase.first; k <= phrase.last; k++ {
			c.Tokens = append(c.Tokens, k)
		}
		add(c)
	}
	if len(out) > 512 {
		return nil, errors.New("candidate count exceeds review budget")
	}
	if p.RecallRetakeSequences {
		return recallAdjacentRetakes(tokens, out)
	}
	return out, nil
}

func RoughCutSource(ctx context.Context, path string, tools FFmpegToolchain) (Source, error) {
	var source Source
	hash, size, err := hashSource(path, defaultMaxSource)
	if err != nil {
		return source, err
	}
	info, err := tools.Probe(ctx, path)
	if err != nil {
		return source, err
	}
	duration := int64(math.Ceil(float64(info.Duration) / float64(time.Millisecond)))
	if !info.HasAudio || duration <= 0 || duration > roughCutMaxDuration {
		return source, errors.New("rough cut requires audio and video, up to 30 minutes")
	}
	return Source{URI: "source://video/" + hash, SHA256: hash, SizeBytes: size, DurationMS: duration,
		Width: info.Width, Height: info.Height, FrameRate: info.FrameRate, RateText: info.RateText, Format: info.Format, HasAudio: true}, nil
}

func PlanRoughCut(ctx context.Context, path string, tools FFmpegToolchain, s Speech, ref artifact.Ref, p RoughCutPolicy) (RoughCutPlan, error) {
	var plan RoughCutPlan
	if ref.Validate() != nil {
		return plan, errors.New("invalid transcript artifact reference")
	}
	source, err := RoughCutSource(ctx, path, tools)
	if err != nil {
		return plan, err
	}
	tokens, err := CutTokens(s, source)
	if err != nil {
		return plan, err
	}
	if err := p.validate(); err != nil {
		return plan, err
	}
	ffmpeg, _ := tools.binaries()
	a, b, err := tools.Versions(ctx)
	if err != nil {
		return plan, err
	}
	raw, _, err := runProcess(ctx, ffmpeg, []string{"-protocol_whitelist", "file,pipe", "-hide_banner", "-loglevel", "error", "-nostdin",
		"-copyts", "-start_at_zero", "-i", path, "-map", "0:a:0", "-vn", "-af", "aresample=16000:async=1:first_pts=0",
		"-ac", "1", "-c:a", "pcm_s16le", "-f", "s16le", "-"}, 64<<20)
	if err != nil {
		return plan, err
	}
	decodedMS := int64(len(raw)) * 1000 / 32000
	if decodedMS < source.DurationMS-100 || decodedMS > source.DurationMS+100 {
		return plan, errors.New("decoded audio and source duration mismatch")
	}
	silences, err := MeasureSilences(raw, p)
	if err != nil {
		return plan, err
	}
	for i := range silences {
		silences[i].EndMS = min(silences[i].EndMS, source.DurationMS)
	}
	candidates, err := RoughCutCandidates(tokens, silences, p, source.DurationMS)
	if err != nil {
		return plan, err
	}
	refineQuietCandidates(raw, candidates, tokens, p)
	if p.RepairRetakeBoundaries {
		refineRetakeRepairs(raw, candidates, tokens, frameCeil(source.DurationMS))
	}
	after, size, err := hashSource(path, defaultMaxSource)
	if err != nil || after != source.SHA256 || size != source.SizeBytes {
		return plan, errors.New("source changed during rough cut analysis")
	}
	return RoughCutPlan{SchemaVersion: roughCutSchema, Source: source, Transcript: ref,
		ToolVersions: ToolVersions{FFmpeg: a, FFprobe: b}, Policy: p, Tokens: tokens, Silences: silences, Candidates: candidates,
		Limitations: []string{"All candidates require explicit approval. Acoustic quiet and lexical candidates are not semantic verification.",
			"Word timing is estimated by the ASR provider. No character interpolation or automatic content deletion.",
			"Thresholds are initial engineering defaults, not learned personal preferences."}}, nil
}

type CutApproval struct {
	Plan           artifact.Ref  `json:"plan"`
	IDs            []string      `json:"approved_candidate_ids"`
	RuntimePolicy  *artifact.Ref `json:"runtime_policy,omitempty"`
	RuntimeCatalog *artifact.Ref `json:"runtime_catalog,omitempty"`
}

type FrameRange struct {
	Start int64 `json:"start_frame"`
	End   int64 `json:"end_frame"`
}

type SampleRange struct {
	Start int64 `json:"start_sample"`
	End   int64 `json:"end_sample"`
}

type TimelineSpan struct {
	AudioSource *SampleRange `json:"source_audio_48000,omitempty"`
	Source      FrameRange   `json:"source_frames"`
	Output      FrameRange   `json:"output_frames"`
}

type RoughCutEDL struct {
	DeleteAudio  []SampleRange  `json:"delete_audio_48000,omitempty"`
	FPS          int64          `json:"fps"`
	SourceFrames int64          `json:"source_frames"`
	Delete       []FrameRange   `json:"delete_frames"`
	Keep         []TimelineSpan `json:"keep_map"`
	DeletedWords []int          `json:"deleted_word_indices"`
	OutputFrames int64          `json:"output_frames"`
}

func frameFloor(ms int64) int64 { return ms * roughCutFPS / 1000 }
func frameCeil(ms int64) int64  { return (ms*roughCutFPS + 999) / 1000 }

// Convert content approval to frame-grid cuts. Pause cuts round inward;
// retakes round outward only if every other word remains intact.
var errFrameClipsRetained = errors.New("frame quantization would clip a retained word")

func BuildRoughCutEDL(plan RoughCutPlan, ids []string) (RoughCutEDL, error) {
	out, err := buildFrameRoughCutEDL(plan, ids)
	if errors.Is(err, errFrameClipsRetained) && plan.SourceReview != nil && plan.Policy.RepairRetakeBoundaries {
		out, err = buildSampleRoughCutEDL(plan, ids)
	}
	if err == nil && plan.Tail != nil {
		return applySourceTail(plan, out)
	}
	return out, err
}
func buildFrameRoughCutEDL(plan RoughCutPlan, ids []string) (RoughCutEDL, error) {
	out := RoughCutEDL{FPS: roughCutFPS, SourceFrames: frameCeil(plan.Source.DurationMS), Delete: []FrameRange{}, Keep: []TimelineSpan{}, DeletedWords: []int{}}
	if plan.SchemaVersion != roughCutSchema || plan.Source.DurationMS <= 0 || plan.Source.DurationMS > roughCutMaxDuration || len(ids) > 128 {
		return out, errors.New("invalid rough cut plan or approval budget")
	}
	byID := map[string]CutCandidate{}
	for _, candidate := range plan.Candidates {
		byID[candidate.ID] = candidate
	}
	seen, deleted := map[string]bool{}, map[int]bool{}
	// These exceptions apply only to deleted edge tokens; retained token coverage is unchanged.
	repairedStart, repairedEnd := map[int]int64{}, map[int]int64{}
	for _, id := range ids {
		c, ok := byID[id]
		if !ok || seen[id] {
			return out, errors.New("unknown or duplicate approved candidate")
		}
		seen[id] = true
		a, b := frameCeil(c.Range.StartMS), frameFloor(c.Range.EndMS)
		if c.Kind == "retake" || c.Kind == "semantic_retake" || c.Kind == "filler" || c.Kind == "fragment" {
			a, b = frameFloor(c.Range.StartMS), frameCeil(c.Range.EndMS)
			for _, index := range c.Tokens {
				if index < 0 || index >= len(plan.Tokens) {
					return out, errors.New("invalid deleted word index")
				}
				deleted[index] = true
			}
		} else if c.Kind != "pause" {
			return out, errors.New("unknown cut kind")
		}
		if c.AcousticFrames != nil {
			if !plan.Policy.RepairRetakeBoundaries || !validRetakeRepair(c, plan.Tokens, out.SourceFrames) {
				return out, errors.New("invalid acoustic retake repair")
			}
			a, b = c.AcousticFrames.Start, c.AcousticFrames.End
			first, last := c.Tokens[0], c.Tokens[len(c.Tokens)-1]
			if a > frameFloor(plan.Tokens[first].StartMS) {
				if _, exists := repairedStart[first]; exists {
					return out, errors.New("conflicting retake boundary repairs")
				}
				repairedStart[first] = a
			}
			if b < frameCeil(plan.Tokens[last].EndMS) {
				if _, exists := repairedEnd[last]; exists {
					return out, errors.New("conflicting retake boundary repairs")
				}
				repairedEnd[last] = b
			}
		}
		if a < 0 || b > out.SourceFrames || b-a < 1 {
			return out, errors.New("cut has no valid frame interval")
		}
		out.Delete = append(out.Delete, FrameRange{Start: a, End: b})
	}
	// Do not allow an approved retake to delete every occurrence of its text.
	// A later retake may be removed only if its own comparison survives.
	for _, id := range ids {
		c := byID[id]
		if c.Kind != "retake" && c.Kind != "semantic_retake" {
			continue
		}
		for _, index := range c.Compare {
			if deleted[index] {
				return out, errors.New("retake comparison also selected for deletion; review conflicting candidates")
			}
		}
	}
	sort.Slice(out.Delete, func(i, j int) bool { return out.Delete[i].Start < out.Delete[j].Start })
	merged := out.Delete[:0]
	for _, r := range out.Delete {
		if len(merged) != 0 && r.Start <= merged[len(merged)-1].End {
			merged[len(merged)-1].End = max(merged[len(merged)-1].End, r.End)
		} else {
			merged = append(merged, r)
		}
	}
	out.Delete = merged
	// On the same rational clock, ensure every token is wholly retained or
	// wholly removed. Never accept clipping a retained syllable.
	j := 0
	for i, token := range plan.Tokens {
		a, b := frameFloor(token.StartMS), frameCeil(token.EndMS)
		if deleted[i] {
			if x, ok := repairedStart[i]; ok {
				a = x
			}
			if x, ok := repairedEnd[i]; ok {
				b = x
			}
			if a >= b {
				return out, errors.New("empty repaired token interval")
			}
		}
		for j < len(merged) && merged[j].End <= a {
			j++
		}
		touched := j < len(merged) && merged[j].Start < b
		if deleted[i] {
			if !touched || merged[j].Start > a || merged[j].End < b {
				return out, errors.New("approved word is only partly removed")
			}
			out.DeletedWords = append(out.DeletedWords, i)
		} else if touched {
			return out, errFrameClipsRetained
		}
	}
	if len(out.DeletedWords) == len(plan.Tokens) {
		return out, errors.New("cannot delete all speech")
	}
	var cursor int64
	addKeep := func(a, b int64) {
		if a < b {
			out.Keep = append(out.Keep, TimelineSpan{Source: FrameRange{a, b}, Output: FrameRange{out.OutputFrames, out.OutputFrames + b - a}})
			out.OutputFrames += b - a
		}
	}
	for _, r := range merged {
		addKeep(cursor, r.Start)
		cursor = r.End
	}
	addKeep(cursor, out.SourceFrames)
	if out.OutputFrames < roughCutFPS || out.OutputFrames*4 < out.SourceFrames*3 {
		return out, errors.New("rough cut removes more than 25 percent or leaves under one second; split and review")
	}
	return out, nil
}
