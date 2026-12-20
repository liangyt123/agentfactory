package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxSource = 8 << 20

type Word struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}
type Object struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Locator string `json:"locator"`
	Text    string `json:"text"`
	Words   []Word `json:"words,omitempty"`
}
type Inventory struct {
	Sources map[string]string `json:"source_sha256"`
	Objects []Object          `json:"objects"`
}
type Segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
	Words []Word  `json:"words,omitempty"`
}
type Transcript struct {
	Segments []Segment `json:"segments"`
}
type PreservedDetail struct {
	Kind     string     `json:"kind"`
	Text     string     `json:"text"`
	Evidence []Evidence `json:"evidence"`
}
type Claim struct {
	ID               string            `json:"id"`
	Statement        string            `json:"statement"`
	Origin           string            `json:"origin"`
	Evidence         []Evidence        `json:"evidence"`
	PreservedDetails []PreservedDetail `json:"preserved_details,omitempty"`
}
type Evidence struct {
	ObjectID string `json:"object_id"`
	Quote    string `json:"quote"`
}
type Disposition struct {
	ObjectID string `json:"object_id"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
}
type Candidate struct {
	Claims   []Claim       `json:"claims"`
	Coverage []Disposition `json:"coverage"`
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func readSource(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSource+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSource || !utf8.Valid(b) {
		return nil, errors.New("invalid or oversized UTF-8 source")
	}
	return b, nil
}

var stamp = regexp.MustCompile(`^([0-9]{2,}):([0-5][0-9]):([0-5][0-9]),([0-9]{3})$`)
var preservationSignal = regexp.MustCompile(`(?i)(碰撞|錨點|锚点|數量|数量|速度|幀|帧|半徑|半径|尺寸|範圍|范围|比例|閾值|阈值|距離|距离|時間|时间|間隔|间隔|攻擊|攻击|冷卻|冷却|數值|数值|配置|參數|参数|調整|调整|優化|优化|偏移|形狀|形状|圓形|圆形|矩形|無碰撞|无碰撞|地圖|地图|無縫|无缝|行走圖|行走图|八方位|素材|陰影|阴影|描邊|描边|姿勢|姿势|動畫|动画|格子|網格|网格|戰鬥|战斗|特效|煙霧|烟雾|光效|灰塵|灰尘|anchor|collision|radius|speed|frame|cooldown|offset|parameter|tuning|sprite|shadow|seamless|tilemap|vfx)`)

func millis(s string) (int64, error) {
	m := stamp.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("invalid timestamp %q", s)
	}
	h, e := strconv.ParseInt(m[1], 10, 32)
	if e != nil {
		return 0, e
	}
	n, _ := strconv.ParseInt(m[2], 10, 64)
	sec, _ := strconv.ParseInt(m[3], 10, 64)
	ms, _ := strconv.ParseInt(m[4], 10, 64)
	return ((h*60+n)*60+sec)*1000 + ms, nil
}
func parseSRT(b []byte) ([]Segment, error) {
	s := strings.TrimPrefix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\ufeff")
	blocks := regexp.MustCompile(`\n[ \t]*\n+`).Split(strings.TrimSpace(s), -1)
	out := make([]Segment, 0, len(blocks))
	var last int64
	for i, block := range blocks {
		lines := strings.Split(block, "\n")
		if len(lines) < 3 || strings.TrimSpace(lines[0]) != strconv.Itoa(i+1) {
			return nil, fmt.Errorf("invalid SRT cue %d", i+1)
		}
		times := strings.Split(lines[1], " --> ")
		if len(times) != 2 {
			return nil, fmt.Errorf("invalid cue range %d", i+1)
		}
		a, e := millis(times[0])
		if e != nil {
			return nil, e
		}
		z, e := millis(times[1])
		if e != nil {
			return nil, e
		}
		if a < last || z <= a {
			return nil, fmt.Errorf("overlap or invalid range at cue %d", i+1)
		}
		last = z
		out = append(out, Segment{Start: float64(a) / 1000, End: float64(z) / 1000, Text: strings.Join(lines[2:], "\n")})
	}
	return out, nil
}

// URL references are lexical inventory entries, not downloaded or trusted assets.
var urlPattern = regexp.MustCompile(`https?://[^\s<>"\x27)\]]+`)

func validateWordAlignment(segment Segment) error {
	if len(segment.Words) == 0 {
		return nil
	}
	lastStart, lastEnd := segment.Start, segment.Start
	for i, word := range segment.Words {
		if strings.TrimSpace(word.Text) == "" || word.End <= word.Start ||
			word.Start < segment.Start-0.05 || word.End > segment.End+0.05 ||
			(i > 0 && (word.Start < lastStart || word.End < lastEnd)) {
			return fmt.Errorf("invalid word alignment at segment %.3f-%.3f word %d", segment.Start, segment.End, i+1)
		}
		lastStart, lastEnd = word.Start, word.End
	}
	return nil
}

func sameObject(a, b Object) bool {
	if a.ID != b.ID || a.Kind != b.Kind || a.Locator != b.Locator || a.Text != b.Text || len(a.Words) != len(b.Words) {
		return false
	}
	for i := range a.Words {
		if a.Words[i] != b.Words[i] {
			return false
		}
	}
	return true
}

func inventory(srt, transcript, doc []byte) (Inventory, error) {
	inv := Inventory{Sources: map[string]string{}}
	add := func(source, kind, loc, text string, words []Word) {
		object := Object{
			ID:   digest([]byte(inv.Sources[source] + "\x00" + source + "\x00" + kind + "\x00" + loc)),
			Kind: kind, Locator: source + ":" + loc, Text: text,
		}
		if len(words) > 0 {
			object.Words = append([]Word(nil), words...)
		}
		inv.Objects = append(inv.Objects, object)
	}
	if (len(srt) == 0) != (len(transcript) == 0) {
		return inv, errors.New("SRT and JSON must be supplied together")
	}
	if len(srt) > 0 {
		inv.Sources["srt"] = digest(srt)
		inv.Sources["json"] = digest(transcript)
		cues, e := parseSRT(srt)
		if e != nil {
			return inv, e
		}
		var tr Transcript
		if e = json.Unmarshal(transcript, &tr); e != nil {
			return inv, e
		}
		if len(cues) != len(tr.Segments) {
			return inv, errors.New("subtitle count mismatch")
		}
		for i, c := range cues {
			j := tr.Segments[i]
			if c.Start != j.Start || c.End != j.End || c.Text != j.Text {
				return inv, fmt.Errorf("SRT/JSON mismatch at cue %d", i+1)
			}
			if e := validateWordAlignment(j); e != nil {
				return inv, e
			}
			add("srt", "cue", fmt.Sprintf("%d@%.3f-%.3f", i+1, c.Start, c.End), c.Text, j.Words)
		}
	}
	if len(doc) > 0 {
		inv.Sources["document"] = digest(doc)
		for i, line := range strings.Split(string(doc), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			loc := strconv.Itoa(i + 1)
			kind := "line"
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				kind = "heading"
			}
			add("document", kind, loc, line, nil)
			for _, m := range urlPattern.FindAllStringIndex(line, -1) {
				add("document", "url", fmt.Sprintf("%s:%d", loc, m[0]), line[m[0]:m[1]], nil)
			}
		}
	}
	if len(inv.Objects) == 0 {
		return inv, errors.New("no source objects")
	}
	return inv, nil
}

