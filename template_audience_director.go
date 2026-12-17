package main

import (
	_ "embed"
	"regexp"
	"sort"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

const audienceStoryboardPolicyV1 = "audience-structure/v1"
const audienceStoryboardPolicy = "audience-structure/v2"
const audienceSkillStoryboardPolicy = "audience-skill/v1"

func isAudienceStoryboardPolicy(p string) bool {
	return p == audienceStoryboardPolicy || p == audienceStoryboardPolicyV1 || p == styledStoryboardPolicy || p == audienceSkillStoryboardPolicy
}

type audienceParagraph struct {
	Start     int64  `json:"start_frame"`
	End       int64  `json:"end_exclusive"`
	Role      string `json:"narrative_role"`
	Objective string `json:"viewer_objective"`
	Cues      []int  `json:"approved_cue_ids"`
}

var paragraphContrast = regexp.MustCompile(`两[种类组]|比较|相较|对比|相对|(?:一类|另一类|另一种|相比)`)
var paragraphProcess = regexp.MustCompile(`先.{1,18}(再|随后|然后)|随着|随后|然后|接着|下一步|堆叠|转换|转向`)
var paragraphCause = regexp.MustCompile(`为什么|因为|所以|意味着|因此|由此`)
var paragraphRecap = regexp.MustCompile(`最后总结|总结一下|总之|综上|归根结底`)
var negatedVisual = regexp.MustCompile(`不能|不宜|没有|不需要|不应|并非|不是|未必|可能|假设|未证实|not\b|never\b|may\b`)

func classifyAudience(cues []videoingest.EditingCaption, from int) (string, string) {
	if from == 0 {
		return "establish", "Let the viewer understand the question or what they are about to learn."
	}
	var b strings.Builder
	for _, c := range cues {
		b.WriteString(c.Text)
		b.WriteString(" ")
	}
	text := b.String()
	switch {
	case paragraphRecap.MatchString(text):
		return "recap", "Summarize what has already been explained; do not introduce a new claim."
	case paragraphContrast.MatchString(text):
		return "compare", "Keep the same comparison frame; reveal a peer only once named, then indicate the currently explained peer."
	case paragraphProcess.MatchString(text) && !negatedVisual.MatchString(text):
		return "explain", "Show one object or concept changing one evidenced state at a time, rather than a new title for each sentence."
	case paragraphCause.MatchString(text):
		return "explain", "Connect the stated cause and consequence only if both can be shown without inventing facts."
	default:
		return "explain", "Keep the presenter unless a grounded visual materially clarifies this point; do not make a single-term card by default."
	}
}

// Adjacent approved cues give a bounded topic block; a pause or clear new
// editorial beat ends it. IDs are global and survive the planner's slot batches.
func audienceParagraphs(p videoingest.EditingPlan, slots []sceneSlot) []audienceParagraph {
	result := []audienceParagraph{}
	if len(slots) == 0 {
		return result
	}
	for i := 0; i < len(p.Captions); {
		j := i + 1
		for j < len(p.Captions) && j < i+5 {
			prior, next := p.Captions[j-1], p.Captions[j]
			if next.StartFrame-prior.EndFrame >= 24 || next.EndFrame-p.Captions[i].StartFrame > 420 || paragraphRecap.MatchString(next.Text) ||
				(next.StartFrame-prior.EndFrame > 3 && (strings.HasPrefix(next.Text, "接下来看") || strings.HasPrefix(next.Text, "再看"))) {
				break
			}
			j++
		}
		start, end := p.Captions[i].StartFrame, p.Captions[j-1].EndFrame
		if start < slots[len(slots)-1].EndFrame && end > slots[0].StartFrame {
			ids := cueNumbers(i, j)
			role, obj := classifyAudience(p.Captions[i:j], i)
			result = append(result, audienceParagraph{start, end, role, obj, ids})
		}
		i = j
	}
	return result
}

func audienceContext(rule ruleEvidence, p videoingest.EditingPlan, slots []sceneSlot) map[string]any {
	// The Studio pins these same projections as the version's executable
	// style. Neither contains the private reference evidence.
	relative := templaterules.DirectorHints(rule.Selection.Rule)
	context := map[string]any{"template_rule": relative, "template_rule_version": rule.Selection.Name + "@" + rule.Selection.Version.Version,
		"rule_digest": rule.Selection.Digest, "paragraph_objectives": audienceParagraphs(p, slots), "slots": slots}
	if s := templaterules.DirectorStyle(rule.Selection.Rule); s != nil {
		context["executable_style"] = s
	}
	if n := rule.Selection.Rule.Narrative; n != nil && n.Policy == templaterules.NarrativeFusedOpening && len(slots) > 0 && slots[0].StartFrame < 750 {
		context["verified_opening_transfer"] = map[string]any{
			"roles": n.Steps,
			"rule":  "Use only for target opening slots and only where approved target narration supports the same discourse role. Preserve a single underlying subject with authorized target assets; if none, stay on presenter only for optional or unmatched roles; a selected required visual must be resolved by the host. Preparatory cues may orient the viewer but must never reveal a later fact. No template visual clocks, topics or evidence are target inputs; never force an absent role.",
		}
	}
	return context
}

//go:embed .agents/skills/agentfactory-video-storyboard/references/audience-director.v1.md
var audienceDirectorInstruction string

//go:embed .agents/skills/agentfactory-video-storyboard/references/audience-director.v2.md
var audienceDirectorSkillInstruction string

//go:embed .agents/skills/agentfactory-video-rhythm/references/rhythm-plan.v1.md
var editorialRhythmSkillInstruction string

// Shape only. IDs, boxes and intervals in generated results come from the
// actual request; private-photo rules may constrain them further.
const audienceDirectorImageExample = `[{"slot_id":1,"presenter":{"x":180,"y":0,"width":360,"height":640,"radius":0,"entry_rotation":0,"entry_frames":0},"background":"#17212B","layers":[{"kind":"image","box":{"x":60,"y":650,"width":600,"height":320,"radius":0,"entry_rotation":0,"entry_frames":0},"color":"#FFFFFF","text":"","delay_frames":0,"entry_x":0,"entry_y":0,"end_offset":48,"asset_index":1}]}]`

func audienceDirectorPromptPrefix(skill bool) string {
	instruction := audienceDirectorInstruction
	if skill {
		instruction = editorialRhythmSkillInstruction + "\n" + audienceDirectorSkillInstruction +
			"\nApply only workflow routes supported by the approved target cues. A route is editorial guidance, not authorization to call tools or bypass checks.\nValid staged-image result example (shape only): \n" + audienceDirectorImageExample +
			"\nUse the real slot, actual staged asset_index, and relative allowed window. The layer box is nested, and private-photo constraints supersede this example.\n"
	}
	return instruction + "\n" + audiencePreRenderInstruction + "\nEach staged asset description identifies its actual contents. The matched_cue field is only a retrieval hint: never use it as the image caption, never show a different number or claim, and do not present a synthetic source as documentary evidence.\n"
}

type processStages struct {
	Intro, Side, Stack directorWindow
}

// Numeric-looking technology names are not measurements. This narrow token
// matcher is used only for host-owned diagrams with explicit named variants;
// arbitrary model-selected numeric excerpts use the existing stricter guard.
func (c directorClock) technicalTerm(cue int, text string) (directorWindow, bool) {
	q := c.Cues[cue]
	if strings.Count(q.Text, text) != 1 || negatedVisual.MatchString(q.Text) {
		return directorWindow{}, false
	}
	lo := sort.Search(len(c.Words), func(i int) bool { return c.Words[i].Frame >= q.StartFrame })
	hi := sort.Search(len(c.Words), func(i int) bool { return c.Words[i].Frame >= q.EndFrame })
	var normalized strings.Builder
	var indexes []int
	for i := lo; i < hi; i++ {
		s := normalizedOnset(c.Words[i].Text)
		normalized.WriteString(s)
		for range len(s) {
			indexes = append(indexes, i)
		}
	}
	raw := normalized.String()
	want := normalizedOnset(text)
	off := strings.Index(raw, want)
	if off < 0 || off != strings.LastIndex(raw, want) {
		return directorWindow{}, false
	}
	isAdjacent := func(b byte) bool { return b == '.' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' }
	if off > 0 && isAdjacent(raw[off-1]) || off+len(want) < len(raw) && isAdjacent(raw[off+len(want)]) {
		return directorWindow{}, false
	}
	idx := indexes[off]
	return directorWindow{Cue: cue, Word: idx, Text: text, First: c.Words[idx].Frame, Until: q.EndFrame}, true
}

func (c directorClock) packagingEpisodes() []processStages {
	var out []processStages
	for i := 1; i < len(c.Cues); i++ {
		a, b := c.Cues[i-1], c.Cues[i]
		if b.StartFrame-a.EndFrame > 18 || b.EndFrame-a.StartFrame > 300 ||
			!strings.Contains(a.Text, "单颗芯片") || !strings.Contains(a.Text, "极限") || negatedVisual.MatchString(a.Text) ||
			!strings.Contains(b.Text, "堆叠") || !strings.Contains(b.Text, "2.5D") || !strings.Contains(b.Text, "3D") {
			continue
		}
		intro, ok1 := c.window(i-1, "单颗芯片", a.StartFrame, a.EndFrame)
		side, ok2 := c.technicalTerm(i, "2.5D")
		stack, ok3 := c.technicalTerm(i, "3D")
		if ok1 && ok2 && ok3 && side.First-intro.First >= directorLabelHold && stack.First-side.First >= directorLabelHold && stack.Until-stack.First >= directorLabelHold {
			out = append(out, processStages{intro, side, stack})
		}
	}
	return out
}

func packagingShape(kind int) videoingest.SceneGraphic {
	rect := func(x, y, w, h int, color string) videoingest.SceneGraphicElement {
		return videoingest.SceneGraphicElement{Kind: "rect", X: x, Y: y, Width: w, Height: h, Color: color}
	}
	const chip = "#248E83"
	const carrier = "#6B8395"
	base := rect(120, 680, 760, 100, carrier)
	e := []videoingest.SceneGraphicElement{base}
	switch kind {
	case 0:
		e = append(e, rect(360, 410, 280, 270, chip))
	case 1:
		e = append(e, rect(190, 430, 270, 250, chip), rect(540, 430, 270, 250, "#2C6D8C"))
	case 2:
		e = append(e, rect(360, 480, 280, 200, chip), rect(360, 280, 280, 200, "#2C6D8C"))
	}
	return videoingest.SceneGraphic{Elements: e}
}

// A presenter whose face track is unknown occupies a disjoint portrait zone
// instead of sharing its pixels with a card. Derive positions from the same
// canvas and caption boundary as the renderer, preserving the portrait
// aspect ratio. Smaller/non-portrait layouts simply fall back to the speaker.
type safeExplainerZones struct {
	Presenter, Panel, Graphic, Label videoingest.SceneBox
}

func explainerZones(l videoingest.SceneGeometryLimits) (safeExplainerZones, bool) {
	var z safeExplainerZones
	if l.CanvasWidth <= 0 || l.CanvasHeight <= 0 || l.LayerMaxY <= 0 || l.LayerMaxY > l.CanvasHeight || l.MinBoxSize <= 0 {
		return z, false
	}
	margin := max(l.MinBoxSize, l.CanvasWidth/32)
	panelH := min(l.CanvasHeight/5, l.LayerMaxY/3)
	panelY := l.LayerMaxY - margin - panelH
	presentH := panelY - 2*margin
	if presentH <= 0 {
		return z, false
	}
	presentW := presentH * l.CanvasWidth / l.CanvasHeight
	w := l.CanvasWidth - 2*margin
	// A tiny cluttered panel or postage-stamp presenter communicates less than
	// the original shot. Omit rather than relax the subtitle exclusion.
	if panelH < 8*l.MinBoxSize || w < 12*l.MinBoxSize || presentW < 10*l.MinBoxSize || presentH < 12*l.MinBoxSize {
		return z, false
	}
	z.Presenter = videoingest.SceneBox{X: (l.CanvasWidth - presentW) / 2, Y: margin, W: presentW, H: presentH}
	z.Panel = videoingest.SceneBox{X: margin, Y: panelY, W: w, H: panelH, Radius: min(margin, panelH/2)}
	labelH := max(2*l.MinBoxSize, panelH/5)
	z.Label = videoingest.SceneBox{X: 2 * margin, Y: panelY + margin/2, W: w - 2*margin, H: labelH}
	z.Graphic = videoingest.SceneBox{X: 2 * margin, Y: z.Label.Y + labelH, W: w - 2*margin, H: panelH - (z.Label.Y - panelY) - labelH - margin/2}
	if z.Graphic.W < l.MinBoxSize || z.Graphic.H < l.MinBoxSize {
		return safeExplainerZones{}, false
	}
	return z, true
}

func projectPackaging(slot sceneSlot, ep processStages, policy string) (reservedStoryboardShot, bool) {
	scene := videoingest.Scene{StartFrame: slot.StartFrame, EndFrame: slot.EndFrame, Presenter: videoingest.SceneBox{W: 720, H: 1280}, Background: "#142630"}
	zones := safeExplainerZones{
		Presenter: scene.Presenter,
		Panel:     videoingest.SceneBox{X: 82, Y: 685, W: 556, H: 265, Radius: 22},
		Graphic:   videoingest.SceneBox{X: 105, Y: 697, W: 510, H: 235},
		Label:     videoingest.SceneBox{X: 170, Y: 705, W: 380, H: 48},
	}
	if policy == audienceStoryboardPolicy {
		var ok bool
		zones, ok = explainerZones(videoingest.SceneGeometryContract())
		if !ok {
			return reservedStoryboardShot{}, false
		}
		scene.Presenter = zones.Presenter
		// Let the presenter occupy the frame until shortly before the first
		// explained word. An equal scale transformation preserves the portrait
		// aspect; the last pre-card key enters the computed disjoint viewport.
		const settleFrames int64 = 8
		if onset := ep.Intro.First - slot.StartFrame; onset >= settleFrames && ep.Intro.First+directorLabelHold <= slot.EndFrame {
			limits := videoingest.SceneGeometryContract()
			scene.Presenter = videoingest.SceneBox{W: limits.CanvasWidth, H: limits.CanvasHeight}
			base := videoingest.SceneKey{At: 0, Scale: 100, Opacity: 100, Ease: "none"}
			scene.PresenterMotion = append(scene.PresenterMotion, base)
			if at := onset - settleFrames; at > 0 {
				hold := base
				hold.At = int(at)
				scene.PresenterMotion = append(scene.PresenterMotion, hold)
			}
			scene.PresenterMotion = append(scene.PresenterMotion, videoingest.SceneKey{At: int(onset), Scale: (zones.Presenter.H*100 + limits.CanvasHeight/2) / limits.CanvasHeight, Opacity: 100, Y: zones.Presenter.Y + zones.Presenter.H/2 - limits.CanvasHeight/2, Ease: "power2.out"})
		}
	}

	// Preserve the same exact anchor across cue and slot boundaries. Keep
	// subtitles off the graphic, and do not carry a textual label beyond its
	// approved cue. Geometry is deliberately schematic, not claimed to scale.
	starts := []int64{ep.Intro.First, ep.Side.First, ep.Stack.First, ep.Stack.Until}
	for i := 0; i < 3; i++ {
		a, b := max(starts[i], slot.StartFrame), min(starts[i+1], slot.EndFrame)
		if b-a < directorLabelHold {
			continue
		}
		graphic := packagingShape(i)
		scene.Layers = append(scene.Layers, videoingest.SceneLayer{Kind: "shape", Color: "#E7F3F1", Box: zones.Panel, Delay: int(a - slot.StartFrame), End: int(b - slot.StartFrame)})
		scene.Layers = append(scene.Layers, videoingest.SceneLayer{Kind: "infographic", Color: "#258C83", Box: zones.Graphic, Graphic: &graphic, Delay: int(a - slot.StartFrame), End: int(b - slot.StartFrame)})
		var label directorWindow
		if i == 0 {
			label = ep.Intro
		} else if i == 1 {
			label = ep.Side
		} else {
			label = ep.Stack
		}
		if a == label.First && min(b, label.Until)-a >= directorLabelHold {
			scene.Layers = append(scene.Layers, videoingest.SceneLayer{Kind: "text", Color: "#143944", Text: label.Text, Box: zones.Label, Delay: int(a - slot.StartFrame), End: int(min(b, label.Until) - slot.StartFrame)})
		}
	}
	return reservedStoryboardShot{Scene: scene}, len(scene.Layers) > 0
}

func (c directorClock) audienceStoryboard(slots []sceneSlot, rule templaterules.Rule) map[int]reservedStoryboardShot {
	return c.audienceStoryboardForPolicy(slots, rule, audienceStoryboardPolicy)
}
func (c directorClock) audienceStoryboardForPolicy(slots []sceneSlot, rule templaterules.Rule, policy string) map[int]reservedStoryboardShot {
	out := c.storyboard(sourceBranchPolicy, slots)
	if policy == audienceSkillStoryboardPolicy {
		// The Skill owns the interpretation of topic-specific examples;
		// independently source-bound measured/ordered branches stay trusted.
		return out
	}
	suited := false
	for _, m := range rule.Mechanisms {
		if (m.Structure == "presenter-with-graphic" || m.Structure == "full-graphic") && m.Role == "explain" {
			suited = true
			break
		}
	}
	if !suited {
		return out
	}
	for _, ep := range c.packagingEpisodes() {
		for i, s := range slots {
			if _, exists := out[i]; exists {
				continue
			}
			if shot, ok := projectPackaging(s, ep, policy); ok {
				out[i] = shot
			}
		}
	}
	return out
}
