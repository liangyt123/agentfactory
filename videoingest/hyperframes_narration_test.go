package videoingest

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestPreserveNarrationRealFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	root := t.TempDir()
	makeMP4 := func(name, freq, audioCodec string) string {
		file := filepath.Join(root, name)
		args := []string{"-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=c=gray:s=160x288:r=30", "-f", "lavfi", "-i", "sine=sample_rate=48000:frequency=" + freq, "-t", "2", "-c:v", "libx264", "-threads", "1", "-c:a", audioCodec, file}
		if b, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
		return file
	}
	source := makeMP4("narrator.mp4", "690", "aac")
	video := makeMP4("rendered.mp4", "320", "aac")
	srcHash, err := narrationPCMHash(ctx, FFmpegToolchain{}, source)
	if err != nil {
		t.Fatal(err)
	}
	fakeHash, err := narrationPCMHash(ctx, FFmpegToolchain{}, video)
	if err != nil || srcHash == fakeHash {
		t.Fatal("fixture audio is not distinguishable", err)
	}
	result, proof, err := preserveNarration(ctx, FFmpegToolchain{}, source, video, root)
	if err != nil || proof.Mode != "exact_aac_copy" || proof.Packets < 90 || proof.TimeBase != "1/48000" || proof.PCMHash != srcHash || result == video {
		t.Fatal("source narration was not proven exact", proof, err)
	}
	nonAAC := makeMP4("other.mov", "220", "pcm_s16le")
	result, proof, err = preserveNarration(ctx, FFmpegToolchain{}, nonAAC, video, root)
	if err != nil || result != video || proof.Mode != "renderer_audio" || proof.Reason == "" {
		t.Fatal("unqualified audio route incorrectly labeled exact", proof, err)
	}
}
