package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalAestheticDecoderChecksEveryFrameAndFullPCM(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.mp4")
	ff := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=180x320:r=30", "-f", "lavfi", "-i", "sine=frequency=500:sample_rate=48000",
		"-t", "2", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", path)
	if msg, err := ff.CombinedOutput(); err != nil {
		t.Fatalf("encode actual reference fixture: %v %s", err, msg)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sha := digest(raw)
	got, err := fullPhoneDecode(t.Context(), path, sha, 60)
	if err != nil || got.Frames != 60 || got.AudioSamples < 95000 || got.AudioSamples > 98000 || got.PacketCount < 60 {
		t.Fatalf("actual synchronized continuous decode did not bind both streams: %+v %v", got, err)
	}
	if _, err = fullPhoneDecode(t.Context(), path, sha, 59); err == nil {
		t.Fatal("a clipped clock was accepted as the whole film")
	}
	if _, err = fullPhoneDecode(t.Context(), path, strings.Repeat("f", 64), 60); err == nil {
		t.Fatal("decoded evidence accepted for wrong video")
	}
	noAudio := filepath.Join(t.TempDir(), "noaudio.mp4")
	ff = exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", path, "-map", "0:v:0", "-c:v", "copy", noAudio)
	if msg, err := ff.CombinedOutput(); err != nil {
		t.Fatalf("remove audio: %v %s", err, msg)
	}
	raw, err = os.ReadFile(noAudio)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fullPhoneDecode(t.Context(), noAudio, digest(raw), 60); err == nil {
		t.Fatal("silent one-stream candidate qualified as a full A/V decode")
	}
}

func TestDecodedPacketClockRejectsOverlappingAndGappedAudio(t *testing.T) {
	for _, next := range []string{"512", "1184"} {
		clock := "#tb 0: 1/30\n#tb 1: 1/48000\n0,0,0,1,345600,00000000000000000000000000000000\n1,0,0,1024,2048,00000000000000000000000000000000\n1," + next + "," + next + ",1024,2048,00000000000000000000000000000000\n"
		if _, err := readFullDecode(strings.NewReader(clock), strings.Repeat("a", 64), 1); err == nil {
			t.Fatalf("discontinuous PCM timeline accepted: %s", next)
		}
	}
}
