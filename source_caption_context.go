package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/internal/captionorthography"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const sourceCaptionScriptSchema = "agentfactory.caption-reference-script/v1"

type sourceCaptionScriptSegment struct {
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Text    string `json:"text"`
}
type sourceCaptionScript struct {
	Schema          string                       `json:"schema"`
	SourceSHA       string                       `json:"source_sha256"`
	Provenance      string                       `json:"provenance"`
	WitnessVideoSHA string                       `json:"verified_excerpt_roughcut_sha256,omitempty"`
	WitnessSHA      string                       `json:"verified_excerpt_receipt_sha256,omitempty"`
	WitnessFile     string                       `json:"verified_excerpt_receipt_file,omitempty"`
	Witness         *artifact.Ref                `json:"verified_excerpt_receipt,omitempty"`
	Text            string                       `json:"text,omitempty"`
	Segments        []sourceCaptionScriptSegment `json:"segments,omitempty"`
}

func validateSourceCaptionScript(s sourceCaptionScript, source videoingest.Source) error {
	if s.Schema != sourceCaptionScriptSchema || s.SourceSHA != source.SHA256 || !validDecisionSHA256(s.SourceSHA) ||
		strings.TrimSpace(s.Provenance) == "" || len(s.Provenance) > 600 || !utf8.ValidString(s.Text) || len(s.Text) > 128<<10 ||
		len(s.Segments) > 1000 || len(s.Segments) == 0 && strings.TrimSpace(s.Text) == "" {
		return errors.New("invalid or unrelated authorized original caption script")
	}
	if (s.WitnessVideoSHA == "") != (s.WitnessSHA == "") || s.WitnessVideoSHA != "" && (len(s.Segments) == 0 || !validDecisionSHA256(s.WitnessVideoSHA) || !validDecisionSHA256(s.WitnessSHA)) {
		return errors.New("verified excerpt requires exact same-cut witness and timed segments")
	}
	n := 0
	var last int64
	for _, v := range s.Segments {
		n += len(v.Text)
		if v.StartMS < last || v.EndMS <= v.StartMS || v.EndMS > source.DurationMS || !utf8.ValidString(v.Text) ||
			strings.TrimSpace(v.Text) == "" || len(v.Text) > 2048 || n > 128<<10 {
			return errors.New("invalid authorized script segment or original time")
		}
		last = v.EndMS
	}
	return nil
}

func loadOperatorSourceCaptionScript(ctx context.Context, store artifact.Store, path string, source videoingest.Source) (*artifact.Ref, error) {
	if path == "" {
		return nil, nil
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("authorized caption script requires an absolute local path")
	}
	var s sourceCaptionScript
	if err := decodeCutFile(path, &s); err != nil {
		return nil, err
	}
	if err := validateSourceCaptionScript(s, source); err != nil {
		return nil, err
	}
	if s.Witness != nil {
		return nil, errors.New("operator caption input cannot supply a CAS receipt")
	}
	if s.WitnessSHA != "" {
		name := s.WitnessFile
		if name == "" {
			name = "caption-native-proof.json"
		} // existing runtime proof basename
		if name != filepath.Base(name) || filepath.Ext(name) != ".json" {
			return nil, errors.New("caption witness must be a sibling JSON receipt")
		}
		receiptPath, err := containedMediaPath(filepath.Dir(path), name)
		if err != nil {
			return nil, err
		}
		raw, err := readDecision(receiptPath)
		if err != nil || verifyCaptionWitness(raw, s) != nil {
			return nil, errors.New("verified excerpt does not have its exact archived audio receipt")
		}
		ref, err := store.Put(ctx, bytes.NewReader(raw), "application/json")
		if err != nil {
			return nil, err
		}
		s.Witness = &ref
		s.WitnessFile = ""
	} else if s.WitnessFile != "" {
		return nil, errors.New("unexpected caption witness file")
	}
	ref, err := saveJSON(ctx, store, s)
	if err != nil {
		return nil, err
	}
	return &ref, nil
}

