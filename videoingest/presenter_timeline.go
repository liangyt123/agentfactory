package videoingest

import (
	"fmt"
	"strings"
)

// The presenter timeline is a derived, private render instruction. It is never
// serialized, authored by the director, or a substitute for the signed inputs.
type presenterTimeline struct {
	scenes          []presenterSceneTimeline
	reveals, tables []presenterOp
}

type presenterSceneTimeline struct {
	before, after []presenterOp
}

type presenterOpKind uint8

const (
	presenterPose presenterOpKind = iota
	presenterHide
	presenterStageFit
	presenterCenter
	presenterFit
	presenterFitBackdrop
	presenterClearBackdrop
	presenterEntry
	presenterMotion
	presenterPush
	presenterReturn
	presenterLedger
	presenterLedgerExit
)

// The GSAP emitter accepts only this closed set of host-owned operations.
type presenterOp struct {
	kind  presenterOpKind
	at    int64
	box   SceneBox
	scene *Scene

	push                                              int64
	scale                                             int
	continuous, resetTilt, resetHeight, resetPosition bool
}

// Authored table pictures can have a silent gap between a lead and its first
// number. The camera nevertheless stays reserved for the complete interval.
func tablePresenterWindow(t SourceTable) (int64, int64, bool) {
	if len(t.Rows) == 0 {
		return 0, 0, false
	}
	return t.Open, t.Rows[len(t.Rows)-1].Until, true
}

func (p EditingPlan) validatePresenterOwnership() error {
	if p.SceneProgram == nil {
		return nil
	}
	for i, t := range p.SourceTables {
		start, end, ok := tablePresenterWindow(t)
		if !ok || t.LedgerPalette == nil {
			continue
		}
		overlaps := func(a, b int64) bool { return a < end && start < b }
		for _, s := range p.SceneProgram.Scenes {
			if !overlaps(s.StartFrame, s.EndFrame) {
				continue
			}
			r := privateImageRangeScene(p, s)
			var owner string
			switch {
			case !p.IsTableAsset(r.Asset) && (r.ExhibitInset || r.Stage != nil || r.FullGraphic || r.Document != nil && !r.Comparison):
				owner = "private exhibit"
			case s.PresenterContinuity != nil && overlaps(s.StartFrame, s.StartFrame+int64(s.PresenterContinuity.Frames)):
				owner = "presenter continuity"
			case s.Presenter.Entry > 0 && overlaps(s.StartFrame, s.StartFrame+int64(s.Presenter.Entry)):
				owner = "presenter entry"
			case len(s.PresenterMotion) > 0 && overlaps(s.StartFrame, s.StartFrame+int64(s.PresenterMotion[len(s.PresenterMotion)-1].At)):
				owner = "presenter motion"
			case !p.IsTableAsset(r.Asset) && s.PrivatePresenterDuringVisual && len(s.Layers) > 0:
				l := s.Layers[0]
				if overlaps(s.StartFrame+int64(l.Delay), s.StartFrame+sceneLayerEnd(l, s.EndFrame-s.StartFrame)) {
					owner = "private visual framing"
				}
			}
			if owner != "" {
				return fmt.Errorf("native table %d presenter [%d,%d) conflicts with %s in scene [%d,%d)", i, start, end, owner, s.StartFrame, s.EndFrame)
			}
		}
	}
	return nil
}

