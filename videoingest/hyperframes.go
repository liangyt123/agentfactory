package videoingest

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/fineassets"
)

const HyperFramesVersion = "0.10.30"
const EditingPlanSchema = "agentfactory.editing-plan/v1"
const editingMaxFrames = int64(30 * 60 * 30)

var hyperFramesANSI = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// Named profiles are bounded and deterministic; no arbitrary model code.
func editingBaseLayout(layout string) string {
	base := strings.TrimSuffix(layout, "-large-caption")
	if base == "explain-semantic" {
		return "explain"
	}
	return base
}

func EditingLayoutValid(layout string) bool {
	base := editingBaseLayout(layout)
	return base == "full" || base == "panel" || base == "explain"
}

// Initial, renderer-independent contract: one continuous presenter track,
// source-bound captions, and three controlled layouts. No arbitrary HTML,
// CSS, JavaScript, paths, URLs or commands in the plan.
type EditingCaption struct {
	StartFrame int64  `json:"start_frame"`
	EndFrame   int64  `json:"end_frame"`
	Text       string `json:"text"`
}

type EditingCard struct {
	StartFrame int64  `json:"start_frame"`
	EndFrame   int64  `json:"end_frame"`
	Text       string `json:"text"`
}

type EditingPlan struct {
	ChapterPreview    *ChapterPreview `json:"-"`
	chapterSurvey     bool
	DataCardPreview   *DataCardPreview    `json:"-"`
	OpeningBackdrop   *OpeningBackdrop    `json:"-"`
	SchemaVersion     string              `json:"schema_version"`
	SourceSHA256      string              `json:"source_sha256"`
	SourceDurationMS  int64               `json:"source_duration_ms"`
	Frames            int64               `json:"frames"`
	FPS               int                 `json:"fps"`
	Width             int                 `json:"width"`
	Height            int                 `json:"height"`
	Layout            string              `json:"layout"`
	Title             string              `json:"title"`
	StoryboardCarries []StoryboardCarry   `json:"storyboard_carries,omitempty"`
	SourceDisplay     []SourceDisplayText `json:"verified_external_display,omitempty"`
	CaptionTailJoins  []CaptionTailJoin   `json:"caption_tail_joins,omitempty"`
	Captions          []EditingCaption    `json:"captions"`
	Cards             []EditingCard       `json:"cards,omitempty"`

	Assets                 []fineassets.Placement   `json:"assets,omitempty"`
	SceneImagesOnly        bool                     `json:"scene_images_only,omitempty"`
	SceneAssetQueryPolicy  string                   `json:"scene_asset_query_policy,omitempty"`
	PresenterLocalGrade    *PresenterGrade          `json:"presenter_local_grade,omitempty"`
	SourceTables           []SourceTable            `json:"source_tables,omitempty"`
	PrivateImageRanges     []PrivateImageRange      `json:"private_image_ranges,omitempty"`
	NativeRouteMotionMP4   string                   `json:"verified_native_route_motion_mp4,omitempty"`
	LedgerContinuity       bool                     `json:"verified_ledger_continuity,omitempty"`
	OpeningLedgerExhibit   *OpeningLedgerExhibit    `json:"verified_opening_ledger_exhibit,omitempty"`
	RhetoricalPresentation []RhetoricalPresentation `json:"rhetorical_obligations,omitempty"`
	SceneProgram           *SceneProgram            `json:"scene_program,omitempty"`
}

func BuildEditingPlan(source Source, speech Speech, frames int64, title, layout string) (EditingPlan, error) {
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: source.SHA256,
		SourceDurationMS: source.DurationMS, Frames: frames, FPS: 30, Width: 720, Height: 1280,
		Title: strings.TrimSpace(title), Layout: layout, Captions: []EditingCaption{}}
	hasWordTimingFallback := false
	for _, segment := range speech.Segments {
		hasWordTimingFallback = hasWordTimingFallback || segment.WordTimingFallback
	}
	var tokens []CutToken
	if hasWordTimingFallback {
		if err := ValidateSpeech(speech, source); err != nil {
			return p, err
		}
		for i, segment := range speech.Segments {
			if segment.WordTimingFallback {
				tokens = append(tokens, CutToken{Index: len(tokens), Segment: i, Text: segment.Text,
					StartMS: int64(math.Round(segment.Start * 1000)), EndMS: int64(math.Round(segment.End * 1000))})
				continue
			}
			part := speech
			part.Segments = []SpeechSegment{segment}
			wordTokens, err := CutTokens(part, source)
			if err != nil {
				return p, err
			}
			for _, token := range wordTokens {
				token.Index = len(tokens)
				token.Segment = i
				tokens = append(tokens, token)
			}
		}
	} else {
		var err error
		tokens, err = CutTokens(speech, source)
		if err != nil {
			return p, err
		}
	}
	for i := 0; i < len(tokens); {
		j := i
		var b strings.Builder
		for j < len(tokens) && tokens[j].Segment == tokens[i].Segment {
			next := b.String() + tokens[j].Text
			if utf8.RuneCountInString(strings.TrimSpace(next)) > CaptionMaxRunes {
				if j == i {
					return p, errors.New("single ASR token exceeds caption width")
				}
				break
			}
			b.WriteString(tokens[j].Text)
			j++
		}
		a, z := frameCeil(tokens[i].StartMS), min(frames, frameCeil(tokens[j-1].EndMS))
		if z <= a {
			return p, errors.New("caption interval collapses on frame grid")
		}
		p.Captions = append(p.Captions, EditingCaption{StartFrame: a, EndFrame: z, Text: strings.TrimSpace(b.String())})
		i = j
	}
	if err := deriveEditingCards(&p); err != nil {
		return p, err
	}
	return p, p.Validate()
}

