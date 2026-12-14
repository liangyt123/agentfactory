package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	videoResumeIdentityFile = "resume-source.json"
	videoResumeASRFile      = "source-asr-plan-ref.json"
	videoResumeRoughFile    = "accepted-roughcut-ref.json"
)

type videoResumeIdentity struct {
	Schema       string `json:"schema"`
	SourceSHA256 string `json:"source_sha256"`
	Language     string `json:"language"`
}

type videoResumeSelection struct {
	Root, ASRPlan, Roughcut string
}

// Use a new output directory, never resume by overwriting an old render.
// Prefer the most advanced completed checkpoint, not a run report's status.
func selectVideoResume(prior, output string) (videoResumeSelection, error) {
	var out videoResumeSelection
	if !filepath.IsAbs(prior) {
		return out, errors.New("resume-from requires an absolute prior run directory")
	}
	prior = filepath.Clean(prior)
	info, err := os.Lstat(prior)
	if err != nil || !info.IsDir() {
		return out, errors.New("prior video run must be a real directory")
	}
	resolved, err := filepath.EvalSymlinks(prior)
	if err != nil {
		return out, err
	}
	absOutput, err := filepath.Abs(output)
	if err != nil {
		return out, err
	}
	if absOutput == prior || absOutput == resolved {
		return out, errors.New("resume requires a fresh output directory")
	}
	if _, err := os.Lstat(filepath.Join(prior, "final.mp4")); !errors.Is(err, os.ErrNotExist) {
		return out, errors.New("prior run already has final.mp4 or its status cannot be determined")
	}
	out.Root = resolved
	// Missing checkpoints are normal after interruption; malformed ones are
	// not a reason to silently execute a more expensive earlier stage.
	if _, err := readVideoResumeFile(filepath.Join(resolved, videoResumeIdentityFile)); err != nil {
		return videoResumeSelection{}, fmt.Errorf("prior run identity: %w", err)
	}
	for _, item := range []struct {
		name string
		dest *string
	}{
		{videoResumeRoughFile, &out.Roughcut},
		{videoResumeASRFile, &out.ASRPlan},
	} {
		path := filepath.Join(resolved, item.name)
		if _, err := readVideoResumeFile(path); err == nil {
			*item.dest = path
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return videoResumeSelection{}, fmt.Errorf("invalid video checkpoint %s: %w", item.name, err)
		}
	}
	return out, nil
}

func readVideoResumeFile(path string) ([]byte, error) {
	const limit = 64 << 10
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, errors.New("checkpoint must be a bounded regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() || !json.Valid(raw) {
		return nil, errors.New("checkpoint changed or is not valid JSON")
	}
	return raw, nil
}

func checkVideoResumeIdentity(prior string, current videoResumeIdentity) error {
	raw, err := readVideoResumeFile(filepath.Join(prior, videoResumeIdentityFile))
	if err != nil {
		return err
	}
	var previous videoResumeIdentity
	if err := json.Unmarshal(raw, &previous); err != nil {
		return err
	}
	if previous != current || current.Schema != "agentfactory.video-resume/v1" || len(current.SourceSHA256) != 64 || current.Language == "" {
		return errors.New("prior video source or ASR language differs")
	}
	return nil
}
