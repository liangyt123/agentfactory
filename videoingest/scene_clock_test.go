package videoingest

import (
	"strconv"
	"strings"
	"testing"
)

func TestSceneClockNeverSchedulesAfterFrame(t *testing.T) {
	for frame := int64(0); frame < 1_000_000; frame += 13 {
		got, err := strconv.ParseFloat(gsapFrameTime(frame), 64)
		if err != nil || got > float64(frame)/30 || (frame > 0 && got <= float64(frame-1)/30) {
			t.Fatalf("out of interval for frame %d: %.9f", frame, got)
		}
	}
	p := EditingPlan{Frames: 60, SceneProgram: &SceneProgram{Scenes: []Scene{{StartFrame: 2, EndFrame: 60, Background: "#123456", Presenter: SceneBox{W: 720, H: 1280}, BackdropBlur: 2}}}}
	var html strings.Builder
	compileSceneProgram(&html, p)
	if strings.Count(html.String(), " },0.066666)") != 0 || strings.Count(html.String(), "},0.066666)") != 3 {
		t.Fatal("scene changes do not share cut clock")
	}
}