func deriveEditingCards(p *EditingPlan) error {
	p.Cards = nil
	if editingSemantic(p.Layout) {
		cards, err := semanticEditingCards(*p)
		if err != nil {
			return err
		}
		p.Cards = cards
	} else if editingBaseLayout(p.Layout) == "explain" {
		// Select verbatim caption excerpts at bounded intervals. No new
		// financial claims, generated data or remote assets.
		var next int64
		for _, c := range p.Captions {
			if c.StartFrame < next || c.EndFrame-c.StartFrame < 30 {
				continue
			}
			p.Cards = append(p.Cards, EditingCard{StartFrame: c.StartFrame, EndFrame: min(p.Frames, c.StartFrame+90), Text: c.Text})
			next = c.StartFrame + 180
		}
	}
	return nil
}

// RenderedQuoteCards is the deterministic quote overlay lane used by both
// the compiler and its pixel checker. A typed scene program supplies its own
// supporting graphics while still rendering the unchanged subtitle lane.
func (p EditingPlan) RenderedQuoteCards() []EditingCard {
	if p.SceneProgram != nil {
		return nil
	}
	return p.Cards
}

func (p EditingPlan) Validate() error {
	if len(p.SourceTables) > 0 && (!p.SceneImagesOnly || p.SceneProgram == nil) {
		return errors.New("table rendering requires verified private scene images")
	}
	if err := p.ChapterPreview.validate(p); err != nil {
		return err
	}
	if err := p.DataCardPreview.validate(p); err != nil {
		return err
	}
	if err := p.OpeningBackdrop.validate(p); err != nil {
		return err
	}
	if p.SchemaVersion != EditingPlanSchema || !validSemanticDigest(p.SourceSHA256) ||
		p.Frames < 30 || p.Frames > editingMaxFrames || p.FPS != 30 || p.Width != 720 || p.Height != 1280 ||
		p.SourceDurationMS <= 0 || math.Abs(float64(p.SourceDurationMS)-float64(p.Frames)*1000/30) > 100 ||
		!EditingLayoutValid(p.Layout) || !utf8.ValidString(p.Title) ||
		utf8.RuneCountInString(p.Title) > 20 || strings.ContainsAny(p.Title, "\r\n") ||
		len(p.Captions) == 0 || len(p.Captions) > 6000 {
		return errors.New("invalid editing plan: profile supports 1..1800 seconds at 720x1280/30fps")
	}
	var last int64
	for _, c := range p.Captions {
		if c.StartFrame < last || c.EndFrame <= c.StartFrame || c.EndFrame > p.Frames ||
			!utf8.ValidString(c.Text) || strings.TrimSpace(c.Text) == "" || utf8.RuneCountInString(c.Text) > CaptionMaxRunes ||
			strings.ContainsAny(c.Text, "\r\n") {
			return errors.New("invalid caption text or timing")
		}
		last = c.EndFrame
	}
	if err := p.validateSourceDisplay(); err != nil {
		return err
	}
	for _, claim := range p.StoryboardCarries {
		if !p.allowsStoryboardCarry(claim) {
			return errors.New("invalid source storyboard carry")
		}
	}
	if _, err := p.DisplayCaptions(); err != nil {
		return err
	}
	if len(p.Cards) > 300 || (editingBaseLayout(p.Layout) != "explain" && len(p.Cards) != 0) {
		return errors.New("invalid editing card count or layout")
	}
	if editingSemantic(p.Layout) && !validateSemanticEditingCards(p) {
		return errors.New("semantic cards differ from source-bound deterministic plan")
	}
	last = 0
	captionText := map[string]bool{}
	for _, c := range p.Captions {
		captionText[c.Text] = true
	}
	for _, c := range p.Cards {
		if c.StartFrame < last || c.EndFrame <= c.StartFrame || c.EndFrame > p.Frames || !captionText[c.Text] {
			return errors.New("card must be a bounded, verbatim caption excerpt")
		}
		last = c.EndFrame
	}
	if len(p.PrivateImageRanges) > 0 && p.SceneProgram == nil {
		return errors.New("authorized private image ranges require scene coverage")
	}
	if p.SceneProgram != nil {
		if err := p.SceneProgram.Validate(p); err != nil {
			return err
		}
	}
	if p.PresenterLocalGrade != nil {
		if err := p.PresenterLocalGrade.validateFor(p); err != nil {
			return err
		}
	}
	if err := p.OpeningLedgerExhibit.validate(p); err != nil {
		return err
	}
	if err := p.validateRhetoricalPresentation(); err != nil {
		return err
	}
	if err := p.validatePresenterOwnership(); err != nil {
		return err
	}
	return validateEditingAssets(p)
}

func (p EditingPlan) hasHostTimeline() bool {
	return p.SceneProgram != nil || p.OpeningBackdrop != nil || p.DataCardPreview != nil || p.ChapterPreview != nil
}

func hfSeconds(frames int64) string { return strconv.FormatFloat(float64(frames)/30, 'f', 6, 64) }

//go:embed caption_wrap.js
var captionWrapJS string

