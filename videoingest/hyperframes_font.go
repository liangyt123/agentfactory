package videoingest

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// A trusted operator may select an installed CJK font. Stage a local copy
// so HyperFrames never needs network font resolution or an implicit fallback.
func stageEditingFont(assets string) (string, error) {
	path := os.Getenv("AF_HF_FONT")
	if path == "" {
		if runtime.GOOS == "windows" {
			path = filepath.Join(os.Getenv("WINDIR"), "Fonts", "msyh.ttc")
		} else {
			path = "/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"
		}
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("AF_HF_FONT must identify an absolute installed font path")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1000 || info.Size() > 64<<20 {
		return "", errors.New("installed CJK font unavailable; set AF_HF_FONT")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if int64(len(raw)) != info.Size() {
		return "", errors.New("font changed during staging")
	}
	switch string(raw[:4]) {
	case "ttcf", "OTTO", "\x00\x01\x00\x00":
	default:
		return "", errors.New("AF_HF_FONT must be a TrueType/OpenType font or collection")
	}
	dest := filepath.Join(assets, "caption-font.ttc")
	if err := os.WriteFile(dest, raw, 0600); err != nil {
		return "", err
	}
	hash, _, err := hashSource(dest, 64<<20)
	return hash, err
}
