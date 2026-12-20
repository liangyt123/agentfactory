package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	videoResumeIdentityFile         = "resume-source.json"
	videoResumeASRFile              = "source-asr-plan-ref.json"
	videoResumeRoughFile            = "accepted-roughcut-ref.json"
	videoResumeTemplateMeasuredFile = "template-measured-ref.json"
	videoResumeTemplateVisualFile   = "template-visual-ref.json"
	videoResumeTemplateMotionFile   = "template-motion-ref.json"
	videoResumeTemplateProfileFile  = "template-profile-ref.json"
	videoResumeFinePlanFile         = "accepted-editing-plan-ref.json"
)

type videoResumeIdentity struct {
	Schema       string  `json:"schema"`
	SourceSHA256 string  `json:"source_sha256"`
	Language     string  `json:"language"`
	ResumedFrom  *string `json:"resumed_from,omitempty"`
}

type videoResumeSelection struct {
	Root, ASRPlan, OriginalASR, Roughcut, TemplateProfile, FinePlan string
}

type videoTemplateCheckpoint struct {
	Schema      string       `json:"schema"`
	TemplateSHA string       `json:"template_sha256"`
	Stage       string       `json:"stage"`
	Profile     artifact.Ref `json:"profile"`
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
	if err := blockVideoSkillRetry(resolved); err != nil {
		return out, err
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
	if out.Roughcut == "" && out.ASRPlan == "" {
		path := filepath.Join(resolved, originalASRRefFile)
		if _, err := readVideoResumeFile(path); err == nil {
			out.OriginalASR = path
		} else if !errors.Is(err, os.ErrNotExist) {
			return videoResumeSelection{}, fmt.Errorf("invalid single-pass ASR checkpoint: %w", err)
		}
	}
	for _, name := range []string{videoResumeTemplateProfileFile, videoResumeTemplateMotionFile, videoResumeTemplateVisualFile, videoResumeTemplateMeasuredFile} {
		path := filepath.Join(resolved, name)
		if _, err := readVideoResumeFile(path); err == nil {
			out.TemplateProfile = path
			break
		} else if !errors.Is(err, os.ErrNotExist) {
			return videoResumeSelection{}, fmt.Errorf("invalid video checkpoint %s: %w", name, err)
		}
	}
	fine := filepath.Join(resolved, videoResumeFinePlanFile)
	if _, err := readVideoResumeFile(fine); err == nil {
		if out.Roughcut == "" || filepath.Base(out.TemplateProfile) != videoResumeTemplateProfileFile {
			return videoResumeSelection{}, errors.New("editing checkpoint requires accepted roughcut and complete template evidence")
		}
		out.FinePlan = fine
	} else if !errors.Is(err, os.ErrNotExist) {
		return videoResumeSelection{}, fmt.Errorf("invalid editing checkpoint: %w", err)
	}

	return out, nil
}

// Include earlier run directories in source-bound media lookup. A resumed
// editing plan can reference media in a prior output directory. New runs
// publish their immediate parent at startup; older runs used the exit report.
func videoResumeMediaRoots(root string) ([]string, error) {
	roots := []string{}
	seen := map[string]bool{}
	current := filepath.Clean(root)
	for depth := 0; current != ""; depth++ {
		if depth >= 16 || seen[current] || !filepath.IsAbs(current) {
			return nil, errors.New("invalid or cyclic video resume ancestry")
		}
		info, err := os.Lstat(current)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("video resume ancestor must be a real directory")
		}
		resolved, err := filepath.EvalSymlinks(current)
		if err != nil || resolved != current {
			return nil, errors.New("video resume ancestor is not canonical")
		}
		seen[current] = true
		roots = append(roots, current)
		parent, err := videoResumeParent(current)
		if err != nil {
			return nil, err
		}
		if parent == "" {
			break
		}
		if !filepath.IsAbs(parent) || filepath.Clean(parent) != parent {
			return nil, errors.New("video resume ancestry path is not absolute and canonical")
		}
		current = parent
	}
	return roots, nil
}

