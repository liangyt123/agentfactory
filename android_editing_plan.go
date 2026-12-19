package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

const androidPlanSchema = "agentfactory.android-base-plan/v1"

var androidJobName = regexp.MustCompile(`^job-[0-9]+$`)

type androidPlanRequest struct {
	Schema     string                         `json:"schema"`
	Job        string                         `json:"job"`
	Source     string                         `json:"source_sha256"`
	PCM        string                         `json:"pcm_sha256"`
	PCMSamples int64                          `json:"pcm_samples"`
	Speech     string                         `json:"speech_sha256"`
	Release    string                         `json:"release_sha256"`
	Template   string                         `json:"template"`
	Rule       string                         `json:"rule_sha256"`
	Profile    string                         `json:"profile_sha256"`
	Skill      string                         `json:"skill_sha256"`
	Clock      videoingest.DeviceEditingClock `json:"clock"`
}

type androidSpeechReceipt struct {
	Schema string             `json:"schema"`
	Job    string             `json:"job"`
	Source string             `json:"source_sha256"`
	PCM    string             `json:"pcm_sha256"`
	Speech videoingest.Speech `json:"speech"`
}

type androidPlanReceipt struct {
	Schema       string `json:"schema"`
	Job          string `json:"job"`
	Source       string `json:"source_sha256"`
	PCM          string `json:"pcm_sha256"`
	Speech       string `json:"speech_sha256"`
	Release      string `json:"release_sha256"`
	Template     string `json:"template"`
	Rule         string `json:"rule_sha256"`
	Profile      string `json:"profile_sha256"`
	Skill        string `json:"skill_sha256"`
	Plan         string `json:"plan_sha256"`
	Frames       int64  `json:"frames"`
	CaptionCount int    `json:"caption_count"`
}

func runAndroidEditingPlan(args []string, w io.Writer) error {
	f := flag.NewFlagSet("android-editing-plan", flag.ContinueOnError)
	job := f.String("job", "", "app-owned settled source and audio directory")
	release := f.String("release-db", "", "private frozen template database")
	req := f.String("request", "", "app-measured device clock and job evidence")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *job == "" || *release == "" || *req == "" {
		return errors.New("Android editing plan requires a bound job, release and request")
	}
	var request androidPlanRequest
	if _, err := readAndroidPlanJSON(*req, 1<<20, &request); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	result, err := buildAndroidEditingPlan(ctx, *job, *release, request)
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(result)
}

func buildAndroidEditingPlan(ctx context.Context, job, release string, req androidPlanRequest) (androidPlanReceipt, error) {
	var empty androidPlanReceipt
	if req.Schema != "agentfactory.android-plan-request/v1" || req.Job != filepath.Base(job) || !androidJobName.MatchString(req.Job) {
		return empty, errors.New("Android planning request is not bound to this job")
	}
	for _, hash := range []string{req.Source, req.PCM, req.Speech, req.Release, req.Rule, req.Profile, req.Skill} {
		if !canonicalEditorialHash(hash) {
			return empty, errors.New("invalid Android planning evidence digest")
		}
	}
	source, frames, err := videoingest.InspectClockedEditingSource(filepath.Join(job, "source.mp4"), req.Source, req.Clock)
	if err != nil {
		return empty, err
	}
	wave := filepath.Join(job, "source-asr.wav")
	if req.PCMSamples <= 0 || req.PCMSamples > 16000*30*60 ||
		verifyAndroidPlanningPCM(wave, req.PCM, req.PCMSamples) != nil {
		return empty, errors.New("Android prepared PCM does not match the job")
	}
	pcmUS := req.PCMSamples * 1000000 / 16000
	if pcmUS < req.Clock.AudioDurationUS-100000 || pcmUS > req.Clock.AudioDurationUS+100000 {
		return empty, errors.New("Android prepared PCM clock does not match the source audio")
	}
	var transcript androidSpeechReceipt
	h, err := readAndroidPlanJSON(filepath.Join(job, "source-speech.json"), 1<<20, &transcript)
	if err != nil || h != req.Speech || transcript.Schema != "agentfactory.android-timed-speech/v1" ||
		transcript.Job != req.Job || transcript.Source != req.Source || transcript.PCM != req.PCM {
		return empty, errors.New("verified timed transcript for this original audio is missing or unrelated")
	}
	if len(transcript.Speech.Segments) == 0 {
		return empty, errors.New("verified timed transcript contains no cues")
	}
	if err = videoingest.ValidateSpeech(transcript.Speech, source); err != nil {
		return empty, err
	}
	ctx, err = bindFrozenTemplate(ctx, release, req.Release, req.Template)
	if err != nil {
		return empty, err
	}
	rule := runtimeRelease(ctx).rules[req.Template]
	if rule.rule.Digest != req.Rule || rule.profileRef().SHA256 != req.Profile {
		return empty, errors.New("Android template rule/profile changed")
	}
	expected, err := templaterules.CompileWorkflowSkill(rule.rule)
	if err != nil {
		return empty, err
	}
	var skill templaterules.WorkflowSkill
	h, err = readAndroidPlanJSON(filepath.Join(job, "workflow-skill.json"), 1<<20, &skill)
	if err != nil || h != req.Skill || !sameRecipeJSON(skill, expected) {
		return empty, errors.New("Android workflow Skill differs from the pinned template")
	}

	store, err := newTemplateRuleArtifactStore(filepath.Join(job, "cas"), true)
	if err != nil {
		return empty, err
	}
	speech, err := saveJSON(ctx, store, transcript.Speech)
	if err != nil {
		return empty, err
	}
	plan, err := compileHFPlanWithSource(ctx, store, speech, nil, "", "full", func() (videoingest.Source, int64, error) {
		return source, frames, nil
	})
	if err != nil {
		return empty, err
	}
	ref, err := saveJSON(ctx, store, plan)
	if err != nil {
		return empty, err
	}
	return androidPlanReceipt{Schema: androidPlanSchema, Job: req.Job, Source: req.Source, PCM: req.PCM,
		Speech: req.Speech, Release: req.Release, Template: req.Template, Rule: req.Rule, Profile: req.Profile,
		Skill: req.Skill, Plan: ref.SHA256, Frames: plan.Plan.Frames, CaptionCount: len(plan.Plan.Captions)}, nil
}

func readAndroidPlanJSON(path string, limit int64, dst any) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > limit {
		return "", errors.New("Android planning evidence is not a bounded file")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) != st.Size() {
		return "", errors.New("Android planning evidence changed while reading")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return "", err
	}
	if dec.Decode(new(any)) != io.EOF {
		return "", errors.New("unexpected trailing Android planning evidence")
	}
	return digest(b), nil
}

func verifyAndroidPlanningPCM(path, expected string, samples int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != 44+2*samples {
		return errors.New("invalid PCM byte count")
	}
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(f, st.Size()+1))
	if err != nil || n != st.Size() || hex.EncodeToString(sum.Sum(nil)) != expected {
		return errors.New("invalid PCM digest")
	}
	return nil
}