// Derive the one presenter program from the already verified scene, phrase and
// table plans. Native ledger cuts replace the base pose on their shared frame;
// preserving rotations X/Y from the replaced base reset avoids a stale tilt.
// Independent foregrounds and exhibit-only effects keep their original slots.
func buildPresenterTimeline(p EditingPlan) presenterTimeline {
	scenes := p.SceneProgram.Scenes
	out := presenterTimeline{scenes: make([]presenterSceneTimeline, len(scenes))}
	var fit, exhibitInset, photoStage bool
	for _, r := range p.PrivateImageRanges {
		exhibitInset = exhibitInset || r.ExhibitInset
		photoStage = photoStage || r.Stage != nil
	}
	for _, s := range scenes {
		fit = fit || s.PresenterContinuity != nil || s.StylePresenterFit
	}

	// This index is for the exact write frames only. Validation above uses
	// the entire ownership interval, not just these sparse reset positions.
	ownsCut := make(map[int64]int)
	for _, t := range p.SourceTables {
		start, end, ok := tablePresenterWindow(t)
		if !ok || t.LedgerPalette == nil {
			continue
		}
		frame := func(at int64) {
			ownsCut[at] = len(out.tables)
			out.tables = append(out.tables, presenterOp{kind: presenterLedger, at: at, continuous: p.LedgerContinuity})
		}
		frame(start)
		resetAtCut := false
		for _, s := range scenes {
			if start < s.StartFrame && s.StartFrame < end {
				frame(s.StartFrame)
			}
			resetAtCut = resetAtCut || s.StartFrame == end
		}
		if !p.LedgerContinuity {
			out.tables = append(out.tables, presenterOp{
				kind: presenterLedgerExit, at: end, resetHeight: !resetAtCut,
				resetPosition: !resetAtCut || !ledgerNextHasPresenterFit(p, end),
			})
		}
	}

	for i := range scenes {
		s := &scenes[i]
		r := privateImageRangeScene(p, *s)
		beat := &out.scenes[i]
		pose := func(b SceneBox, at int64) {
			if k, owned := ownsCut[at]; owned {
				out.tables[k].resetTilt = true
				return
			}
			beat.before = append(beat.before, presenterOp{kind: presenterPose, at: at, box: b})
		}
		before := func(k presenterOpKind) { beat.before = append(beat.before, presenterOp{kind: k, at: s.StartFrame}) }
		after := func(k presenterOpKind) {
			beat.after = append(beat.after, presenterOp{kind: k, at: s.StartFrame, box: s.Presenter, scene: s})
		}
		switch {
		case p.IsTableAsset(r.Asset):
			pose(FullScenePresenter(), s.StartFrame)
		case r.Stage != nil:
			pose(s.Presenter, s.StartFrame)
			if r.Stage.Treatment == "subject_takeover" {
				before(presenterHide)
			} else {
				before(presenterStageFit)
			}
		case r.EvidenceScene != nil:
			if r.ExhibitInset {
				pose(s.Presenter, s.StartFrame)
			} else {
				before(presenterHide)
			}
		case r.ExhibitInset:
			if r.ExhibitTiming != nil {
				pose(s.Presenter, s.StartFrame)
			}
		case r.FullGraphic || r.Document != nil && !r.Comparison:
			before(presenterHide)
		case s.PrivatePresenterDuringVisual:
			l := s.Layers[0]
			at, until := s.StartFrame+int64(l.Delay), s.StartFrame+sceneLayerEnd(l, s.EndFrame-s.StartFrame)
			if at > s.StartFrame {
				pose(FullScenePresenter(), s.StartFrame)
			}
			pose(s.Presenter, at)
			if until < s.EndFrame {
				pose(FullScenePresenter(), until)
			}
		default:
			pose(s.Presenter, s.StartFrame)
		}
		if s.Presenter.Entry > 0 {
			after(presenterEntry)
		}
		if !r.ExhibitInset && r.Stage == nil {
			_, tableCut := ownsCut[s.StartFrame]
			if (exhibitInset || photoStage) && !tableCut {
				after(presenterCenter)
			}
			if fit {
				if tableCut {
					after(presenterFitBackdrop)
				} else {
					after(presenterFit)
				}
			} else if exhibitInset {
				after(presenterClearBackdrop)
			}
		}
		if len(s.PresenterMotion) > 0 {
			after(presenterMotion)
		}
	}
	for _, r := range p.RhetoricalPresentation {
		out.reveals = append(out.reveals, presenterOp{kind: presenterPush, at: r.Turn, push: r.Push, scale: r.Scale}, presenterOp{kind: presenterReturn, at: r.Return})
	}
	return out
}