func videoResumeParent(root string) (string, error) {
	raw, err := readVideoResumeFile(filepath.Join(root, videoResumeIdentityFile))
	if err == nil {
		var identity videoResumeIdentity
		if err := json.Unmarshal(raw, &identity); err != nil || identity.Schema != "agentfactory.video-resume/v1" {
			return "", errors.New("invalid video resume startup identity")
		}
		if identity.ResumedFrom != nil {
			return *identity.ResumedFrom, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read video resume startup identity: %w", err)
	}

	raw, err = readVideoResumeFile(filepath.Join(root, "run.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read video resume ancestry report: %w", err)
	}
	var report struct {
		ResumedFrom string `json:"resumed_from"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return "", errors.New("invalid video resume ancestry report")
	}
	return report.ResumedFrom, nil
}

func readVideoTemplateCheckpoint(path string) (videoTemplateCheckpoint, error) {
	var checkpoint videoTemplateCheckpoint
	raw, err := readVideoResumeFile(path)
	if err != nil {
		return checkpoint, err
	}
	if err := json.Unmarshal(raw, &checkpoint); err != nil {
		return checkpoint, err
	}
	if checkpoint.Schema != "agentfactory.video-template-checkpoint/v1" || len(checkpoint.TemplateSHA) != 64 || checkpoint.Profile.Validate() != nil {
		return videoTemplateCheckpoint{}, errors.New("invalid template checkpoint identity or artifact reference")
	}
	want := map[string]string{
		videoResumeTemplateMeasuredFile: "measured",
		videoResumeTemplateVisualFile:   "visual",
		videoResumeTemplateMotionFile:   "motion",
		videoResumeTemplateProfileFile:  "profile",
	}[filepath.Base(path)]
	if want == "" || checkpoint.Stage != want {
		return videoTemplateCheckpoint{}, errors.New("template checkpoint stage does not match its journal entry")
	}
	return checkpoint, nil
}

func validateVideoTemplateCheckpoint(stage string, profile templateReference, discoveryConfigured bool) error {
	if len(profile.Rhythm.SourceSHA) != 64 || profile.Cuts.SourceSHA256 != profile.Rhythm.SourceSHA || len(profile.Cuts.Observation) == 0 {
		return errors.New("template checkpoint has invalid measurement evidence")
	}
	if stage == "measured" && (profile.Visual != nil || profile.Motion != nil || profile.Wiki != nil) {
		return errors.New("measured template checkpoint contains later-stage results")
	}
	if stage == "visual" || stage == "motion" || stage == "profile" {
		if profile.Visual == nil || profile.Visual.SourceSHA != profile.Rhythm.SourceSHA || !validTemplateVisualStudy(profile.Visual) {
			return errors.New("template checkpoint has invalid visual review evidence")
		}
	}
	if stage == "motion" || stage == "profile" {
		if profile.Motion == nil || profile.Motion.SourceSHA != profile.Rhythm.SourceSHA || !validMotionStudy(profile.Motion) {
			return errors.New("template checkpoint has invalid motion review evidence")
		}
	}
	if stage == "profile" {
		if profile.WikiStatus != "" && profile.WikiStatus != "completed" && profile.WikiStatus != "not_configured" {
			return errors.New("template checkpoint has invalid skill discovery status")
		}
		if profile.Wiki != nil && profile.WikiStatus == "not_configured" {
			return errors.New("template checkpoint has discovery evidence but is marked not configured")
		}
		if profile.Wiki == nil && profile.WikiStatus == "completed" {
			return errors.New("template checkpoint marks skill discovery completed without evidence")
		}
		if profile.Wiki == nil {
			if discoveryConfigured {
				return errors.New("complete template checkpoint is missing configured skill discovery evidence")
			}
			if profile.WikiStatus != "" && profile.WikiStatus != "not_configured" {
				return errors.New("template checkpoint has invalid skill discovery status")
			}
		}
	}
	if stage != "measured" && stage != "visual" && stage != "motion" && stage != "profile" {
		return errors.New("unknown template checkpoint stage")
	}
	return nil
}

func writeVideoTemplateCheckpoint(root, stage, templateSHA string, ref artifact.Ref) error {
	name := map[string]string{
		"measured": videoResumeTemplateMeasuredFile,
		"visual":   videoResumeTemplateVisualFile,
		"motion":   videoResumeTemplateMotionFile,
		"profile":  videoResumeTemplateProfileFile,
	}[stage]
	if name == "" || len(templateSHA) != 64 || ref.Validate() != nil {
		return errors.New("invalid template checkpoint")
	}
	checkpoint := videoTemplateCheckpoint{Schema: "agentfactory.video-template-checkpoint/v1", TemplateSHA: templateSHA, Stage: stage, Profile: ref}
	raw, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(root, name)
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(append(raw, '\n'))
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	dir, err := os.Open(root)
	if err != nil {
		return err
	}
	if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
		return err
	}
	return nil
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
	if previous.Schema != current.Schema || previous.SourceSHA256 != current.SourceSHA256 || previous.Language != current.Language ||
		current.Schema != "agentfactory.video-resume/v1" || len(current.SourceSHA256) != 64 || current.Language == "" {
		return errors.New("prior video source or ASR language differs")
	}
	return nil
}
