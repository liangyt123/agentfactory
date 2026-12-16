package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSelectVideoResume(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
		ok    bool
	}{
		{"no checkpoint", nil, "", true},
		{"asr", map[string]string{videoResumeASRFile: `{}`}, videoResumeASRFile, true},
		{"rough preferred", map[string]string{videoResumeASRFile: `{}`, videoResumeRoughFile: `{}`}, videoResumeRoughFile, true},
		{"bad rough no fallback", map[string]string{videoResumeASRFile: `{}`, videoResumeRoughFile: `{`}, "", false},
		{"empty asr", map[string]string{videoResumeASRFile: ``}, "", false},
		{"completed run", map[string]string{"final.mp4": "video"}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prior := t.TempDir()
			if err := os.WriteFile(filepath.Join(prior, videoResumeIdentityFile), []byte(`{}`), 0600); err != nil {
				t.Fatal(err)
			}
			for name, data := range tc.files {
				if err := os.WriteFile(filepath.Join(prior, name), []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := selectVideoResume(prior, filepath.Join(t.TempDir(), "new"))
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tc.ok {
				return
			}
			selected := got.ASRPlan + got.Roughcut
			if tc.want == "" && selected != "" || tc.want != "" && filepath.Base(selected) != tc.want {
				t.Fatalf("unexpected checkpoint: %+v", got)
			}
		})
	}
}

func TestVideoResumeIdentity(t *testing.T) {
	prior := t.TempDir()
	identity := videoResumeIdentity{Schema: "agentfactory.video-resume/v1", SourceSHA256: strings.Repeat("a", 64), Language: "zh"}
	raw, err := json.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(prior, videoResumeIdentityFile), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkVideoResumeIdentity(prior, identity); err != nil {
		t.Fatal(err)
	}
	wrong := identity
	wrong.Language = "en"
	if err := checkVideoResumeIdentity(prior, wrong); err == nil {
		t.Fatal("accepted different ASR language")
	}
	wrong = identity
	wrong.SourceSHA256 = strings.Repeat("b", 64)
	if err := checkVideoResumeIdentity(prior, wrong); err == nil {
		t.Fatal("accepted different source")
	}
	if _, err := selectVideoResume(prior, prior); err == nil {
		t.Fatal("accepted existing output")
	}
}

func TestVideoResumeMediaRootsFollowCheckedAncestry(t *testing.T) {
	root := t.TempDir()
	parent := t.TempDir()
	for _, item := range []struct{ dir, resumedFrom string }{{root, parent}, {parent, ""}} {
		raw, err := json.Marshal(map[string]string{"resumed_from": item.resumedFrom})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(item.dir, "run.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	roots, err := videoResumeMediaRoots(root)
	if err != nil || len(roots) != 2 || roots[0] != root || roots[1] != parent {
		t.Fatalf("unexpected media ancestry: %v err=%v", roots, err)
	}
}

func TestVideoResumeRejectsUnsafeCheckpoints(t *testing.T) {
	prior := t.TempDir()
	out := filepath.Join(t.TempDir(), "new")
	if _, err := selectVideoResume(prior, out); err == nil {
		t.Fatal("accepted missing identity")
	}
	if err := os.WriteFile(filepath.Join(prior, videoResumeIdentityFile), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(prior, videoResumeRoughFile)
	if err := os.WriteFile(path, []byte(strings.Repeat(" ", 64<<10+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := selectVideoResume(prior, out); err == nil {
		t.Fatal("accepted oversized checkpoint")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(prior, videoResumeIdentityFile), path); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := selectVideoResume(prior, out); err == nil {
		t.Fatal("accepted symlink checkpoint")
	}
}

func TestVideoResumeMediaRootsAfterCrashWithoutRunReport(t *testing.T) {
	first, second, third := t.TempDir(), t.TempDir(), t.TempDir()
	identity := videoResumeIdentity{Schema: "agentfactory.video-resume/v1", SourceSHA256: strings.Repeat("a", 64), Language: "zh"}
	// These are the startup checkpoints. Neither interrupted child has a run.json.
	for _, run := range []struct{ root, parent string }{{first, ""}, {second, first}, {third, second}} {
		raw, err := json.Marshal(map[string]string{
			"schema": identity.Schema, "source_sha256": identity.SourceSHA256, "language": identity.Language, "resumed_from": run.parent,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(run.root, videoResumeIdentityFile), raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := checkVideoResumeIdentity(run.root, identity); err != nil {
			t.Fatal(err)
		}
	}
	roots, err := videoResumeMediaRoots(third)
	if err != nil || len(roots) != 3 || roots[0] != third || roots[1] != second || roots[2] != first {
		t.Fatalf("startup checkpoint did not preserve prior media roots: %v, %v", roots, err)
	}
}

func TestVideoResumeEditingCheckpointRequiresCompletedInputs(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(t.TempDir(), "new")
	files := map[string]string{videoResumeIdentityFile: "{}", videoResumeFinePlanFile: "{}", videoResumeRoughFile: "{}"}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(root, n), []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := selectVideoResume(root, out); err == nil {
		t.Fatal("editing checkpoint without complete template was admitted")
	}
	if err := os.WriteFile(filepath.Join(root, videoResumeTemplateProfileFile), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := selectVideoResume(root, out)
	if err != nil || filepath.Base(got.FinePlan) != videoResumeFinePlanFile {
		t.Fatal(got, err)
	}
}