func emitPresenterOps(js *strings.Builder, ops []presenterOp) {
	for _, o := range ops {
		t, b := gsapFrameTime(o.at), o.box
		switch o.kind {
		case presenterPose:
			fmt.Fprintf(js, "tl.set('#presenter-wrap',{left:%d,top:%d,width:%d,height:%d,borderRadius:%d,x:0,y:0,z:0,rotationX:0,rotationY:0,rotation:0,scale:1,opacity:1},%s);", b.X, b.Y, b.W, b.H, b.Radius, t)
		case presenterHide:
			fmt.Fprintf(js, "tl.set('#presenter-wrap',{opacity:0},%s);", t)
		case presenterStageFit:
			fmt.Fprintf(js, "tl.set('#presenter',{left:'0%%',top:'0%%',width:'100%%',height:'100%%',objectFit:'cover',objectPosition:'50%% 48%%'},%s);", t)
		case presenterCenter:
			fmt.Fprintf(js, "tl.set('#presenter',{objectPosition:'50%% 50%%'},%s);", t)
		case presenterFit:
			compilePresenterContinuity(js, *o.scene)
		case presenterFitBackdrop:
			background := "transparent"
			if circularScenePresenter(b) {
				background = "#243344"
			}
			fmt.Fprintf(js, "tl.set('#presenter-wrap',{backgroundColor:'%s'},%s);", background, t)
		case presenterClearBackdrop:
			fmt.Fprintf(js, "tl.set('#presenter-wrap',{backgroundColor:'transparent'},%s);", t)
		case presenterEntry:
			fmt.Fprintf(js, "tl.fromTo('#presenter-wrap',{rotation:%d,scale:0.8},{rotation:0,scale:1,duration:%s,ease:'power2.out',immediateRender:false},%s);", b.Rotation, hfSeconds(int64(b.Entry)), t)
		case presenterMotion:
			compileSceneKeys(js, "presenter-wrap", o.at, o.scene.PresenterMotion)
		case presenterPush:
			fmt.Fprintf(js, "tl.fromTo('#presenter',{scale:1},{scale:%.2f,duration:%s,ease:'none',immediateRender:false},%s);", float64(o.scale)/100, hfSeconds(o.push), t)
		case presenterReturn:
			fmt.Fprintf(js, "tl.set('#presenter',{scale:1},%s);", t)
		case presenterLedger:
			height, matte, pos := ledgerPresenterHeight, "linear-gradient(#000 92%,transparent)", "50% 45%"
			if o.continuous {
				height, matte, pos = 1280, "none", "50% 50%"
			}
			tilt := ""
			if o.resetTilt {
				tilt = ",rotationX:0,rotationY:0"
			}
			fmt.Fprintf(js, "tl.set('#presenter-wrap',{left:0,top:0,width:720,height:%d,borderRadius:0,x:0,y:0,z:0%s,scale:1,rotation:0,opacity:1,maskImage:'%s'},%s);tl.set('#presenter',{left:'0%%',top:'0%%',width:'100%%',height:'100%%',objectFit:'cover',objectPosition:'%s'},%s);", height, tilt, matte, t, pos, t)
		case presenterLedgerExit:
			// At a cut the next scene owns the pose and fit. Only clear the
			// outgoing matte, and reset height/position when the old cut did.
			fmt.Fprintf(js, "tl.set('#presenter-wrap',{maskImage:'none'},%s);", t)
			if o.resetHeight {
				fmt.Fprintf(js, "tl.set('#presenter-wrap',{height:1280},%s);", t)
			}
			if o.resetPosition {
				fmt.Fprintf(js, "tl.set('#presenter',{objectPosition:'50%% 50%%'},%s);", t)
			}
		}
	}
}

func ledgerNextHasPresenterFit(p EditingPlan, end int64) bool {
	for _, s := range p.SceneProgram.Scenes {
		if s.StartFrame == end {
			r := privateImageRangeScene(p, s)
			return r.Stage != nil || r.ExhibitInset || s.PresenterContinuity != nil || s.StylePresenterFit
		}
	}
	return false
}
