package videoingest

import (
	"errors"
	"fmt"
	"strings"
)

// DataCardPreview is a separately witnessed host layout family. It is not
// serialized into EditingPlan, writable by the model, or used as a global cut.
type DataCardPreview struct{ Start, End int64 }

func (c *DataCardPreview) validate(p EditingPlan) error {
	if c == nil {
		return nil
	}
	if p.OpeningBackdrop != nil || p.SceneProgram != nil || p.SceneImagesOnly || len(p.Assets) != 0 || len(p.Cards) != 0 ||
		p.Layout != "full" || c.Start < 6 || c.End-c.Start < 20 || c.End-c.Start > 180 || c.End > p.Frames-6 {
		return errors.New("invalid or overlapping native data-card preview")
	}
	return nil
}

func compileDataCardPreview(b *strings.Builder, p EditingPlan) {
	var timeline strings.Builder
	emitDataCardPreview(b, &timeline, p.DataCardPreview, "host-data-card", "host-card-panel")
	emitHostTimeline(b, &timeline)
}
func emitDataCardPreview(b, timeline *strings.Builder, c *DataCardPreview, cardID, panelID string) {
	// No source figures, copied values, title, plot geometry or data claims.
	fmt.Fprintf(b, `<div id="%s" class="clip" style="left:0;top:0;width:720px;height:1280px;background:#080b10;z-index:0" data-start="%s" data-duration="%s" data-track-index="32" data-layout-allow-overlap="true"><div id="%s" style="position:absolute;left:76px;top:176px;width:568px;height:742px;background:#d7dee4;color:#15222d;border:3px solid #86c9f4;border-radius:6px;box-shadow:0 0 18px #64a7cf;opacity:0;text-align:center"><strong style="display:block;padding-top:200px;font-size:54px">结构示意</strong><p style="font-size:34px">不含数值</p></div></div>`, cardID, hfSeconds(c.Start), hfSeconds(c.End-c.Start), panelID)
	fmt.Fprintf(timeline, "tl.set('#presenter-wrap',{opacity:0},%s);", gsapFrameTime(c.Start))
	// Host applies exactly four dark frames and a verified five-frame rise.
	for i := int64(0); i < 5; i++ {
		fmt.Fprintf(timeline, "tl.set('#%s',{opacity:%.1f},%s);", panelID, float64(i+1)/5, gsapFrameTime(c.Start+4+i))
	}
	fmt.Fprintf(timeline, "tl.set('#presenter-wrap',{opacity:1},%s);", gsapFrameTime(c.End))
}
