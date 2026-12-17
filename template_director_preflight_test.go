package main

import (
	"github.com/liangyt123/agentfactory/videoingest"
	"testing"
)

func TestDirectorRejectsDanglingNegationBeforeRender(t *testing.T) {
	c := directorClock{Cues: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 90, Text: "这不是国内和国外各占多少。"}}, Words: []sourceOnset{{0, "这"}, {4, "不是"}, {15, "国内"}, {21, "和"}, {28, "国外"}, {37, "各占"}, {51, "多少"}}}
	if _, ok := c.window(0, "不是", 0, 90); ok {
		t.Fatal("approved naked negation")
	}
	if _, ok := c.window(0, "不是国内和国外各占多少", 0, 90); !ok {
		t.Fatal("rejected a complete source-bound negation")
	}
}
func TestDirectorPrescreensReductionBeforeDelayedVisual(t *testing.T) {
	scene := videoingest.Scene{StartFrame: 204, EndFrame: 317, Presenter: videoingest.SceneBox{W: 306, H: 544}, Layers: []videoingest.SceneLayer{{Kind: "infographic", Delay: 65}}}
	if err := checkAudiencePreRender(scene); err == nil {
		t.Fatal("allowed two seconds without the focal graphic")
	}
	scene.Presenter = videoingest.SceneBox{W: 720, H: 1280}
	if err := checkAudiencePreRender(scene); err != nil {
		t.Fatal(err)
	}
	scene.Presenter = videoingest.SceneBox{W: 306, H: 544}
	scene.Layers[0].Delay = 8
	if err := checkAudiencePreRender(scene); err != nil {
		t.Fatal(err)
	}
}
