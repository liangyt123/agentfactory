package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
)

//go:embed tools/video/approved/auto.py
var autoWorker string

//go:embed tools/video/approved/preferences.py
var autoPreferences string

//go:embed tools/video/approved/semantic.py
var semanticWorker string

//go:embed tools/video/approved/review.py
var visualReviewer string

func autoVideo(args []string) error {
	fs := flag.NewFlagSet("video-produce auto", flag.ContinueOnError)
	src := fs.String("source", "", "portrait narration")
	out := fs.String("output", "", "new private directory")
	model := fs.String("model-dir", os.Getenv("AF_ASR_MODEL"), "local faster-whisper model")
	db := fs.String("template-rule-db", os.Getenv("AF_VIDEO_RULES"), "frozen template SQLite")
	release := fs.String("frozen-template-sha256", os.Getenv("AF_VIDEO_RELEASE"), "release pin")
	sel := fs.String("template-rule", os.Getenv("AF_VIDEO_TEMPLATE"), "active template name@version")
	profiles := fs.String("preferences", os.Getenv("AF_VIDEO_PREFERENCES"), "private preferences SQLite")
	user := fs.String("user", os.Getenv("AF_VIDEO_USER"), "trusted account key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *src == "" || *out == "" || *model == "" || *user == "" || *profiles == "" {
		return fmt.Errorf("require source, output, local ASR model, frozen template and user preferences")
	}
	ctx, err := bindFrozenTemplate(context.Background(), *db, *release, *sel)
	if err != nil {
		return err
	}
	rule, err := json.Marshal(runtimeRelease(ctx).active.rule.Rule)
	if err != nil {
		return err
	}
	if err = os.Mkdir(*out, 0700); err != nil {
		return err
	}
	path := func(s string) string { return filepath.Join(*out, s) }
	if err = os.WriteFile(path("rule.json"), rule, 0600); err != nil {
		return err
	}
	var pin string
	return videoStages(ctx, *release, []string{"prepare", "transcribe", "direct", "inspect", "repair", "recheck", "validate", "sample", "render", "verify", "decoded", "finish"}, func(ctx context.Context, stage string) error {
		fmt.Fprintln(os.Stderr, "video-produce auto", stage)
		run := func(worker string, a ...string) error {
			cmd := exec.CommandContext(ctx, "python3", append([]string{"-c", worker}, a...)...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			cmd.Env = append(os.Environ(), "AF_OVERLAY_POLICY="+videoingest.OverlayPolicyJSON(), "HF_HUB_OFFLINE=1")
			return cmd.Run()
		}
		switch stage {
		case "inspect", "recheck", "decoded":
			return run(visualReviewer, stage, *out, pin)
		case "prepare", "transcribe", "direct", "repair", "finish":
			if err := run(strings.Split(autoPreferences, "if __name__")[0]+"\n"+semanticWorker+"\n"+autoWorker, stage, *src, *out, *model, *profiles, *user, *release, *sel); err != nil {
				return err
			}
			if stage == "direct" || stage == "repair" {
				b, e := os.ReadFile(path("project.json"))
				if e != nil {
					return e
				}
				pin = digest(b)
			}
			return nil
		}
		render := func(s, dir, first string) error {
			return run(approvedWorker, s, path("project.json"), pin, path("normalized.mp4"), dir, first)
		}
		if stage == "sample" {
			dir := path("sample")
			if err := os.Mkdir(dir, 0700); err != nil {
				return err
			}
			for _, s := range []string{"validate", "render", "verify"} {
				if err := render(s, dir, "0"); err != nil {
					return err
				}
			}
			return nil
		}
		return render(stage, *out, "-1")
	})
}
