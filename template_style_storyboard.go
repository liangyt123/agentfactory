package main

import (
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

const styledStoryboardPolicy = "audience-style/v1"

// templateDirectorSlots never lets reference timestamps split a target cue.
// For the opt-in style route, only already-verified target onset windows can
// add a boundary; insufficient separation retains the previous schedule.
func templateDirectorSlots(p videoingest.EditingPlan, r templaterules.Rule, c directorClock, policy string) []sceneSlot {
	base := templateSlotsWithCadence(p, r.MedianShotFrames, nil)
	if policy != styledStoryboardPolicy || r.Style == nil || r.Style.Asset == nil {
		return base
	}
	for _, ep := range c.packagingEpisodes() {
		a, b := ep.Intro.First, ep.Stack.Until
		for _, at := range []int64{a, b} {
			for i, s := range base {
				// Bounded coverage and enough space for movement as well as text hold.
				if s.StartFrame+18 > at || at > s.EndFrame-18 || len(base) >= 290 {
					continue
				}
				left, right := s, s
				left.EndFrame, right.StartFrame = at, at
				left.Captions, right.Captions = nil, nil
				for _, q := range s.Captions {
					if q.StartFrame < at {
						left.Captions = append(left.Captions, q)
					}
					if q.EndFrame > at {
						right.Captions = append(right.Captions, q)
					}
				}
				base = append(base[:i], append([]sceneSlot{left, right}, base[i+1:]...)...)
				break
			}
		}
	}
	return base
}

// The host's first supported takeover is an original, explicitly schematic
// evidence asset. Do not draw a replacement for an unsupported topic.
func (c directorClock) styledStoryboard(slots []sceneSlot, r templaterules.Rule) map[int]reservedStoryboardShot {
	out := c.audienceStoryboardForPolicy(slots, r, audienceStoryboardPolicy)
	if r.Style == nil {
		return out
	}
	if r.Style.Asset == nil {
		return out
	}
	limits := videoingest.SceneGeometryContract()
	full := videoingest.FullScenePresenter()
	zones, safeZones := explainerZones(limits)
	diameter := min(limits.CanvasWidth-2*limits.MinBoxSize, zones.Panel.Y-4*limits.MinBoxSize)
	diameter -= diameter % 2
	circ := videoingest.SceneBox{X: (limits.CanvasWidth - diameter) / 2, Y: 2 * limits.MinBoxSize, W: diameter, H: diameter, Radius: diameter / 2}
	for _, ep := range c.packagingEpisodes() {
		for i, s := range slots {
			if s.StartFrame < ep.Intro.First || s.EndFrame > ep.Stack.Until {
				continue
			}
			shot, ok := projectPackaging(s, ep, audienceStoryboardPolicy)
			if !ok {
				continue
			}
			// Never replace a previously grounded compare/numeric reservation.
			if prior, exists := out[i]; exists && !hasSchematicPanel(prior.Scene) {
				continue
			}
			sc := &shot.Scene
			for j := range sc.Layers {
				l := &sc.Layers[j]
				if l.Kind == "infographic" {
					l.AssetRole = "subject-evidence"
				}
			}
			if pal := r.Style.Palette; pal != nil {
				a := pal.Fallback()
				sc.Background = a.Background
				for j := range sc.Layers {
					l := &sc.Layers[j]
					switch l.Kind {
					case "shape":
						l.Color = a.Background
					case "text":
						l.Color = a.Body
					case "infographic":
						l.Color = a.Primary
						for k := range l.Graphic.Elements {
							e := &l.Graphic.Elements[k]
							e.Color = a.Primary
							if k > 0 {
								e.Color = a.Accent
							}
						}
					}
				}
			}
			if hand := r.Style.Continuity; hand != nil && s.EndFrame-s.StartFrame >= int64(hand.Frames)+directorLabelHold && safeZones && diameter >= 420 && circ.Y+circ.H <= zones.Panel.Y {
				sc.Presenter = circ
				sc.StylePresenterFit = true
				sc.PresenterMotion = nil
				if hand.Mode == "eased" && s.StartFrame == ep.Intro.First && i > 0 {
					// Claim the approach slot only when it is not already evidence-owned.
					// The exact source onset binds this edge to one episode. The source
					// video remains continuous even when a logical slot changes.
					if _, owned := out[i-1]; !owned {
						p := slots[i-1]
						out[i-1] = reservedStoryboardShot{Scene: videoingest.Scene{StartFrame: p.StartFrame, EndFrame: p.EndFrame, Presenter: full, Background: sc.Background}}
						sc.PresenterContinuity = &videoingest.PresenterContinuity{Frames: hand.Frames, From: full}
						layers := sc.Layers[:0]
						for _, l := range sc.Layers {
							l.Delay = max(hand.Frames, l.Delay)
							if l.End-l.Delay >= int(directorLabelHold) {
								layers = append(layers, l)
							}
						}
						sc.Layers = layers
						// Keep foreground outside the path of the expanding/shrinking
						// presenter; z-order is additional protection, not face guessing.
					}
				}
				// Only ease the release into a source-confirmed quiet head.
				if hand.Mode == "eased" && s.EndFrame == ep.Stack.Until && i+1 < len(slots) {
					next := slots[i+1]
					quiet := len(next.Captions) == 0 || next.Captions[0].StartFrame >= next.StartFrame+int64(hand.Frames)
					if _, owned := out[i+1]; !owned && quiet && next.EndFrame-next.StartFrame > int64(hand.Frames) {
						out[i+1] = reservedStoryboardShot{Scene: videoingest.Scene{StartFrame: next.StartFrame, EndFrame: next.EndFrame, Presenter: full, Background: sc.Background, PresenterContinuity: &videoingest.PresenterContinuity{Frames: hand.Frames, From: circ}}}
					}
				}
			}
			out[i] = shot
		}
	}
	return out
}

func hasSchematicPanel(s videoingest.Scene) bool {
	for _, l := range s.Layers {
		if l.Kind == "infographic" && l.Graphic != nil && len(l.Graphic.Elements) >= 2 && s.Background == "#142630" {
			return true
		}
	}
	return false
}

func publicDirectorStyle(r templaterules.Rule) map[string]any {
	if r.Style == nil {
		return nil
	}
	s := map[string]any{}
	if p := r.Style.Palette; p != nil {
		c := p.Fallback()
		s["semantic_palette"] = map[string]string{"background": c.Background, "primary": c.Primary, "body": c.Body, "accent": c.Accent}
	}
	if a := r.Style.Asset; a != nil {
		s["asset_role"] = a.Role
		s["target_trigger"] = a.Trigger
		s["missing_asset"] = a.Missing
	}
	if c := r.Style.Continuity; c != nil {
		s["continuity"] = strings.ReplaceAll(c.Role, "-", " ")
		s["target_handoff_frames"] = c.Frames
		s["handoff_mode"] = c.Mode
		s["handoff_provenance"] = c.Origin
	}
	return s
}
