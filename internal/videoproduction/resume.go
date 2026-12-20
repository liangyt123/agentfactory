package videoproduction

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	OriginalASRRefFile         = "single-pass-original-asr-ref.json"
	ResumeSchema               = "agentfactory.video-resume/v1"
	ResumeIdentityFile         = "resume-source.json"
	ResumeASRFile              = "source-asr-plan-ref.json"
	ResumeRoughFile            = "accepted-roughcut-ref.json"
	ResumeTemplateMeasuredFile = "template-measured-ref.json"
	ResumeTemplateVisualFile   = "template-visual-ref.json"
	ResumeTemplateMotionFile   = "template-motion-ref.json"
	ResumeTemplateProfileFile  = "template-profile-ref.json"
	ResumeFinePlanFile         = "accepted-editing-plan-ref.json"
)

type ResumeIdentity struct {
	Schema       string  `json:"schema"`
	SourceSHA256 string  `json:"source_sha256"`
	Language     string  `json:"language"`
	ResumedFrom  *string `json:"resumed_from,omitempty"`
}

type ResumeSelection struct {
	Root, ASRPlan, OriginalASR, Roughcut, TemplateProfile, FinePlan string
}

// Use a new output directory, never resume by overwriting an old render.
// Prefer the most advanced completed checkpoint, not a run report's status.
func SelectResume(prior, output string, guard func(string) error) (ResumeSelection, error) {
	var out ResumeSelection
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
	if guard != nil {
		if err := guard(resolved); err != nil {
			return out, err
		}
	}
	out.Root = resolved
	// Missing checkpoints are normal after interruption; malformed ones are
	// not a reason to silently execute a more expensive earlier stage.
	if _, err := ReadCheckpoint(filepath.Join(resolved, ResumeIdentityFile)); err != nil {
		return ResumeSelection{}, fmt.Errorf("prior run identity: %w", err)
	}
	if err := selectSourceCheckpoint(resolved, &out); err != nil {
		return ResumeSelection{}, err
	}
	for _, name := range []string{ResumeTemplateProfileFile, ResumeTemplateMotionFile, ResumeTemplateVisualFile, ResumeTemplateMeasuredFile} {
		path := filepath.Join(resolved, name)
		if _, err := ReadCheckpoint(path); err == nil {
			out.TemplateProfile = path
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return ResumeSelection{}, fmt.Errorf("invalid video checkpoint %s: %w", name, err)
		}
	}
	fine := filepath.Join(resolved, ResumeFinePlanFile)
	if _, err := ReadCheckpoint(fine); err == nil {
		if out.Roughcut == "" || filepath.Base(out.TemplateProfile) != ResumeTemplateProfileFile {
			return ResumeSelection{}, errors.New("editing checkpoint requires accepted roughcut and complete template evidence")
		}
		out.FinePlan = fine
	} else if !errors.Is(err, os.ErrNotExist) {
		return ResumeSelection{}, fmt.Errorf("invalid editing checkpoint: %w", err)
	}

	return out, nil
}

// HasSourceCheckpoint uses SelectResume's precedence and decoder. It
// cannot authorize resume; the caller still runs the source-bound CLI guards.
func HasSourceCheckpoint(prior string) (bool, error) {
	var out ResumeSelection
	if err := selectSourceCheckpoint(prior, &out); err != nil {
		return false, err
	}
	return out.Roughcut != "" || out.ASRPlan != "" || out.OriginalASR != "", nil
}

func selectSourceCheckpoint(resolved string, out *ResumeSelection) error {
	for _, item := range []struct {
		name string
		dest *string
	}{
		{ResumeRoughFile, &out.Roughcut},
		{ResumeASRFile, &out.ASRPlan},
	} {
		path := filepath.Join(resolved, item.name)
		if _, err := ReadCheckpoint(path); err == nil {
			*item.dest = path
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("invalid video checkpoint %s: %w", item.name, err)
		}
	}
	if out.Roughcut == "" && out.ASRPlan == "" {
		path := filepath.Join(resolved, OriginalASRRefFile)
		if _, err := ReadCheckpoint(path); err == nil {
			out.OriginalASR = path
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("invalid single-pass ASR checkpoint: %w", err)
		}
	}
	return nil
}
func ReadCheckpoint(path string) ([]byte, error) {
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

func CheckResumeIdentity(prior string, current ResumeIdentity) error {
	raw, err := ReadCheckpoint(filepath.Join(prior, ResumeIdentityFile))
	if err != nil {
		return err
	}
	var previous ResumeIdentity
	if err := json.Unmarshal(raw, &previous); err != nil {
		return err
	}
	if previous.Schema != current.Schema || previous.SourceSHA256 != current.SourceSHA256 || previous.Language != current.Language ||
		current.Schema != ResumeSchema || len(current.SourceSHA256) != 64 || current.Language == "" {
		return errors.New("prior video source or ASR language differs")
	}
	return nil
}
