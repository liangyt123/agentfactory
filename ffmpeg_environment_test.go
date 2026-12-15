package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConfigureFFmpegEnvironmentSelectsAndValidatesEncoder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX executable script")
	}
	dir := t.TempDir()
	ffmpeg := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(ffmpeg, []byte("#!/bin/sh\nprintf ' V....D libx264 H.264 encoder\\n'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	oldPath, hadPath := os.LookupEnv("PATH")
	oldBin, hadBin := os.LookupEnv("AF_FFMPEG_BIN")
	oldProbe, hadProbe := os.LookupEnv("AF_FFPROBE_BIN")
	t.Cleanup(func() {
		restoreEnv(t, "PATH", oldPath, hadPath)
		restoreEnv(t, "AF_FFMPEG_BIN", oldBin, hadBin)
		restoreEnv(t, "AF_FFPROBE_BIN", oldProbe, hadProbe)
	})
	t.Setenv("AF_FFMPEG_BIN", dir)
	t.Setenv("AF_FFPROBE_BIN", "")
	if err := configureFFmpegEnvironment(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("AF_FFMPEG_BIN"); got != ffmpeg {
		t.Fatalf("AF_FFMPEG_BIN = %q, want %q", got, ffmpeg)
	}
	if got := filepath.SplitList(os.Getenv("PATH"))[0]; !samePath(got, dir) {
		t.Fatalf("PATH prefix = %q, want %q", got, dir)
	}

	if err := os.WriteFile(ffmpeg, []byte("#!/bin/sh\nprintf ' V....D mpeg4 MPEG-4 encoder\\n'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := configureFFmpegEnvironment(); err == nil || !strings.Contains(err.Error(), "lacks libx264") {
		t.Fatalf("expected missing libx264 error, got %v", err)
	}
}

func restoreEnv(t *testing.T, key, value string, existed bool) {
	t.Helper()
	if existed {
		if err := os.Setenv(key, value); err != nil {
			t.Errorf("restore %s: %v", key, err)
		}
		return
	}
	if err := os.Unsetenv(key); err != nil {
		t.Errorf("unset %s: %v", key, err)
	}
}
