package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/internal/videoproduction"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	videoResumeIdentityFile         = videoproduction.ResumeIdentityFile
	videoResumeASRFile              = videoproduction.ResumeASRFile
	videoResumeRoughFile            = videoproduction.ResumeRoughFile
	videoResumeTemplateMeasuredFile = videoproduction.ResumeTemplateMeasuredFile
	videoResumeTemplateVisualFile   = videoproduction.ResumeTemplateVisualFile
	videoResumeTemplateMotionFile   = videoproduction.ResumeTemplateMotionFile
	videoResumeTemplateProfileFile  = videoproduction.ResumeTemplateProfileFile
	videoResumeFinePlanFile         = videoproduction.ResumeFinePlanFile
)

type videoResumeIdentity = videoproduction.ResumeIdentity
type videoResumeSelection = videoproduction.ResumeSelection

type videoTemplateCheckpoint struct {
	Schema      string       `json:"schema"`
	TemplateSHA string       `json:"template_sha256"`
	Stage       string       `json:"stage"`
	Profile     artifact.Ref `json:"profile"`
}

// Route policy stays here; checkpoint selection has one implementation.
func selectVideoResume(prior, output string) (videoResumeSelection, error) {
	return videoproduction.SelectResume(prior, output, blockVideoSkillRetry)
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

// These root commands keep their route-specific guards but use the same reader.
func readVideoResumeFile(path string) ([]byte, error) { return videoproduction.ReadCheckpoint(path) }
func checkVideoResumeIdentity(prior string, current videoResumeIdentity) error {
	return videoproduction.CheckResumeIdentity(prior, current)
}
