package videoingest

import (
	"errors"
	"os"
	"path/filepath"
)

// The exact pinned provider supplies GSAP. Never fetch remote script or
// accept a model-provided executable/path.
func stageSceneRuntime(h HyperFrames, assets string) error {
	if !filepath.IsAbs(h.Entry) {
		return errors.New("scene programs require the pinned installed HyperFrames entry")
	}
	path := filepath.Join(filepath.Dir(h.Entry), "..", "dist", "vendor", "npm", "gsap@3.14.2", "dist", "gsap.min.js")
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1000 || info.Size() > 512<<10 {
		return errors.New("pinned HyperFrames GSAP runtime not found")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(assets, "gsap.min.js"), raw, 0600)
}