// Timeline-free compositions use HyperFrames' documented clip timing
// attributes. Every variable text value is escaped, not interpreted as code.
func CompileHyperFrames(p EditingPlan) (string, error) {
	if err := p.Validate(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("<!doctype html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\"><style>")
	b.WriteString("@font-face{font-family:AFCaption;src:url('assets/caption-font.ttc')}html,body{margin:0;width:720px;height:1280px;overflow:hidden;background:#101722;color:#fff;font-family:AFCaption,sans-serif}#root{position:relative;width:720px;height:1280px;overflow:hidden;background:#101722}.clip{position:absolute;box-sizing:border-box}#presenter{object-fit:contain;z-index:0}#title{left:72px;top:112px;width:576px;padding:18px 24px;background:#101722;color:#fff;font-size:32px;line-height:1.3;text-align:center;z-index:2;overflow-wrap:anywhere}.caption{left:72px;bottom:140px;width:576px;padding:14px 20px;background:#101722;color:white;font-size:34px;line-height:1.3;text-align:center;text-wrap:balance;overflow-wrap:anywhere;z-index:3}.caption-atomic{display:inline-block;white-space:nowrap;overflow-wrap:normal;word-break:normal}")
	if editingBaseLayout(p.Layout) == "full" {
		b.WriteString("#presenter{left:0;top:0;width:720px;height:1280px}")
	} else if editingBaseLayout(p.Layout) == "panel" {
		b.WriteString("#presenter{left:72px;top:288px;width:576px;height:600px;border:2px solid #526579;border-radius:24px;background:#080c12}")
	} else {
		b.WriteString("#presenter{left:216px;top:654px;width:288px;height:288px;object-fit:cover;border-radius:50%;border:5px solid #5dd2bd;background:#080c12}.quote{left:72px;top:300px;width:576px;min-height:180px;padding:32px;background:#1b3042;border-left:8px solid #5dd2bd;border-radius:18px;font-size:42px;line-height:1.45;text-align:left;overflow-wrap:anywhere;z-index:2}.caption{bottom:140px}")
	}
	if p.hasHostTimeline() {
		b.WriteString("#presenter-wrap{position:absolute;left:0;top:0;width:720px;height:1280px;overflow:hidden;z-index:10}#presenter-wrap #presenter{left:0;top:0;width:100%;height:100%;border:0;border-radius:0;object-fit:cover}#root>.caption{z-index:100}#root>#title{z-index:90}#root>.quote{z-index:65}#root>img[id^=illustration-]{z-index:64!important}#root>div[id^=illustration-label-]{z-index:66!important}")
	}
	if len(p.CaptionTailJoins) > 0 {
		b.WriteString(".caption-tail-joined{font-size:31px;white-space:nowrap}.caption-tail-large{font-size:40px;white-space:nowrap}")
	}
	b.WriteString("</style></head><body>")
	duration := hfSeconds(p.Frames)
	fmt.Fprintf(&b, "<div id=\"root\" data-composition-id=\"root\" data-start=\"0\" data-duration=\"%s\" data-width=\"720\" data-height=\"1280\" data-fps=\"30\" data-no-timeline=\"true\">", duration)
	if p.hasHostTimeline() {
		b.WriteString("<div id=\"presenter-wrap\">")
	}
	fmt.Fprintf(&b, "<video id=\"presenter\" class=\"clip\" src=\"assets/presenter.mp4\" data-start=\"0\" data-duration=\"%s\" data-track-index=\"0\" data-has-audio=\"true\" playsinline></video>", duration)
	if p.hasHostTimeline() {
		b.WriteString("</div>")
	}
	if p.Title != "" {
		fmt.Fprintf(&b, "<div id=\"title\" class=\"clip\" data-start=\"0\" data-duration=\"%s\" data-track-index=\"1\" data-layout-allow-overlap=\"true\">%s</div>", duration, html.EscapeString(p.Title))
	}
	for i, c := range p.RenderedQuoteCards() {
		fmt.Fprintf(&b, "<div id=\"quote-%04d\" class=\"clip quote\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"3\">%s</div>",
			i+1, hfSeconds(c.StartFrame), hfSeconds(c.EndFrame-c.StartFrame), html.EscapeString(c.Text))
	}
	compileEditingAssets(&b, p)
	compileOpeningLedgerExhibit(&b, p)
	display, err := p.DisplayCaptions()
	if err != nil {
		return "", err
	}
	for i, c := range display {
		class := "clip caption"
		rendered, explicit := renderCaptionText(c.Text, c.BreakAfter)
		if explicit {
			class += " caption-tail-joined"
			if strings.HasSuffix(p.Layout, "-large-caption") {
				class += " caption-tail-large"
			}
		}
		fmt.Fprintf(&b, "<div id=\"caption-%04d\" class=\"%s\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"2\" data-layout-allow-overlap=\"true\">%s</div>", i+1, class, hfSeconds(c.StartFrame), hfSeconds(c.EndFrame-c.StartFrame), rendered)
	}
	if p.SceneProgram != nil {
		if err := compileSceneProgram(&b, p); err != nil {
			return "", err
		}
	} else if p.ChapterPreview != nil {
		compileChapterPreview(&b, p)
	} else if p.OpeningBackdrop != nil {
		compileOpeningBackdrop(&b, p)
	} else if p.DataCardPreview != nil {
		compileDataCardPreview(&b, p)
	}
	b.WriteString("</div>")
	if len(display) > 0 {
		b.WriteString("<script>")
		b.WriteString(captionWrapJS)
		b.WriteString("</script>")
	}
	b.WriteString("</body></html>\n")
	page := b.String()
	if p.hasHostTimeline() {
		page = strings.Replace(page, " data-no-timeline=\"true\"", "", 1)
	}
	if strings.HasSuffix(p.Layout, "-large-caption") {
		page = strings.Replace(page, "font-size:34px;", "font-size:40px;", 1)
	}
	return page, nil
}

// Trusted local launcher; Entry optionally identifies the installed CLI
// .mjs file when Executable is Node. No npx, shell or implicit install.
type HyperFrames struct {
	Executable string
	Entry      string
}

func (h HyperFrames) run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if !filepath.IsAbs(h.Executable) || (h.Entry != "" && !filepath.IsAbs(h.Entry)) {
		return nil, errors.New("HyperFrames requires absolute trusted executable and optional entry paths")
	}
	windowsNode := strings.EqualFold(filepath.Ext(h.Executable), ".exe")
	toWindowsPath := func(path string) (string, error) {
		if !windowsNode {
			return path, nil
		}
		out, err := exec.Command("wslpath", "-w", path).Output()
		if err != nil {
			return "", fmt.Errorf("convert WSL path for Windows Node: %w", err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	if h.Entry != "" {
		entry, err := toWindowsPath(h.Entry)
		if err != nil {
			return nil, err
		}
		args = append([]string{entry}, args...)
	}
	if windowsNode {
		for i, arg := range args {
			if filepath.IsAbs(arg) && filepath.VolumeName(arg) == "" {
				converted, err := toWindowsPath(arg)
				if err != nil {
					return nil, fmt.Errorf("convert HyperFrames argument path: %w", err)
				}
				args[i] = converted
			}
		}
	}
	cmd := exec.CommandContext(ctx, h.Executable, args...)
	cmd.Dir = dir
	// Opt out of telemetry and do not pass ambient API tokens/proxies.
	// This is a trusted native process, not an OS network sandbox.
	envNames := []string{"PATH", "HOME", "USERPROFILE", "SystemRoot", "WINDIR", "TEMP", "TMP", "TMPDIR", "LOCALAPPDATA", "APPDATA", "XDG_CACHE_HOME", "FONTCONFIG_PATH", "HYPERFRAMES_CACHE_DIR", "HYPERFRAMES_EXTRACT_CACHE_DIR", "HYPERFRAMES_BROWSER_PATH", "HYPERFRAMES_FFMPEG_PATH", "HYPERFRAMES_FFPROBE_PATH", "HYPERFRAMES_DEBUG_GPU_PROBE", "PRODUCER_BROWSER_GPU_MODE", "PRODUCER_LOW_MEMORY_MODE", "PRODUCER_PUPPETEER_LAUNCH_TIMEOUT_MS", "PRODUCER_PUPPETEER_PROTOCOL_TIMEOUT_MS", "HF_DEBUG_RENDER"}
	providerEnv := map[string]string{"HYPERFRAMES_NO_TELEMETRY": "1", "DO_NOT_TRACK": "1", "HYPERFRAMES_DEBUG_GPU_PROBE": "1", "HF_DEBUG_RENDER": "1"}
	for _, name := range envNames {
		if v, ok := os.LookupEnv(name); ok {
			if windowsNode && name == "PATH" {
				// The WSL PATH contains Linux entries; retain the Windows PATH
				// inherited by PowerShell instead.
				continue
			}
			if windowsNode && (strings.HasSuffix(name, "_PATH") || strings.HasSuffix(name, "_DIR") || name == "TEMP" || name == "TMP") && filepath.IsAbs(v) {
				converted, err := toWindowsPath(v)
				if err != nil {
					return nil, fmt.Errorf("convert %s for Windows Node: %w", name, err)
				}
				v = converted
			}
			providerEnv[name] = v
		}
	}

	configDir := filepath.Join(dir, ".hf-config")
	if windowsNode {
		// WSL interop discards TEMP/TMP overrides when it starts a .exe, so
		// start Windows Node from PowerShell and set a clean, bounded environment
		// there. os.TempDir() on Windows only observes TEMP/TMP, not TMPDIR.
		linuxTemp := strings.TrimSpace(os.Getenv("AF_HYPERFRAMES_TEMP_DIR"))
		if linuxTemp == "" {
			linuxTemp = filepath.Join(dir, ".hyperframes-tmp")
		}
		if !filepath.IsAbs(linuxTemp) {
			return nil, errors.New("AF_HYPERFRAMES_TEMP_DIR must be an absolute WSL path")
		}
		if err := os.MkdirAll(linuxTemp, 0700); err != nil {
			return nil, fmt.Errorf("prepare Windows HyperFrames temp directory: %w", err)
		}
		windowsTemp, err := toWindowsPath(linuxTemp)
		if err != nil {
			return nil, fmt.Errorf("convert Windows HyperFrames temp directory: %w", err)
		}
		providerEnv["TEMP"], providerEnv["TMP"] = windowsTemp, windowsTemp
		configDir, err = toWindowsPath(configDir)
		if err != nil {
			return nil, err
		}
		providerEnv["HYPERFRAMES_CONFIG_DIR"] = configDir
		workingDir, err := toWindowsPath(dir)
		if err != nil {
			return nil, fmt.Errorf("convert HyperFrames working directory for Windows Node: %w", err)
		}
		quotePS := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "''") + "'" }
		var script strings.Builder
		script.WriteString("$keep=@('PATH','USERPROFILE','SystemRoot','WINDIR','COMSPEC','PATHEXT','PSModulePath'); $saved=@{}; foreach($n in $keep){$v=[Environment]::GetEnvironmentVariable($n,'Process'); if($null -ne $v){$saved[$n]=$v}}; Get-ChildItem Env: | ForEach-Object {Remove-Item ('Env:'+ $_.Name) -ErrorAction SilentlyContinue}; foreach($n in $saved.Keys){[Environment]::SetEnvironmentVariable($n,$saved[$n],'Process')}; ")
		for name, value := range providerEnv {
			script.WriteString("$env:")
			script.WriteString(name)
			script.WriteString("=")
			script.WriteString(quotePS(value))
			script.WriteString("; ")
		}
		script.WriteString("Set-Location -LiteralPath ")
		script.WriteString(quotePS(workingDir))
		script.WriteString("; $exe=")
		windowsExecutable, err := toWindowsPath(h.Executable)
		if err != nil {
			return nil, fmt.Errorf("convert Windows Node executable path: %w", err)
		}
		script.WriteString(quotePS(windowsExecutable))
		script.WriteString("; $argv=@(")
		for i, arg := range args {
			if i != 0 {
				script.WriteString(",")
			}
			script.WriteString(quotePS(arg))
		}
		script.WriteString("); & $exe @argv; exit $LASTEXITCODE")
		wrapper, err := os.CreateTemp(dir, "af-hf-*.ps1")
		if err != nil {
			return nil, fmt.Errorf("create isolated Windows Node launcher: %w", err)
		}
		wrapperPath := wrapper.Name()
		defer os.Remove(wrapperPath)
		if _, err := io.WriteString(wrapper, script.String()); err != nil {
			_ = wrapper.Close()
			return nil, fmt.Errorf("write isolated Windows Node launcher: %w", err)
		}
		if err := wrapper.Close(); err != nil {
			return nil, fmt.Errorf("close isolated Windows Node launcher: %w", err)
		}
		windowsWrapper, err := toWindowsPath(wrapperPath)
		if err != nil {
			return nil, fmt.Errorf("convert Windows Node launcher path: %w", err)
		}
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", windowsWrapper)
		cmd.Dir = dir
	} else {
		for name, value := range providerEnv {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	if !windowsNode {
		cmd.Env = append(cmd.Env, "HYPERFRAMES_CONFIG_DIR="+configDir)
	}
	var stdout, stderr cappedBuffer
	stdout.limit, stderr.limit = 4<<20, 1<<20
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil || stdout.overflow || stderr.overflow {
		// Keep bounded private diagnostics. A nonzero lint/check exit often
		// reports the actual findings in JSON stdout rather than stderr.
		command := "provider"
		for _, arg := range args {
			switch arg {
			case "--version", "lint", "check", "render", "measure":
				command = strings.TrimPrefix(arg, "--")
			}
		}
		_ = os.WriteFile(filepath.Join(dir, command+"-failed.stdout"), stdout.buffer.Bytes(), 0600)
		_ = os.WriteFile(filepath.Join(dir, command+"-failed.stderr"), stderr.buffer.Bytes(), 0600)
		detail := strings.TrimSpace(stderr.buffer.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.buffer.String())
		}
		if len(detail) > 4096 {
			detail = detail[:4096]
		}
		return nil, fmt.Errorf("HyperFrames %s failed (process: %v, output overflow: %t): %s", command, err, stdout.overflow || stderr.overflow, detail)
	}
	if hyperFramesOperation(args) == "render" {
		if err := errors.Join(
			os.WriteFile(filepath.Join(dir, "render.stdout"), stdout.buffer.Bytes(), 0600),
			os.WriteFile(filepath.Join(dir, "render.stderr"), stderr.buffer.Bytes(), 0600),
		); err != nil {
			return nil, fmt.Errorf("persist HyperFrames render diagnostics: %w", err)
		}
	}
	return stdout.buffer.Bytes(), nil
}

func hyperFramesOperation(args []string) string {
	for _, arg := range args {
		switch arg {
		case "--version", "lint", "check", "render", "measure":
			return strings.TrimPrefix(arg, "--")
		}
	}
	return "provider"
}

func hyperFramesRenderArgs(video string) []string {
	// The HyperFrames project is its process cwd; a relative output works for
	// both native and WSL Node and avoids passing WSL paths through Win32 argv.
	// Omitting --workers selects HyperFrames' resource-aware auto sizing.
	args := []string{"render", "--output", filepath.Base(video), "--fps", "30", "--no-low-memory-mode", "--browser-gpu", "--gpu", "--no-best-effort", "--quality", "draft"}
	if cacheDir := strings.TrimSpace(os.Getenv("HYPERFRAMES_EXTRACT_CACHE_DIR")); cacheDir != "" {
		args = append(args, "--frames-cache-dir", cacheDir)
	}
	return args
}

func (h HyperFrames) version(ctx context.Context, dir string) error {
	raw, err := h.run(ctx, dir, "--version")
	if err != nil {
		return err
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 || strings.TrimPrefix(fields[len(fields)-1], "v") != HyperFramesVersion {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 512 {
			detail = detail[:512]
		}
		return fmt.Errorf("unexpected HyperFrames version %q; install exact pinned release", detail)
	}
	return nil
}

// CheckVersion checks the installed provider without touching input media.
func (h HyperFrames) CheckVersion(ctx context.Context) error {
	dir, err := os.MkdirTemp("", "af-hf-version-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	return h.version(ctx, dir)
}

func validHyperFramesChecks(lint, check []byte) error {
	var l struct {
		ErrorCount *int `json:"errorCount"`
	}
	var c struct {
		OK             *bool `json:"ok"`
		BrowserSkipped *bool `json:"browserSkipped"`
	}
	if json.Unmarshal(lint, &l) != nil || l.ErrorCount == nil || *l.ErrorCount != 0 {
		return errors.New("HyperFrames lint did not establish zero errors")
	}
	if json.Unmarshal(check, &c) != nil || c.OK == nil || !*c.OK || c.BrowserSkipped == nil || *c.BrowserSkipped {
		return errors.New("HyperFrames browser check did not pass")
	}
	return nil
}

type HyperFramesReceipt struct {
	NativeRouteFacts *NativeRoutePixelFacts     `json:"-"`
	SchemaVersion    string                     `json:"schema_version"`
	Version          string                     `json:"hyperframes_version"`
	Status           string                     `json:"status"`
	SourceSHA256     string                     `json:"source_sha256"`
	FontSHA256       string                     `json:"font_sha256"`
	HTMLSHA256       string                     `json:"html_sha256"`
	VideoSHA256      string                     `json:"video_sha256"`
	VideoFrames      int64                      `json:"video_frames"`
	VideoMS          int64                      `json:"video_ms"`
	AudioMS          int64                      `json:"audio_ms"`
	Runtime          HyperFramesRuntimeEvidence `json:"runtime"`
	Lint             json.RawMessage            `json:"lint"`
	Check            json.RawMessage            `json:"check"`
	Limitations      []string                   `json:"limitations"`

	Music     *MusicMixReceipt         `json:"background_music,omitempty"`
	Narration *NarrationReceipt        `json:"narration,omitempty"`
	Assets    []fineassets.Observation `json:"assets,omitempty"`
}

// Runtime evidence reports the actual capture mode and encoder when the
// pinned provider exposes them. It deliberately does not infer a GPU model
// from a D3D11 backend or from the requested CLI flags.
type HyperFramesRuntimeEvidence struct {
	CaptureMode         string `json:"capture_mode,omitempty"`
	BrowserGPUMode      string `json:"browser_gpu_mode,omitempty"`
	BrowserGPUProbeWarn bool   `json:"browser_gpu_probe_warning,omitempty"`
	VideoEncoder        string `json:"video_encoder,omitempty"`
	HardwareEncoder     bool   `json:"hardware_encoder,omitempty"`
	EncoderEvidence     string `json:"encoder_evidence,omitempty"`
}

func hyperFramesRuntimeEvidence(renderOutput []byte, encoder string) HyperFramesRuntimeEvidence {
	clean := hyperFramesANSI.ReplaceAllString(string(renderOutput), "")
	lower := strings.ToLower(clean)
	evidence := HyperFramesRuntimeEvidence{
		BrowserGPUProbeWarn: strings.Contains(lower, "browsergpumode=hardware was requested, but") || strings.Contains(lower, "browsergpumode probe → software"),
		VideoEncoder:        strings.TrimSpace(encoder),
	}
	for _, line := range strings.Split(clean, "\n") {
		line = strings.TrimSpace(line)
		low := strings.ToLower(line)
		if strings.Contains(low, " capture") && strings.Contains(low, " gpu") {
			before, _, _ := strings.Cut(low, " capture")
			if before != "" {
				evidence.CaptureMode = strings.TrimSpace(before)
			}
			if strings.Contains(low, "hardware gpu") {
				evidence.BrowserGPUMode = "hardware"
			} else if strings.Contains(low, "software gpu") {
				evidence.BrowserGPUMode = "software"
			} else if strings.Contains(low, "auto-detect gpu") {
				evidence.BrowserGPUMode = "auto"
			}
		}
		if strings.Contains(low, "[gpuencoder]") && strings.Contains(low, "encoding with ") {
			if _, after, ok := strings.Cut(low, "encoding with "); ok {
				if fields := strings.Fields(after); len(fields) > 0 {
					evidence.VideoEncoder = fields[0]
					evidence.EncoderEvidence = "provider_fallback_diagnostic"
				}
			}
		}
	}
	if evidence.VideoEncoder != "" && evidence.EncoderEvidence == "" {
		evidence.EncoderEvidence = "ffprobe_stream_encoder_tag"
	}
	name := strings.ToLower(evidence.VideoEncoder)
	evidence.HardwareEncoder = strings.Contains(name, "_nvenc") || strings.Contains(name, "_qsv") || strings.Contains(name, "_amf") || strings.Contains(name, "_vaapi") || strings.Contains(name, "_videotoolbox")
	return evidence
}

func hyperFramesVideoEncoder(ctx context.Context, tools FFmpegToolchain, path string) (string, error) {
	_, ffprobe := tools.binaries()
	raw, _, err := runProcess(ctx, ffprobe, []string{"-v", "error", "-select_streams", "v:0", "-show_entries", "stream_tags=encoder", "-of", "json", path}, maxProcessOutput)
	if err != nil {
		return "", err
	}
	var result struct {
		Streams []struct {
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", fmt.Errorf("decode ffprobe encoder evidence: %w", err)
	}
	if len(result.Streams) == 0 {
		return "", errors.New("ffprobe encoder evidence has no video stream")
	}
	for key, value := range result.Streams[0].Tags {
		if strings.EqualFold(key, "encoder") {
			return strings.TrimSpace(value), nil
		}
	}
	return "", nil
}

func InspectEditingSource(ctx context.Context, path string, tools FFmpegToolchain) (Source, int64, error) {
	source, err := RoughCutSource(ctx, path, tools)
	if err != nil {
		return source, 0, err
	}
	v, a, err := mediaTimings(ctx, path, tools)
	if err != nil {
		return source, 0, err
	}
	frames, err := strconv.ParseInt(v.Frames, 10, 64)
	vsec, _ := parseSeconds(v.Duration)
	asec, _ := parseSeconds(a.Duration)
	if err != nil || frames < 30 || frames > editingMaxFrames || math.Abs(source.FrameRate-30) > 0.001 ||
		math.Abs(vsec-float64(frames)/30) > 0.04 || math.Abs(asec-vsec) > 0.1 {
		return source, 0, errors.New("initial HyperFrames profile requires normalized 30fps audio/video, 1..1800 seconds")
	}
	return source, frames, nil
}

// Preview and export use the same compiler, immutable source, assets, font and runtime.
type preparedHF struct{ output, page, font string }

func PrepareHyperFramesPreview(ctx context.Context, h HyperFrames, tools FFmpegToolchain, p EditingPlan, source, output string) error {
	_, err := prepareHyperFramesProject(ctx, h, tools, p, source, output)
	return err
}

func prepareHyperFramesProject(ctx context.Context, h HyperFrames, tools FFmpegToolchain, p EditingPlan, source, output string) (preparedHF, error) {
	var out preparedHF
	page, err := CompileHyperFrames(p)
	if err != nil {
		return out, err
	}
	identity, frames, err := InspectEditingSource(ctx, source, tools)
	if err != nil || identity.SHA256 != p.SourceSHA256 || identity.DurationMS != p.SourceDurationMS || frames != p.Frames {
		return out, errors.New("editing plan differs from actual source")
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return out, err
	}
	if err := os.Mkdir(output, 0700); err != nil {
		return out, err
	}
	// Preserve failed work for diagnosis. A receipt is written only on success.
	if err := h.version(ctx, output); err != nil {
		return out, err
	}
	assets := filepath.Join(output, "assets")
	if err := os.Mkdir(assets, 0700); err != nil {
		return out, err
	}
	in, err := os.Open(source)
	if err != nil {
		return out, err
	}
	copyPath := filepath.Join(assets, "presenter.mp4")
	f, err := os.OpenFile(copyPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		in.Close()
		return out, err
	}
	n, err := io.Copy(f, io.LimitReader(in, defaultMaxSource+1))
	err = errors.Join(err, f.Close(), in.Close())
	hash, _, hashErr := hashSource(copyPath, defaultMaxSource)
	if err != nil || hashErr != nil || n != identity.SizeBytes || hash != identity.SHA256 {
		return out, errors.New("staged source copy differs from original")
	}
	fontHash, err := stageEditingFont(assets)
	if err != nil {
		return out, err
	}
	if err := stageEditingAssets(assets, p); err != nil {
		return out, err
	}
	if err := p.OpeningLedgerExhibit.stage(assets, false); err != nil {
		return out, err
	}
	if err := p.ChapterPreview.stage(assets, false); err != nil {
		return out, err
	}
	if err := p.OpeningBackdrop.stage(assets); err != nil {
		return out, err
	}
	if p.hasHostTimeline() {
		if err := stageSceneRuntime(h, assets); err != nil {
			return out, err
		}
	}
	pagePath := filepath.Join(output, "index.html")
	if err := os.WriteFile(pagePath, []byte(page), 0600); err != nil {
		return out, err
	}
	return preparedHF{output: output, page: page, font: fontHash}, nil
}
func RenderHyperFrames(ctx context.Context, h HyperFrames, tools FFmpegToolchain, p EditingPlan, source, output string) (HyperFramesReceipt, error) {
	var out HyperFramesReceipt
	project, err := prepareHyperFramesProject(ctx, h, tools, p, source, output)
	if err != nil {
		return out, err
	}
	output = project.output
	assets := filepath.Join(output, "assets")
	copyPath := filepath.Join(assets, "presenter.mp4")
	pagePath := filepath.Join(output, "index.html")
	lint, err := h.run(ctx, output, "lint", ".", "--json")
	if err != nil {
		return out, err
	}
	if err := os.WriteFile(filepath.Join(output, "lint.json"), lint, 0600); err != nil {
		return out, err
	}
	var l struct {
		ErrorCount *int `json:"errorCount"`
	}
	if json.Unmarshal(lint, &l) != nil || l.ErrorCount == nil || *l.ErrorCount != 0 {
		return out, errors.New("HyperFrames lint did not establish zero errors")
	}
	check, err := h.run(ctx, output, "check", ".", "--json")
	if err != nil {
		return out, err
	}
	if err := os.WriteFile(filepath.Join(output, "check.json"), check, 0600); err != nil {
		return out, err
	}
	if err := validHyperFramesChecks(lint, check); err != nil {
		return out, err
	}
	rendererVideo := filepath.Join(output, "renderer.mp4")
	renderOutput, err := h.run(ctx, output, hyperFramesRenderArgs(rendererVideo)...)
	if err != nil {
		return out, err
	}
	renderStderr, err := os.ReadFile(filepath.Join(output, "render.stderr"))
	if err != nil {
		return out, fmt.Errorf("read HyperFrames render diagnostics: %w", err)
	}
	renderOutput = append(append(renderOutput, '\n'), renderStderr...)
	videoEncoder, err := hyperFramesVideoEncoder(ctx, tools, rendererVideo)
	if err != nil {
		return out, err
	}
	video, narration, err := preserveNarration(ctx, tools, copyPath, rendererVideo, output)
	if err != nil {
		return out, fmt.Errorf("validate source narration: %w", err)
	}
	ffmpeg, _ := tools.binaries()
	if _, _, err := runProcess(ctx, ffmpeg, []string{"-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe", "-i", video,
		"-map", "0:v:0", "-map", "0:a:0", "-f", "null", "-"}, maxProcessOutput); err != nil {
		return out, err
	}
	rendered, count, err := InspectEditingSource(ctx, video, tools)
	if err != nil || count != p.Frames || rendered.Width != p.Width || rendered.Height != p.Height {
		return out, errors.New("rendered frame count or dimensions differ from plan")
	}
	v, a, err := mediaTimings(ctx, video, tools)
	if err != nil {
		return out, err
	}
	vsec, _ := parseSeconds(v.Duration)
	asec, _ := parseSeconds(a.Duration)
	after, _, err := hashSource(source, defaultMaxSource)
	copyAfter, _, copyErr := hashSource(copyPath, defaultMaxSource)
	if err != nil || copyErr != nil || after != p.SourceSHA256 || copyAfter != p.SourceSHA256 {
		return out, errors.New("source changed during render")
	}
	fontAfter, _, err := hashSource(filepath.Join(assets, "caption-font.ttc"), 64<<20)
	if err != nil || fontAfter != project.font {
		return out, errors.New("staged font changed during render")
	}
	pageHash, _, err := hashSource(pagePath, 8<<20)
	if err != nil {
		return out, err
	}
	actualPage, err := os.ReadFile(pagePath)
	if err != nil || string(actualPage) != project.page {
		return out, errors.New("compiled project changed during render")
	}
	var assetObservations []fineassets.Observation
	if len(p.Assets) > 0 {
		measurement := nativeRouteMeasurement{expectedMedia: rendered.SHA256}
		assetObservations, err = verifyEditingAssets(ctx, ffmpeg, output, video, p, &measurement)
		out.NativeRouteFacts = measurement.facts
		if err != nil {
			return out, err
		}
		finalHash, _, err := hashSource(video, defaultMaxSource)
		if err != nil || finalHash != rendered.SHA256 {
			return out, errors.New("rendered video changed during asset verification")
		}
	}
	if err := p.OpeningLedgerExhibit.stage(assets, true); err != nil {
		return out, err
	}
	if err := p.ChapterPreview.stage(assets, true); err != nil {
		return out, err
	}
	if err := p.OpeningBackdrop.verifyStaged(assets); err != nil {
		return out, err
	}
	if err := os.Rename(video, filepath.Join(output, "final.mp4")); err != nil {
		return out, err
	}
	out = HyperFramesReceipt{SchemaVersion: "agentfactory.hyperframes-render/v1", Version: HyperFramesVersion, NativeRouteFacts: out.NativeRouteFacts,
		Narration: &narration,
		Assets:    assetObservations,
		Status:    "rendered_structural_checks_passed", SourceSHA256: p.SourceSHA256, HTMLSHA256: pageHash, FontSHA256: project.font,
		Runtime:     hyperFramesRuntimeEvidence(renderOutput, videoEncoder),
		VideoSHA256: rendered.SHA256, VideoFrames: count, VideoMS: int64(math.Round(vsec * 1000)),
		AudioMS: int64(math.Round(asec * 1000)), Lint: lint, Check: check,
		Limitations: []string{"Provider checks and output stream checks do not establish caption accuracy, semantic fidelity or perceptual lip sync.", "Draft quality, bounded layouts and transcript excerpts; long renders and visual fidelity require local acceptance."}}
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return out, err
	}
	if err := os.WriteFile(filepath.Join(output, "receipt.json"), raw, 0600); err != nil {
		return out, err
	}
	return out, nil
}

type HyperFramesMeasurement struct {
	SchemaVersion string          `json:"schema_version"`
	Version       string          `json:"hyperframes_version"`
	SourceSHA256  string          `json:"source_sha256"`
	Kind          string          `json:"kind"`
	Observation   json.RawMessage `json:"observation"`
	Status        string          `json:"status"`
}

func MeasureHyperFrames(ctx context.Context, h HyperFrames, source, kind string) (HyperFramesMeasurement, error) {
	var out HyperFramesMeasurement
	if kind != "probe" && kind != "cuts" && kind != "look" {
		return out, errors.New("unsupported local measurement kind")
	}
	path, err := filepath.Abs(source)
	if err != nil {
		return out, err
	}
	hash, _, err := hashSource(path, defaultMaxSource)
	if err != nil {
		return out, err
	}
	dir, err := os.MkdirTemp("", "af-hf-measure-")
	if err != nil {
		return out, err
	}
	defer os.RemoveAll(dir)
	if err := h.version(ctx, dir); err != nil {
		return out, err
	}
	raw, err := h.run(ctx, dir, "measure", kind, path)
	if err != nil {
		return out, fmt.Errorf("HyperFrames %s measurement: %w", kind, err)
	}
	var observation map[string]any
	if parseErr := json.Unmarshal(raw, &observation); parseErr != nil || len(observation) == 0 {
		detail := strings.TrimSpace(string(raw))
		if len(detail) > 2048 {
			detail = detail[:2048]
		}
		return out, fmt.Errorf("missing or invalid %s measurement JSON (parse error: %v, output: %s)", kind, parseErr, detail)
	}
	after, _, err := hashSource(path, defaultMaxSource)
	if err != nil || after != hash {
		return out, errors.New("measurement source changed")
	}
	return HyperFramesMeasurement{SchemaVersion: "agentfactory.hyperframes-measure/v1", Version: HyperFramesVersion,
		SourceSHA256: hash, Kind: kind, Observation: raw, Status: "provider_observation_unverified"}, nil
}
