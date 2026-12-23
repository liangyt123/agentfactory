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
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
)

//go:embed tools/video/approved/voice_patch.py
var voicePatchWorker string

//go:embed tools/video/approved/auto.py
var autoWorker string

//go:embed tools/video/approved/preferences.py
var autoPreferences string

//go:embed tools/video/approved/semantic.py
var semanticCore string

//go:embed tools/video/approved/narrative.py
var narrativeWorker string

//go:embed tools/video/approved/narrative.yaml
var narrativePolicy string

//go:embed tools/video/approved/media_plan.py
var mediaPlanner string

var semanticWorker = semanticCore + "\n" + narrativeWorker + "\n" + mediaPlanner

//go:embed tools/video/approved/review.py
var visualReviewer string

func autoVideo(args []string) error {
	fs := flag.NewFlagSet("video-produce auto", flag.ContinueOnError)
	bridge := fs.String("decision-bridge", os.Getenv("AF_VIDEO_DECISION_BRIDGE"), "authorized external visual agent configuration")
	script := fs.String("script", "", "optional UTF-8 narration manuscript")
	src := fs.String("source", "", "portrait narration")
	out := fs.String("output", "", "new private directory")
	model := fs.String("model-dir", os.Getenv("AF_ASR_MODEL"), "local faster-whisper model")
	db := fs.String("template-rule-db", os.Getenv("AF_VIDEO_RULES"), "frozen template SQLite")
	release := fs.String("frozen-template-sha256", os.Getenv("AF_VIDEO_RELEASE"), "release pin")
	defaultSelector := os.Getenv("AF_VIDEO_TEMPLATE")
	if defaultSelector == "" {
		defaultSelector = "tmpl_48295600ce094182d91a1d1c9ce499cb@evidence-study1-yaml-editorial-recovery-v1"
	}
	sel := fs.String("template-rule", defaultSelector, "active template name@version")
	profiles := fs.String("preferences", os.Getenv("AF_VIDEO_PREFERENCES"), "private preferences SQLite")
	user := fs.String("user", os.Getenv("AF_VIDEO_USER"), "trusted account key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if os.Getenv("AF_EDITORIAL_PLAN") != "" || os.Getenv("AF_JUMP_CACHE") != "" {
		return fmt.Errorf("auto rejects pre-authored timelines and jump lists")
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
	if err = os.WriteFile(path("narrative.yaml"), []byte(narrativePolicy), 0600); err != nil {
		return err
	}
	if err = os.WriteFile(path("rule.json"), rule, 0600); err != nil {
		return err
	}
	root, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	provider, err := newDecisionProvider("external", 10*time.Minute)
	if err != nil {
		return err
	}
	if os.Getenv("AF_DECISION_REPLAY_ROOT") != "" {
		return fmt.Errorf("visual review requires fresh decisions")
	}
	provider.agentPull = *bridge == ""
	if !provider.agentPull {
		closeBridge, e := connectDecisionBridge(ctx, *bridge, provider)
		if e != nil {
			return e
		}
		defer closeBridge()
	}
	if err = provider.bind(root); err != nil {
		return err
	}
	var scriptPin, reviewPin string
	if *script != "" {
		scriptPin, err = snapshotScript(*script, root)
		if err != nil {
			return err
		}
	}
	var pin string
	var round int
	var verdict string
	var decodePin string
	err = videoStages(ctx, *release, []string{"prepare", "transcribe", "manuscript", "direct", "inspect", "repair", "recheck", "validate", "sample", "render", "verify", "decoded", "finish", "aesthetic", "revision", "reassessment", "deliver"}, func(ctx context.Context, stage string) error {
		fmt.Fprintln(os.Stderr, "video-produce auto", stage)
		run := func(worker string, a ...string) error {
			fused := worker == approvedWorker && len(a) == 6 && a[0] == "verify" && a[5] == "-1"
			if fused {
				worker = strings.Split(visualReviewer, "if __name__")[0] + "\n" + worker
			}
			if worker == visualReviewer && a[0] == "decoded" {
				if decodePin == "" {
					return fmt.Errorf("missing current decode proof")
				}
				a = append(a, decodePin)
			}
			cmd := exec.CommandContext(ctx, "python3", append([]string{"-c", worker}, a...)...)
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			cmd.Env = append(os.Environ(), "AF_VOICE_WORKER="+voicePatchWorker, "AF_OVERLAY_POLICY="+videoingest.OverlayPolicyJSON(), "HF_HUB_OFFLINE=1", "AF_CHECKED_SCRIPT="+reviewPin, "AF_NARRATIVE_POLICY="+narrativePolicy)
			if err := cmd.Run(); err != nil {
				return err
			}
			if fused {
				b, err := os.ReadFile(path("decode-proof.json"))
				if err != nil {
					return err
				}
				decodePin = digest(b)
			}
			return nil
		}
		art := func(mode string) error { return run(aestheticWorker, mode, root, pin) }
		judge := func() error {
			if e := art("collect"); e != nil {
				return e
			}
			status, e := judgeAuto(ctx, provider, root, round)
			if e != nil {
				return e
			}
			verdict = status
			if e = art("record"); e != nil {
				return e
			}
			if status == "block" || round > 0 && status != "accept" {
				return fmt.Errorf("unresolved visual review, see verdict.json")
			}
			return nil
		}
		switch stage {
		case "aesthetic":
			return judge()
		case "reassessment":
			if round > 0 {
				return judge()
			}
			return nil
		case "deliver":
			if verdict != "accept" {
				return fmt.Errorf("visual acceptance missing")
			}
			return art("deliver")
		case "revision":
			if verdict != "revise" {
				return nil
			}
			if e := art("revise"); e != nil {
				return e
			}
			round++
			b, e := os.ReadFile(path("project.json"))
			if e != nil {
				return e
			}
			pin = digest(b)
			if e = run(visualReviewer, "recheck", root, pin); e != nil {
				return e
			}
			for _, step := range []string{"validate", "render", "verify"} {
				if e = run(approvedWorker, step, path("project.json"), pin, path("normalized.mp4"), root, "-1"); e != nil {
					return e
				}
			}
			if e = run(visualReviewer, "decoded", root, pin); e != nil {
				return e
			}
			return run(strings.Split(autoPreferences, "if __name__")[0]+"\n"+strings.Split(manuscriptWorker, "if __name__")[0]+"\n"+semanticWorker+"\n"+autoWorker, "finish", *src, root, *model, *profiles, *user, *release, *sel)

		case "manuscript":
			if scriptPin == "" {
				return nil
			}
			if e := run(manuscriptWorker, root); e != nil {
				return e
			}
			var e error
			reviewPin, e = reviewScript(ctx, provider, root, scriptPin)
			return e
		case "inspect", "recheck", "decoded":
			return run(visualReviewer, stage, *out, pin)
		case "prepare", "transcribe", "direct", "repair", "finish":
			if err := run(strings.Split(autoPreferences, "if __name__")[0]+"\n"+strings.Split(manuscriptWorker, "if __name__")[0]+"\n"+semanticWorker+"\n"+autoWorker, stage, *src, *out, *model, *profiles, *user, *release, *sel); err != nil {
				return err
			}
			if stage == "repair" && os.Getenv("AF_LOCAL_REPAIR") != "" {
				data, e := os.ReadFile(path("project.json"))
				if e != nil {
					return e
				}
				if e = run(aestheticWorker, "repair-local", root, digest(data)); e != nil {
					return e
				}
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
	status := "failed"
	if err == nil {
		status = "candidate"
	}
	if e := writeDecision(path("run.json"), map[string]string{"status": status, "stage": "auto"}); err == nil {
		return e
	}
	return err
}
