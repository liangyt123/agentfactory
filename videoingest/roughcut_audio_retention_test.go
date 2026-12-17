package videoingest

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestRetainedPCMDetectsMissingSpeechAndInjectedPadding(t *testing.T) {
	const n = 4800
	pcm := make([]byte, n*2)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(5000*math.Sin(float64(i)*.07))))
	}
	// Keep 4700 source samples and add the remaining 100 samples of padding.
	edl := RoughCutEDL{SourceFrames: 3, OutputFrames: 3, Keep: []TimelineSpan{{Source: FrameRange{0, 3}, Output: FrameRange{0, 3}, AudioSource: &SampleRange{0, 4700}}}}
	out := append([]byte{}, pcm...)
	clear(out[9400:])
	dir := t.TempDir()
	write := func(name string, data []byte) *os.File {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	orig := write("source", pcm)
	check := func(name string, data []byte, pass bool) {
		t.Helper()
		r, err := measureRetainedPCM(context.Background(), orig, write(name, data), 1, edl)
		if err != nil || r.Passed != pass {
			t.Fatal(r, err)
		}
	}
	check("correct", out, true)
	missing := append([]byte{}, out...)
	clear(missing[:4800])
	check("missing", missing, false)
	injected := append([]byte{}, out...)
	copy(injected[9400:], pcm[:200])
	check("injected", injected, false)
}
