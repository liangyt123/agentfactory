package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/internal/studioengine"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func runVideoSkillVerify(args []string) error {
	fs := flag.NewFlagSet("video-skill-verify", flag.ContinueOnError)
	output := fs.String("output", "", "fresh private production output")
	cas := fs.String("artifacts", "", "production CAS directory")
	db := fs.String("template-rule-db", "", "template rule database")
	rule := fs.String("template-rule", "", "fixed template name@version")
	source := fs.String("source-sha256", "", "held-out input media digest")
	skill := fs.String("skill-sha256", "", "candidate paragraph Skill digest")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *output == "" || *cas == "" || *db == "" || !canonicalEditorialHash(*source) || !canonicalEditorialHash(*skill) {
		return errors.New("require output, artifacts, fixed template DB/rule and pinned source/Skill hashes")
	}
	selector, err := templaterules.Parse(*rule)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	v, err := templaterules.Resolve(ctx, *db, selector)
	if err != nil {
		return err
	}
	out, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	store, err := artifact.NewFilesystem(*cas, 64<<20)
	if err != nil {
		return err
	}
	hash, err := studioengine.VerifyCandidateVideo(ctx, store, out, v, *source, *skill)
	if err != nil {
		return err
	}
	film, err := videoingest.RoughCutSource(ctx, filepath.Join(out, "final.mp4"), videoingest.FFmpegToolchain{})
	if err != nil || film.SHA256 != hash {
		return errors.New("accepted movie is not valid playable media")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]string{"status": "fresh_candidate_video_accepted", "source_sha256": *source, "skill_sha256": *skill, "rule_sha256": v.Digest, "video_sha256": hash})
}