func captionScriptFromRef(ctx context.Context, store artifact.Store, ref *artifact.Ref, source videoingest.Source) (*sourceCaptionScript, error) {
	if ref == nil {
		return nil, nil
	}
	s, err := artifact.ReadJSON[sourceCaptionScript](ctx, store, *ref, maxArtifact)
	if err != nil {
		return nil, err
	}
	if err := validateSourceCaptionScript(s, source); err != nil {
		return nil, err
	}
	if s.WitnessSHA != "" {
		if s.Witness == nil || s.Witness.SHA256 != s.WitnessSHA || s.WitnessFile != "" {
			return nil, errors.New("verified caption proof is missing")
		}
		raw, err := readProductionBlob(ctx, store, *s.Witness, 256<<10)
		if err != nil {
			return nil, err
		}
		if err := verifyCaptionWitness(raw, s); err != nil {
			return nil, err
		}
	} else if s.Witness != nil || s.WitnessFile != "" {
		return nil, errors.New("unexpected caption witness without identity")
	}
	return &s, nil
}

// Caption witness bytes come from a local operator-approved archive. Its
// source, actual roughcut, recognition excerpt and measured clock all match.
var archivedCaptionSpan = regexp.MustCompile(`^([0-9]+\.[0-9]{3})[–-]([0-9]+\.[0-9]{3}) seconds; in-cue local ASR: (.+)$`)

func verifyCaptionWitness(raw []byte, s sourceCaptionScript) error {
	if digest(raw) != s.WitnessSHA {
		return errors.New("archived caption proof digest differs")
	}
	var p struct {
		Source   string `json:"source_sha256"`
		Roughcut string `json:"roughcut_sha256"`
		Period   string `json:"period_corroboration"`
	}
	// Production receipts include unrelated audit fields; the full exact bytes
	// are pinned before consuming only these archived audio witness fields.
	if err := json.Unmarshal(raw, &p); err != nil || p.Source != s.SourceSHA || p.Roughcut != s.WitnessVideoSHA || len(s.Segments) != 1 {
		return errors.New("archived caption proof names different original or roughcut")
	}
	m := archivedCaptionSpan.FindStringSubmatch(p.Period)
	if len(m) != 4 {
		return errors.New("archived caption proof lacks an exact measured cue")
	}
	start, err := strconv.ParseInt(strings.ReplaceAll(m[1], ".", ""), 10, 64)
	if err != nil {
		return err
	}
	end, err := strconv.ParseInt(strings.ReplaceAll(m[2], ".", ""), 10, 64)
	if err != nil {
		return err
	}
	q := s.Segments[0]
	if q.StartMS != start || q.EndMS != end || scriptCanonical(q.Text) != scriptCanonical(m[3]) {
		return errors.New("archived proof text or time does not match the proposed excerpt")
	}
	return nil
}

func editEnd(e sourceCaptionEdit) int {
	if e.Last != nil {
		return *e.Last
	}
	return e.ID
}
func captionWordText(tokens []videoingest.CutToken) string {
	var b strings.Builder
	for _, t := range tokens {
		b.WriteString(t.Text)
	}
	return b.String()
}
func captionParagraph(tokens []videoingest.CutToken, id int) (int, int) {
	l, r := id, id+1
	for l > 0 && tokens[l-1].Segment == tokens[id].Segment {
		l--
	}
	for r < len(tokens) && tokens[r].Segment == tokens[id].Segment {
		r++
	}
	return l, r
}