// check validates bookkeeping only. It cannot certify meaning or experiments.
func check(inv Inventory, c Candidate) error {
	objects := map[string]string{}
	for _, o := range inv.Objects {
		objects[o.ID] = o.Text
	}
	covered := map[string]bool{}
	ids := map[string]bool{}
	linked := map[string]bool{}
	preserved := map[string]bool{}
	for _, claim := range c.Claims {
		if strings.TrimSpace(claim.ID) == "" || ids[claim.ID] || strings.TrimSpace(claim.Statement) == "" {
			return errors.New("invalid or duplicate claim")
		}
		ids[claim.ID] = true
		switch claim.Origin {
		case "source", "inferred", "unknown":
		default:
			return errors.New("invalid origin")
		}
		if claim.Origin == "source" && len(claim.Evidence) == 0 {
			return errors.New("source claim lacks evidence")
		}
		for _, e := range claim.Evidence {
			t, ok := objects[e.ObjectID]
			if !ok || strings.TrimSpace(e.Quote) == "" || !strings.Contains(t, e.Quote) {
				return errors.New("invalid evidence quote")
			}
			linked[e.ObjectID] = true
		}
		for _, detail := range claim.PreservedDetails {
			switch detail.Kind {
			case "parameter", "condition", "sequence", "exception", "observed_result", "asset", "interaction", "other":
			default:
				return errors.New("invalid preserved detail kind")
			}
			if strings.TrimSpace(detail.Text) == "" || len(detail.Evidence) == 0 {
				return errors.New("preserved detail requires exact source evidence")
			}
			for _, e := range detail.Evidence {
				t, ok := objects[e.ObjectID]
				if !ok || strings.TrimSpace(e.Quote) == "" || !strings.Contains(t, e.Quote) || !strings.Contains(e.Quote, detail.Text) {
					return errors.New("preserved detail does not match an exact source quote")
				}
				preserved[e.ObjectID] = true
			}
		}
	}
	for _, d := range c.Coverage {
		if _, ok := objects[d.ObjectID]; !ok || covered[d.ObjectID] {
			return errors.New("unknown or duplicate coverage object")
		}
		covered[d.ObjectID] = true
		switch d.Status {
		case "extracted":
			if !linked[d.ObjectID] {
				return errors.New("extracted object has no claim evidence")
			}
			if preservationSignal.MatchString(objects[d.ObjectID]) && !preserved[d.ObjectID] {
				return errors.New("tuning-sensitive source object lacks an exact preserved detail")
			}
		case "irrelevant", "conflict", "unknown":
			if strings.TrimSpace(d.Reason) == "" {
				return errors.New("coverage reason required")
			}
			if d.Status == "irrelevant" && preservationSignal.MatchString(objects[d.ObjectID]) {
				return errors.New("tuning-sensitive source object cannot be silently classified as irrelevant")
			}
		default:
			return errors.New("invalid coverage status")
		}
	}
	if len(covered) != len(objects) {
		return fmt.Errorf("coverage incomplete: %d/%d", len(covered), len(objects))
	}
	return nil
}
func run() error {
	return runArgs(os.Args[1:])
}

