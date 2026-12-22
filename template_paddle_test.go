package main

import (
	"context"
	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"os"
	"testing"
)

func TestPaddleConfig(t *testing.T) {
	t.Setenv("AF_PADDLE_PYTHON", "")
	t.Setenv("AF_PADDLE_SCRIPT", "")
	input := map[string]any{}
	if addPaddleObservations(context.Background(), input, nil, nil) != nil || len(input) != 0 {
		t.Fatal("disabled provider changed request")
	}
	t.Setenv("AF_PADDLE_SCRIPT", "missing")
	if addPaddleObservations(context.Background(), input, nil, nil) == nil {
		t.Fatal("partial configuration ignored")
	}
}
func TestPaddleReferenceLive(t *testing.T) {
	path := os.Getenv("AF_PADDLE_TEST_MP4")
	if path == "" {
		t.Skip("requires private reference and local weights")
	}
	ctx := context.Background()
	var media []decisionMedia
	var stills []templateStill
	for _, f := range []int64{2111, 1451, 1452, 3775, 3776, 3777, 4636, 4637, 4638, 9160, 9209, 9227, 22519, 25037, 25051} {
		b, e := finevisual.SampleJPEG(ctx, path, f)
		if e != nil {
			t.Fatal(e)
		}
		media = append(media, decisionMedia{Bytes: b, Type: "image/jpeg"})
		stills = append(stills, templateStill{Frame: f, Image: artifact.Ref{SHA256: digest(b)}})
	}
	input := map[string]any{}
	if e := addPaddleObservations(ctx, input, media, stills); e != nil {
		t.Fatal(e)
	}
	if input["unverified_ocr"] == nil {
		t.Fatal("missing candidate observations")
	}
	samples := input["unverified_ocr"].(map[string]any)["samples"].([]map[string]any)
	if len(samples) != len(stills) {
		t.Fatal("missing source bindings")
	}
	row := func(i int) videoingest.PaddleResult { return samples[i]["candidate"].(videoingest.PaddleResult) }
	if row(0).Text != "" || len(row(0).Overlays) == 0 || row(4).Text != "" || row(5).Text != "必须买" {
		t.Fatal("subtitle, empty frame or independent quote regression")
	}

}
