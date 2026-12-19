package videoingest

import (
	"errors"
	"fmt"
	"strings"
)

type PrivateExhibitTiming struct {
	Dwell  int64 `json:"exhibit_first_frames"`
	Enter  int64 `json:"masked_entry_frames"`
	Stable int64 `json:"stable_frames"`
	Exit   int64 `json:"related_dissolve_frames"`
}

func (p *PrivateExhibitTiming) valid(frames int64) bool {
	return p != nil && p.Dwell > 0 && p.Enter > 0 && p.Enter <= 30 && p.Stable >= 12 && p.Exit >= 0 && p.Exit <= 30 && p.Dwell+p.Enter+p.Stable+p.Exit == frames
}

// PrivateExhibitInsetBoxes keeps the uncropped exhibit distinct from the
// presenter and captions. The same exhibit supplies the surrounding backdrop.
func PrivateExhibitInsetBoxes(comparison bool) (image, presenter SceneBox) {
	image = SceneBox{X: 24, Y: 374, W: 672, H: 350}
	if comparison {
		image, _ = PrivateDocumentaryComparisonBoxes()
	}
	return image, SceneBox{X: 35, Y: 63, W: 183, H: 183, Radius: 91}
}

// A large central inset with a single graphic directly below it uses the
// template's full-bleed visual hierarchy while clearing the original captions.
func CenteredExhibitBoxes() (image, presenter SceneBox) {
	return SceneBox{X: 24, Y: 430, W: 672, H: 350}, SceneBox{X: 192, Y: 62, W: 336, H: 336, Radius: 168}
}

func compilePrivateExhibitInset(b, js *strings.Builder, r PrivateImageRange, scene int) {
	file := editingAssetFilename(r.Asset - 1)
	if r.Comparison {
		file = editingDocumentFilename(r.Asset - 1)
	}
	bg := fmt.Sprintf("scene-%03d-exhibit-backdrop", scene)
	if r.EvidenceScene == nil && r.NativeRoute == nil {
		fmt.Fprintf(b, `<img id="%s" class="clip" src="assets/%s" alt="" data-start="%s" data-duration="%s" data-track-index="32" data-layout-allow-overlap="true" style="left:0;top:0;width:720px;height:1280px;z-index:1;object-fit:cover;filter:blur(20px) brightness(.4)">`,
			bg, file, hfSeconds(r.Start), hfSeconds(r.End-r.Start))
		if r.CenteredExhibit {
			fmt.Fprintf(b, `<div id="exhibit-depth-%d" class="clip" aria-hidden="true" data-start="%s" data-duration="%s" data-track-index="39" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:2;background:radial-gradient(ellipse at 50%% 47%%,transparent 30%%,#07121Eaa 84%%)"><svg viewBox="0 0 720 1280" width="720" height="1280"><path d="M110 747h500l67 133H43z" fill="#112B3594" stroke="#355962"/><path d="M43 880h634M153 828h414M130 902l-66 92m526-92 66 92" fill="none" stroke="#42616A" opacity=".6"/></svg></div>`,
				scene, hfSeconds(r.Start), hfSeconds(r.End-r.Start))
		}
	}
	at := gsapFrameTime(r.Start)
	fmt.Fprintf(js, "tl.set('#presenter',{left:0,top:0,width:'100%%',height:'100%%',objectFit:'cover',objectPosition:'50%% 48%%'},%s);", at)
	fmt.Fprintf(js, "tl.set('#presenter-wrap',{opacity:0,backgroundColor:'#101722'},%s);", at)
	p := r.ExhibitTiming
	enter := gsapFrameTime(r.Start + p.Dwell)
	fmt.Fprintf(js, "tl.set('#presenter-wrap',{opacity:1,x:720},%s);", enter)
	fmt.Fprintf(js, "tl.to('#presenter-wrap',{x:0,duration:%s,ease:'power2.out'},%s);", hfSeconds(p.Enter), enter)
	if p.Exit > 0 {
		// Hand off foregrounds, not a transparent card over a face. Hold
		// the existing background through the full measured transition:
		// the card and circle finish exiting before the single presenter
		// grows to full screen. No foreground receives new content.
		start := r.End - p.Exit
		clear := (p.Exit + 2) / 3
		at := gsapFrameTime(start)
		handoff := gsapFrameTime(start + clear)
		fmt.Fprintf(js, "tl.to(['#scene-%03d-layer-00','#presenter-wrap'],{opacity:0,duration:%s,ease:'none'},%s);", scene, hfSeconds(clear), at)
		box := FullScenePresenter()
		fmt.Fprintf(js, "tl.set('#presenter-wrap',{left:%d,top:%d,width:%d,height:%d,borderRadius:%d,opacity:0},%s);", box.X, box.Y, box.W, box.H, box.Radius, handoff)
		fmt.Fprintf(js, "tl.set('#presenter',{objectPosition:'50%% 50%%'},%s);", handoff)
		fmt.Fprintf(js, "tl.to('#presenter-wrap',{opacity:1,duration:%s,ease:'none'},%s);", hfSeconds(p.Exit-clear), handoff)
	}
}

// exhibitProgressionEnds does not set any new cues. It keeps the exact
// first-state backdrop and the same presenter alive until the last state.
func exhibitProgressionEnds(ranges []PrivateImageRange) map[string]int64 {
	ends := map[string]int64{}
	for _, r := range ranges {
		if r.ExhibitGroup != "" {
			ends[r.ExhibitGroup] = r.End
		}
	}
	return ends
}

func validateExhibitProgressions(plan EditingPlan) error {
	ends := exhibitProgressionEnds(plan.PrivateImageRanges)
	seen := map[string]bool{}
	var prev PrivateImageRange
	for _, r := range plan.PrivateImageRanges {
		if r.ExhibitGroup != "" {
			if !r.ExhibitInset || (prev.ExhibitGroup == r.ExhibitGroup && prev.CenteredExhibit != r.CenteredExhibit) || r.Comparison || r.Document != nil || r.Asset < 1 ||
				r.Asset > len(plan.Assets) || !plan.Assets[r.Asset-1].Synthetic {
				return errors.New("exhibit progression must keep approved illustrated states separate from documentary evidence")
			}
			first := prev.ExhibitGroup != r.ExhibitGroup
			if first {
				if seen[r.ExhibitGroup] || r.End >= ends[r.ExhibitGroup] ||
					!r.ExhibitTiming.valid(ends[r.ExhibitGroup]-r.Start) || r.ExhibitTiming.Exit != 0 {
					return errors.New("exhibit progression needs one measured entrance and a hard exit")
				}
				seen[r.ExhibitGroup] = true
			} else if prev.End != r.Start || r.ExhibitTiming != nil {
				return errors.New("exhibit progression states must be continuous without restarting the presenter")
			}
		}
		prev = r
	}
	return nil
}