// runArgs wires the documented commands through one strict, testable CLI
// dispatcher. The helper flag registrars use flag.CommandLine, so install a
// fresh FlagSet for each invocation instead of mutating the process-global
// default set permanently.
func runArgs(args []string) error {
	if len(args) > 0 && args[0] == "video-skill-verify" {
		return runVideoSkillVerify(args[1:])
	}
	if len(args) > 0 && args[0] == "document-comparison-stage" {
		return runDocumentaryComparisonStage(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "decision-next" {
		return runDecisionNext(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "decision-submit" {
		return runDecisionSubmit(args[1:], os.Stdin)
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "finecut-assets-") {
		return runFineAssets(args[0], args[1:])
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "finecut-runtime-") {
		return runFineCutRuntime(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "rsi-meta-evolve" {
		return runRSIMetaEvolution(args[1:])
	}
	if len(args) > 0 && args[0] == "media-research" {
		return runMediaResearch(args[1:])
	}
	if len(args) > 0 && args[0] == "director-skill-monitor" {
		return runDirectorSkillMonitor(args[1:])
	}
	if len(args) > 0 && args[0] == "director-joint-cycle" {
		return runDirectorJoint(args[1:])
	}
	if len(args) > 0 && args[0] == "director-skill-cycle" {
		return runDirectorSkill(args[1:])
	}
	if len(args) > 0 && args[0] == "director-research-experiments" {
		return runDirectorResearchExperiments(args[1:])
	}
	if len(args) > 0 && args[0] == "director-route-evolve" {
		return runDirectorRouteEvolve(args[1:])
	}
	if len(args) > 0 && args[0] == "director-route-probe" {
		return runDirectorRouteProbe(args[1:])
	}
	if len(args) > 0 && args[0] == "director-mechanism-study" {
		return runDirectorMechanismStudy(args[1:])
	}
	if len(args) > 0 && args[0] == "director-artistic-review" {
		return runDirectorArtisticReview(args[1:])
	}
	if len(args) > 0 && args[0] == "director-quality-evolve" {
		return runDirectorQualityEvolution(args[1:])
	}
	if len(args) > 0 && args[0] == "director-evolve" {
		return runDirectorEvolution(args[1:])
	}
	if len(args) > 0 && args[0] == "director-cycle" {
		return runDirectorCycle(args[1:])
	}
	if len(args) > 0 && args[0] == "template-opening-fuse" {
		return runOpeningFusion(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-opening-evidence" {
		return runOpeningEvidence(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == directorOutlinePurpose {
		return runTemplateDirectorOutline(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-candidate-loop" {
		return runCandidateLoop(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-candidate-observe" {
		return runCandidateObserve(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-narrative-plan" {
		return runNarrativePlan(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-narrative-render-preview" {
		return runNarrativeRenderPreview(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "replica-comparison-bind" {
		return runReplicaComparisonBind(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "pattern-replay" {
		return runPatternReplay(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == privateCarryCommand {
		return runPrivateCarryCheck(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-editorial-preflight" {
		return runEditorialPreflight(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-card-render-preview" {
		return runTemplateCardPreview(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == verifiedAssetCommand {
		return runFirstOfficialCard(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-rule-add-evidence-study" {
		return runEvidenceStudy(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-rule-add-exhibit-timing" {
		return runTemplateExhibitTiming(args[1:], os.Stdout)
	}
	if len(args) > 0 && (args[0] == "template-rule-inspect" || args[0] == "template-workflow-skill" || args[0] == "template-rule-add-observations") {
		return runObservedRuleStore(args[0], args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-continuity-trial-render" {
		return runTemplateContinuityTrialRender(args[1:])
	}
	if len(args) > 0 && args[0] == "template-continuity-trial-fuse" {
		return runTemplateContinuityTrialFuse(args[1:])
	}
	if len(args) > 0 && args[0] == "template-continuity-trial-register" {
		return runTemplateContinuityTrialRegister(args[1:])
	}
	if len(args) > 0 && args[0] == "video-private-candidate-review" {
		return runPrivateCandidateReview(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "video-private-candidate-resume" {
		return runPrivateCandidateResume(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "video-aesthetic-trial" {
		return runLocalAestheticTrial(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-review-enroll" {
		return runTemplateReviewEnroll(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "template-rule-freeze" {
		return runTemplateFreeze(args[1:], os.Stdout)
	}
	if len(args) > 0 && (args[0] == "template-rule-analyze" || args[0] == "template-rule-register") {
		return runTemplateRules(args[0], args[1:])
	}
	if len(args) > 0 && (args[0] == "video-project-register" || args[0] == "template-rule-migrate-yaml") {
		return runVideoProjectStore(args[0], args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "video-frame-proof" {
		return runFrameProof(args[1:], os.Stdout)
	}
	if len(args) > 0 && args[0] == "video-produce" {
		if !containsHelpFlag(args[1:]) {
			if err := verifyH264FFmpeg(os.Getenv("AF_FFMPEG_BIN")); err != nil {
				return err
			}
		}
		return runVideoProduce(args[1:])
	}
	if len(args) > 0 && args[0] == "video-bgm-review" {
		return runVideoBGMReview(args[1:], os.Stdout)
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "hyperframes-") {
		return runHyperFrames(args[0], args[1:])
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "composition-") {
		return runComposition(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "roughcut-semantic" {
		return runRoughCutSemantic(args[1:])
	}
	if len(args) > 0 && strings.HasPrefix(args[0], "roughcut-runtime-") {
		return runRoughCutRuntime(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "roughcut-editor" {
		return runRoughCutEditor(args[1:])
	}
	if len(args) > 0 && (args[0] == "roughcut-feedback" || args[0] == "roughcut-preference-evaluate") {
		return runRoughCutFeedback(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "roughcut-prepare-window" {
		return runPrepareSourceWindow(args[1:])
	}
	if len(args) > 0 && args[0] == "roughcut-verify-attempt" {
		return runRoughcutAttemptVerify(args[1:])
	}
	if len(args) > 0 && args[0] == "roughcut-verify" {
		return runRoughCutVerify(args[1:])
	}
	if len(args) > 0 && args[0] == "roughcut-review" {
		return runRoughCutReview(args[1:])
	}
	if len(args) > 0 && (args[0] == "roughcut-plan" || args[0] == "roughcut-render") {
		return runRoughCut(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "video-alignment-review" {
		return runVideoAlignmentReview(args[1:])
	}
	if len(args) > 0 && (args[0] == "video-analyze" || args[0] == "video-template" || args[0] == "video-template-evaluate") {
		return runVideoAnalysis(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "video-timeline" {
		return runVideoTimeline(args[1:])
	}
	if len(args) > 0 && args[0] == "skill-runtime" {
		return runSkillRuntime(args[1:])
	}
	if len(args) > 0 && args[0] == "skill-compose" {
		return runSkillCompose(args[1:])
	}
	if len(args) > 0 && (args[0] == "skill-register" || args[0] == "skill-search" || args[0] == "skill-promote" || args[0] == "skill-rollback" || args[0] == "skill-reconcile") {
		return runSkillCatalog(args[0], args[1:])
	}
	if len(args) > 0 && (args[0] == "skill-experience" || args[0] == "skill-optimize") {
		return runSkillExperience(args[0], args[1:])
	}
	if len(args) > 0 && (args[0] == "production-capabilities" || args[0] == "production-execute") {
		return runProductionExecution(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "game-cycle" {
		return runGameCycle(args[1:])
	}
	if len(args) > 0 && args[0] == "game-verify" {
		return runGameVerify(args[1:])
	}
	if len(args) > 0 && (args[0] == "game-generate" || args[0] == "game-export") {
		return runGameGeneration(args[0], args[1:])
	}
	if len(args) > 0 && args[0] == "skill-evaluate" {
		return runSkillEvaluate(args[1:])
	}
	previous := flag.CommandLine
	fs := flag.NewFlagSet("agentfactory", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	flag.CommandLine = fs
	defer func() { flag.CommandLine = previous }()

	srt := fs.String("srt", "", "SRT subtitle file")
	transcript := fs.String("json", "", "matching timestamp JSON")
	doc := fs.String("doc", "", "Markdown source document")
	candidate := fs.String("candidate", "", "optional candidate JSON to validate")
	videoPath := fs.String("ingest-video", "", "local video file to hash and extract timestamped frames from")
	videoInterval := fs.Int64("video-interval-ms", 2500, "video frame sampling interval in milliseconds (250..60000)")
	videoMaxFrames := fs.Int("video-max-frames", 120, "maximum extracted frames (1..120)")
	ffmpeg := fs.String("ffmpeg", "ffmpeg", "ffmpeg executable")
	ffprobe := fs.String("ffprobe", "ffprobe", "ffprobe executable")

	learning := learningFlags()
	research := researchFlags()
	reviewResearchFrom := fs.String("review-research-from", "", "research report artifact reference JSON file")
	reviewMaxCalls := fs.Int("review-max-calls", 0, "maximum external evidence review model calls, 2..200")
	compileRecipeFrom := fs.String("compile-recipe-from", "", "learning report artifact reference JSON file")
	recipeReviewFrom := fs.String("recipe-review-from", "", "optional reviewed research artifact reference JSON file")
	recipePrevious := fs.String("recipe-previous", "", "optional previous Recipe artifact reference JSON file")
	productionFromRecipe := fs.String("production-from-recipe", "", "accepted Recipe artifact reference JSON file")
	productionRequest := fs.String("production-request", "", "new product request document")
	productionPlan := fs.Bool("production-plan", false, "preview production planning without model calls")
	produce := fs.Bool("produce", false, "authorize one model call to create a candidate production plan")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}

	type command struct {
		name string
		on   bool
	}
	commands := []command{
		{name: "video ingestion", on: *videoPath != ""},
		{name: "learning", on: learning.learn || learning.plan},
		{name: "research", on: research.from != "" || research.execute},
		{name: "research review", on: *reviewResearchFrom != ""},
		{name: "Recipe compilation", on: *compileRecipeFrom != ""},
		{name: "production", on: *productionFromRecipe != "" || *productionPlan || *produce},
	}
	selected := ""
	for _, item := range commands {
		if !item.on {
			continue
		}
		if selected != "" {
			return fmt.Errorf("choose exactly one command: %s and %s cannot be combined", selected, item.name)
		}
		selected = item.name
	}

	sourceFlagsUsed := *srt != "" || *transcript != "" || *doc != "" || *candidate != ""
	videoFlagsUsed := *videoPath != "" || *videoInterval != 2500 || *videoMaxFrames != 120 || *ffmpeg != "ffmpeg" || *ffprobe != "ffprobe"
	switch selected {
	case "video ingestion":
		if sourceFlagsUsed || learning.learn || learning.plan || learning.maxCalls != 0 || learning.videoReport != "" ||
			research.from != "" || research.execute || research.budget != 0 ||
			*reviewResearchFrom != "" || *reviewMaxCalls != 0 || *compileRecipeFrom != "" ||
			*recipeReviewFrom != "" || *recipePrevious != "" || *productionFromRecipe != "" ||
			*productionRequest != "" || *productionPlan || *produce {
			return errors.New("video ingestion accepts only -ingest-video, video sampling options and -artifacts")
		}
		return runVideoIngest(*videoPath, learning.artifactDir, *ffmpeg, *ffprobe, *videoInterval, *videoMaxFrames)

	case "learning":
		if *candidate != "" {
			return errors.New("-candidate is only valid for inventory validation")
		}
		if videoFlagsUsed || research.budget != 0 || *reviewResearchFrom != "" || *reviewMaxCalls != 0 ||
			*compileRecipeFrom != "" || *recipeReviewFrom != "" || *recipePrevious != "" ||
			*productionFromRecipe != "" || *productionRequest != "" || *productionPlan || *produce {
			return errors.New("learning mode accepts only source inputs, -learn or -learn-plan, -max-calls and -artifacts")
		}
		var data [3][]byte
		for i, path := range []string{*srt, *transcript, *doc} {
			if path == "" {
				continue
			}
			raw, err := readSource(path)
			if err != nil {
				return err
			}
			data[i] = raw
		}
		inv, err := inventory(data[0], data[1], data[2])
		if err != nil {
			return err
		}
		return learning.run(inv, data)

	case "research":
		if sourceFlagsUsed || videoFlagsUsed || learning.videoReport != "" || *reviewResearchFrom != "" || *compileRecipeFrom != "" ||
			*recipeReviewFrom != "" || *recipePrevious != "" || *productionFromRecipe != "" ||
			*productionRequest != "" || *productionPlan || *produce || learning.maxCalls != 0 || *reviewMaxCalls != 0 {
			return errors.New("research mode accepts only -research-from, -research, -research-max-calls and -artifacts")
		}
		return research.run(learning.artifactDir)

	case "research review":
		if sourceFlagsUsed || videoFlagsUsed || learning.videoReport != "" || research.from != "" || research.execute || research.budget != 0 ||
			*compileRecipeFrom != "" || *recipeReviewFrom != "" || *recipePrevious != "" ||
			*productionFromRecipe != "" || *productionRequest != "" || *productionPlan || *produce ||
			learning.learn || learning.plan || learning.maxCalls != 0 {
			return errors.New("research review mode accepts -review-research-from, -review-max-calls and -artifacts")
		}
		return runResearchReview(*reviewResearchFrom, learning.artifactDir, *reviewMaxCalls)

	case "Recipe compilation":
		if sourceFlagsUsed || videoFlagsUsed || learning.videoReport != "" || research.from != "" || research.execute || research.budget != 0 ||
			*reviewResearchFrom != "" || *reviewMaxCalls != 0 ||
			*productionFromRecipe != "" || *productionRequest != "" || *productionPlan || *produce ||
			learning.learn || learning.plan || learning.maxCalls != 0 {
			return errors.New("Recipe compilation accepts -compile-recipe-from, -recipe-review-from, -recipe-previous and -artifacts")
		}
		return runRecipeCompile(*compileRecipeFrom, *recipeReviewFrom, *recipePrevious, learning.artifactDir)

	case "production":
		if sourceFlagsUsed || videoFlagsUsed || learning.videoReport != "" || research.from != "" || research.execute || research.budget != 0 ||
			*reviewResearchFrom != "" || *reviewMaxCalls != 0 || *compileRecipeFrom != "" ||
			*recipeReviewFrom != "" || *recipePrevious != "" || learning.learn || learning.plan {
			return errors.New("production mode accepts -production-from-recipe, -production-request, exactly one of -production-plan or -produce, -max-calls and -artifacts")
		}
		if *productionPlan == *produce {
			return errors.New("choose exactly one of -production-plan or -produce")
		}
		if !*produce && learning.maxCalls != 0 {
			return errors.New("-max-calls is only used with -produce in production mode")
		}
		return runProduction(*productionFromRecipe, *productionRequest, learning.artifactDir, *productionPlan, learning.maxCalls)

	case "":
		if videoFlagsUsed || learning.videoReport != "" || research.budget != 0 || *reviewMaxCalls != 0 || *recipeReviewFrom != "" || *recipePrevious != "" ||
			*productionRequest != "" || learning.learn || learning.plan || learning.maxCalls != 0 {
			return errors.New("a command flag is missing its required command selector")
		}
	}

	var data [3][]byte
	for i, path := range []string{*srt, *transcript, *doc} {
		if path == "" {
			continue
		}
		raw, err := readSource(path)
		if err != nil {
			return err
		}
		data[i] = raw
	}
	inv, err := inventory(data[0], data[1], data[2])
	if err != nil {
		return err
	}
	if *candidate != "" {
		raw, err := readSource(*candidate)
		if err != nil {
			return err
		}
		var c Candidate
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.DisallowUnknownFields()
		if err = decoder.Decode(&c); err != nil {
			return err
		}
		if err = decoder.Decode(new(any)); err != io.EOF {
			return errors.New("trailing candidate data")
		}
		if err = check(inv, c); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "bookkeeping passed; semantic and experimental validation not performed")
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(inv)
}

func containsHelpFlag(args []string) bool {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" || arg == "-help" {
			return true
		}
	}
	return false
}
func main() {
	if e := configureFFmpegEnvironment(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
