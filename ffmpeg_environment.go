package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// configureFFmpegEnvironment makes an explicitly selected FFmpeg toolchain
// visible to every subprocess, including components that use exec.Command("ffmpeg").
// The setup scripts perform the same selection for interactive shells/tests.
func configureFFmpegEnvironment() error {
	selected := strings.TrimSpace(os.Getenv("AF_FFMPEG_BIN"))
	if selected == "" {
		return nil
	}
	if info, err := os.Stat(selected); err == nil && info.IsDir() {
		name := "ffmpeg"
		if filepath.Ext(os.Args[0]) == ".exe" {
			name += ".exe"
		}
		selected = filepath.Join(selected, name)
	}
	selected, err := filepath.Abs(selected)
	if err != nil {
		return fmt.Errorf("resolve AF_FFMPEG_BIN: %w", err)
	}
	info, err := os.Stat(selected)
	if err != nil || info.IsDir() {
		return fmt.Errorf("AF_FFMPEG_BIN is not an executable file: %s", selected)
	}
	binDir := filepath.Dir(selected)
	pathEntries := filepath.SplitList(os.Getenv("PATH"))
	if len(pathEntries) == 0 || !samePath(pathEntries[0], binDir) {
		pathEntries = append([]string{binDir}, pathEntries...)
		if err := os.Setenv("PATH", strings.Join(pathEntries, string(os.PathListSeparator))); err != nil {
			return fmt.Errorf("prepend FFmpeg directory to PATH: %w", err)
		}
	}
	if err := os.Setenv("AF_FFMPEG_BIN", selected); err != nil {
		return fmt.Errorf("set AF_FFMPEG_BIN: %w", err)
	}
	if probe := strings.TrimSpace(os.Getenv("AF_FFPROBE_BIN")); probe != "" {
		if probeInfo, statErr := os.Stat(probe); statErr != nil || probeInfo.IsDir() {
			return fmt.Errorf("AF_FFPROBE_BIN is not an executable file: %s", probe)
		}
		probeDir := filepath.Dir(probe)
		if !samePath(probeDir, binDir) {
			pathEntries = filepath.SplitList(os.Getenv("PATH"))
			pathEntries = append([]string{probeDir}, pathEntries...)
			if err := os.Setenv("PATH", strings.Join(pathEntries, string(os.PathListSeparator))); err != nil {
				return fmt.Errorf("prepend FFprobe directory to PATH: %w", err)
			}
		}
	}
	return verifyH264FFmpeg(selected)
}

func verifyH264FFmpeg(selected string) error {
	if strings.TrimSpace(selected) == "" {
		var err error
		selected, err = exec.LookPath("ffmpeg")
		if err != nil {
			return fmt.Errorf("FFmpeg unavailable; install a build with libx264 or set AF_FFMPEG_BIN: %w", err)
		}
	}
	cmd := exec.Command(selected, "-hide_banner", "-encoders")
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("inspect selected FFmpeg %s: %w", selected, err)
	}
	if !strings.Contains(string(output), "libx264") {
		return fmt.Errorf("selected FFmpeg lacks libx264: %s (select a full build with AF_FFMPEG_BIN)", selected)
	}
	return nil
}

func samePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
}
