package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func runPrivateCandidateReview(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("video-private-candidate-review", flag.ContinueOnError)
	prior := fs.String("prior", "", "absolute original planning directory")
	planSHA := fs.String("checkpoint-sha256", "", "exact private storyboard digest")
	rendered := fs.String("candidate-run", "", "absolute private render directory")
	renderSHA := fs.String("render-checkpoint-sha256", "", "exact private render receipt digest")
	frozen := fs.String("template-rule-db", "", "frozen rule SQLite")
	project := fs.String("project-db", "", "bound target YAML project SQLite, if used")
	cas := fs.String("artifacts", "", "original private CAS")
	output := fs.String("out", "", "new private comparison JSON path")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || !filepath.IsAbs(*prior) || !filepath.IsAbs(*rendered) || *frozen == "" || *cas == "" || *output == "" ||
		!canonicalEditorialHash(*planSHA) || !canonicalEditorialHash(*renderSHA) {
		return errors.New("compare independent of release: requires exact plan/render checkpoints and an unused private result path")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	env, err := checkedQwenEnvironment()
	if err != nil {
		return err
	}
	c, err := readPrivateCandidatePlan(*prior, *planSHA)
	if err != nil {
		return err
	}
	raw, err := readVideoResumeFile(filepath.Join(*rendered, privateCandidateRenderFile))
	var r privateCandidateRender
	if err != nil || digest(raw) != *renderSHA || decodeDecision(raw, &r) != nil || r.Schema != "agentfactory.private-candidate-render/v1" ||
		r.PlanSHA != *planSHA || !canonicalEditorialHash(r.VideoSHA) || r.Frames <= 0 {
		return errors.New("candidate is not the exact private render recorded for this storyboard")
	}
	ctx, err = bindFrozenTemplate(ctx, *frozen, c.Pin, c.Selector)
	if err != nil {
		return err
	}
	ctx, err = bindPrivateProjectDB(ctx, *frozen, *project)
	if err != nil {
		return err
	}
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	roots, err := videoResumeMediaRoots(*prior)
	if err != nil {
		return err
	}
	record, err := verifyPrivateCandidatePlan(ctx, store, c, roots)
	if err != nil {
		return err
	}
	media, err := artifact.ReadJSON[hfRenderRecord](ctx, store, r.Render, maxArtifact)
	if err != nil || media.Plan != c.Plan || media.Receipt.VideoSHA256 != r.VideoSHA || media.Receipt.VideoFrames != r.Frames ||
		r.Frames != record.Plan.Frames || media.Receipt.Status != "rendered_structural_checks_passed" {
		return errors.New("render identity changed")
	}
	if err := verifyHFOutputBinding(ctx, store, c.Plan, record, media); err != nil {
		return err
	}
	path, err := containedMediaPath(*rendered, privateCandidateMediaFile)
	if err != nil {
		return err
	}
	if err := checkMediaDigest(path, r.VideoSHA); err != nil {
		return err
	}
	editorial, err := editorialPlanForReplay(ctx, store, record)
	if err != nil {
		return err
	}
	w, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	q := &qualifiedQwen{q: env, diagnostic: w}
	ctx = context.WithValue(ctx, localAestheticKey{}, q)
	v, err := reviewSpokenStory(ctx, store, nil, record.Plan, path, r.VideoSHA, false, editorial)
	if err = errors.Join(err, w.Close()); err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(map[string]any{"diagnostic_only": true, "status": v.Status, "release_receipt": false, "video_sha256": r.VideoSHA}); err != nil {
		return err
	}
	if v.Status != "pass" {
		return fmt.Errorf("private comparison did not pass: %s", v.Status)
	}
	return nil
}
