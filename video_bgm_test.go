package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

func TestNativeBGMExactPicturesAndPreservedNarration(t *testing.T) {
	root := t.TempDir()
	mp4, wav, approval := filepath.Join(root, "source.mp4"), filepath.Join(root, "music.wav"), filepath.Join(root, "approval.yaml")
	requireFFmpeg := func(args ...string) {
		t.Helper()
		if b, e := exec.Command("ffmpeg", append([]string{"-nostdin", "-v", "error"}, args...)...).CombinedOutput(); e != nil {
			t.Fatalf("%v: %s", e, b)
		}
	}
	requireFFmpeg("-f", "lavfi", "-i", "testsrc2=size=180x320:rate=30", "-f", "lavfi", "-i", "aevalsrc=if(between(t\\,2\\,4)\\,0.13*sin(2*PI*380*t)\\,0):s=48000", "-t", "8", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", "-c:a", "aac", mp4)
	requireFFmpeg("-f", "lavfi", "-i", "sine=f=220:r=48000", "-t", "8", "-ac", "2", "-c:a", "pcm_s16le", wav)
	hash := func(f string) string {
		t.Helper()
		x, e := os.ReadFile(f)
		if e != nil {
			t.Fatal(e)
		}
		return digest(x)
	}
	rights := musicRights{Schema: "agentfactory.music-approval/v1", SHA: hash(wav), Source: "original-generated-local", Creator: "Deterministic test waveform", Rights: "authorized-original-background", Usage: "video-background", Kind: "instrumental", Recipe: digest([]byte("test: 220 Hz at clock"))}
	y, e := strictyaml.Encode(rights)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(approval, y, 0600); e != nil {
		t.Fatal(e)
	}
	p := func(dst, pin, videoSHA string) []string {
		return []string{"-video", mp4, "-video-sha256", videoSHA, "-bgm-music", wav, "-bgm-approval", approval, "-bgm-approval-sha256", pin, "-output", filepath.Join(root, dst)}
	}
	var out bytes.Buffer
	if e = runVideoBGMReview(p("verified", digest(y), hash(mp4)), &out); e != nil {
		t.Fatal(e)
	}
	var r struct {
		Status, Candidate string
		musicCandidateResult
	}
	if e = json.Unmarshal(out.Bytes(), &r); e != nil || r.Status != "music_review_candidate_only_no_release_verdict" || r.Receipt.VideoSHA != hash(r.Candidate) ||
		r.Receipt.DrySHA != hash(mp4) || r.Receipt.Frames != 240 || r.Receipt.Samples != 384000 || !r.Receipt.Validate(r.Receipt.VideoSHA, 240) {
		t.Fatalf("unexpected node/film evidence: %s: %v", out.Bytes(), e)
	}
	if e = runVideoBGMReview(p("wrong-approval", digest([]byte("different")), hash(mp4)), &out); e == nil {
		t.Fatal("changed approval authorized native render")
	}
	if e = runVideoBGMReview(p("wrong-source", digest(y), hash(wav)), &out); e == nil {
		t.Fatal("different dry movie authorized")
	}
	if _, e = os.Stat(filepath.Join(root, "wrong-source", "review.mp4")); !os.IsNotExist(e) {
		t.Fatal("failed music run exposed movie as candidate")
	}
	originalSHA := hash(wav)
	requireFFmpeg("-y", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-t", "8", "-c:a", "pcm_s16le", wav)
	if hash(wav) == originalSHA {
		t.Fatal("fixture is not changed")
	}
	if e = runVideoBGMReview(p("graft", digest(y), hash(mp4)), &out); e == nil {
		t.Fatal("old music approval matched changed WAV")
	}
	rights.SHA = hash(wav)
	silent, err := strictyaml.Encode(rights)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(approval, silent, 0600); err != nil {
		t.Fatal(err)
	}
	if e = runVideoBGMReview(p("licensed-silence", digest(silent), hash(mp4)), &out); e == nil {
		t.Fatal("approved but empty bed was misreported as music")
	}
	if e = runVideoBGMReview([]string{"-video", mp4, "-video-sha256", hash(mp4), "-output", filepath.Join(root, "missing")}, &out); e == nil {
		t.Fatal("BGM-less export accepted")
	}
	t.Log(fmt.Sprintf("render evidence: voice %+v, music duck %.2f dB, true peak %.2f dBTP", r.Receipt.Narration, r.Receipt.DuckDB, r.Receipt.TruePeakDBFS))
}