func captionProtectedRunes(s string) string {
	var b strings.Builder
	for _, c := range s {
		if strings.ContainsRune("不未非无否没别莫正负内外东南西北增减涨跌多少高低前后上下大小男女甲乙", c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func supportedGenericAI(before, after, paragraph string) bool {
	if before != "aa" || after != "ai" {
		return false
	}
	n := 0
	for _, term := range []string{"人工智能", "大模型", "算力", "训练", "推理", "神经网络"} {
		if strings.Contains(paragraph, term) {
			n++
		}
	}
	return n >= 2
}

// Contextual repairs are editorial assertions, not acoustic measurements.
// Deterministic guards deny changes to quantities/polarity/recognized metrics
// and limit non-script repairs to short ordinary Chinese expressions or AI
// when the paragraph independently supplies multiple domain markers.
func contextualSourceCaptionEdit(tokens []videoingest.CutToken, e sourceCaptionEdit) bool {
	i, j := captionParagraph(tokens, e.ID)
	if editEnd(e) >= j || strings.TrimSpace(e.Reason) == "" || len(e.Reason) > captionReasonMaxBytes {
		return false
	}
	l, r := max(i, e.ID-4), min(j, editEnd(e)+5)
	before := automationText(captionWordText(tokens[l:r]))
	after := automationText(captionWordText(tokens[l:e.ID]) + e.After + captionWordText(tokens[editEnd(e)+1:r]))
	a, b := automationText(e.Before), automationText(e.After)
	if a == "" || b == "" || utf8.RuneCountInString(a) > 14 || utf8.RuneCountInString(b) > 14 {
		return false
	}
	if !amountsAgree(before, after) || captionProtectedRunes(a) != captionProtectedRunes(b) ||
		namedCaptionContext.MatchString(automationText(captionWordText(tokens[max(i, e.ID-1):min(j, editEnd(e)+2)]))) ||
		namedCaptionContext.MatchString(b) {
		return false
	}
	paragraph := automationText(captionWordText(tokens[i:j]))
	if supportedGenericAI(a, b, paragraph) || a == "aa" && b == "ai" && strings.Contains(paragraph, "aa算力") &&
		supportedGenericAI(a, b, automationText(captionWordText(tokens[max(0, e.ID-160):j]))) {
		return true
	}
	if !sameCriticalCaption(before, after) {
		return false
	}
	// Initials/tickers never become arbitrary entities; only the separately
	// guarded generic technical acronym above may be repaired contextually.
	for _, s := range []string{a, b} {
		for _, q := range s {
			if !unicode.Is(unicode.Han, q) {
				return false
			}
		}
	}
	if boundedPhoneticCaptionRepair(a, b) {
		return true
	}
	// For lexical repairs well beyond acoustically similar glyphs, use a
	// tightly scoped ordinary concept with independent context on both sides.
	// Neither class admits a new proper name, code, financial label or value.
	context := automationText(captionWordText(tokens[max(0, i-18):min(len(tokens), j+20)]))
	if b == "硬盘" && strings.Contains(context, "数据中心") && strings.Contains(context, "闪存") {
		return true
	}
	if b == "晶圆厂" && strings.Contains(context, "芯片") && strings.Contains(context, "资本开支") {
		return true
	}
	return false
}

func boundedPhoneticCaptionRepair(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) != len(y) {
		return false
	}
	changed := 0
	for i, c := range x {
		if c != y[i] {
			changed++
			if changed > 2 || !captionorthography.SameMandarinReading(c, y[i]) {
				return false
			}
		}
	}
	return changed > 0
}

func scriptCanonical(s string) string {
	return automationText(strings.ReplaceAll(strings.ReplaceAll(s, "，", ","), "：", ":"))
}

// A protected edit does not become evidence by echoing a script quote. The
// entire corrected paragraph must match its independently time-bound authored
// paragraph, including quantities, currency, sign and neighboring words.
func verifyScriptCaptionParagraph(tokens []videoingest.CutToken, id int, edits map[int]string, s *sourceCaptionScript) error {
	if s == nil {
		return errors.New("protected subtitle change requires an authorized recording script")
	}
	l, r := captionParagraph(tokens, id)
	var out strings.Builder
	for i := l; i < r; i++ {
		if v, ok := edits[i]; ok {
			out.WriteString(v)
		} else {
			out.WriteString(tokens[i].Text)
		}
	}
	want := scriptCanonical(out.String())
	if want == "" {
		return errors.New("empty authored subtitle paragraph")
	}
	if len(s.Segments) > 0 {
		a, b := tokens[l].StartMS, tokens[r-1].EndMS
		matches := 0
		tolerance := int64(750)
		if s.WitnessVideoSHA != "" {
			tolerance = 240
		}
		for _, v := range s.Segments {
			if absCaptionMS(a-v.StartMS) <= tolerance && absCaptionMS(b-v.EndMS) <= tolerance && scriptCanonical(v.Text) == want {
				matches++
			}
		}
		if matches == 1 {
			return nil
		}
		return fmt.Errorf("source words %d..%d: correction does not match one authorized script paragraph on the original clock", l, r-1)
	}
	// Without script timestamps, require a unique paragraph and unchanged
	// source words at both ends, not just a number copied from a different line.
	first, last := scriptCanonical(tokens[l].Text), scriptCanonical(tokens[r-1].Text)
	if utf8.RuneCountInString(want) >= 12 && first != "" && last != "" &&
		strings.HasPrefix(want, first) && strings.HasSuffix(want, last) &&
		strings.Count(scriptCanonical(s.Text), want) == 1 && !slices.Contains([]string{"的", "了", "吗", "是", "有"}, first) {
		return nil
	}
	return fmt.Errorf("source words %d..%d: untimed script lacks a unique whole-source paragraph with unchanged anchors", l, r-1)
}
func absCaptionMS(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
