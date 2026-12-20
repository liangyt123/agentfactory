// Package videoproduction defines the desktop producer's lifecycle and durable
// resume contract. Studio consumes the same contract across its private subprocess.
package videoproduction

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	RunSchema          = "agentfactory.local-video-run/v1"
	EventSchema        = "agentfactory.video-stage/v1"
	ProgressFlag       = "stage-events"
	StageAssetWait     = "prepare_assets_wait"
	StageComplete      = "complete"
	WaitingAssets      = "waiting_for_editorial_assets"
	DecisionIncomplete = "external_decision_incomplete"
	PrivateReviewed    = "independently_reviewed_private_candidate_not_for_delivery"
)

const (
	BlockReview   = "blocked_review"
	BlockDecision = "decision_unavailable"
)

// State may describe an unfinished/private candidate; only the separate
// acceptance receipts used by the publication gate can authorize release.
type State struct {
	SourceSHA256  string         `json:"source_sha256,omitempty"`
	SchemaVersion string         `json:"schema_version"`
	Stage         string         `json:"stage"`
	Status        string         `json:"status"`
	Candidate     string         `json:"candidate,omitempty"`
	Final         string         `json:"final,omitempty"`
	Failure       string         `json:"failure,omitempty"`
	ResumedFrom   string         `json:"resumed_from,omitempty"`
	StageRuntime  []StageRuntime `json:"stage_runtime,omitempty"`
}

func (s State) WaitingForAssets(source string) bool {
	return s.SchemaVersion == RunSchema && s.SourceSHA256 == source &&
		s.Status == WaitingAssets && s.Stage == StageAssetWait &&
		s.Final == "" && s.Candidate == "" && s.Failure == ""
}

type StageRuntime struct {
	Stage        string `json:"stage"`
	Milliseconds int64  `json:"elapsed_ms"`
	Completed    bool   `json:"completed"`
}

type event struct {
	Schema  string `json:"schema"`
	Source  string `json:"source_sha256"`
	Type    string `json:"type"`
	Stage   string `json:"stage"`
	Status  string `json:"status,omitempty"`
	Blocker string `json:"blocker,omitempty"`
}

// Phase is the single projection from real producer stages to Studio.
func phase(stage string) string {
	switch stage {
	case "original_offline_asr", "source_asr_window_review", "source_asr_seam_review", "source_retake_review", "source_retake_seam_screen", "autonomous_roughcut", "roughcut_projected_preflight":
		return "transcribe"
	case "original_caption_text_review", "template_scene_planning", "template_skill_discovery", "caption_text_preflight", "caption_focused_resolution", "caption_hypothesis_alignment", "caption_review_pending":
		return "direct"
	case StageAssetWait:
		return "assets"
	case "production_dag", "template_finecut_cycle", "private_candidate_render":
		return "render"
	case "independent_verification", "template_quality_review":
		return "verify"
	}
	return ""
}

// Run writes stage events and the stage history of one source-bound attempt.
type Run struct {
	state              *State
	diagnostic, events io.Writer
	started, entered   time.Time
	eventsErr          error
}

func Begin(state *State, diagnostic, events io.Writer) *Run {
	return &Run{state: state, diagnostic: diagnostic, events: events, started: time.Now()}
}

func (r *Run) emit(e event) {
	if r.events == nil || r.eventsErr != nil {
		return
	}
	e.Schema, e.Source = EventSchema, r.state.SourceSHA256
	r.eventsErr = json.NewEncoder(r.events).Encode(e)
}

func (r *Run) EndStage(now time.Time, completed bool) {
	if r.state.Stage != "" && !r.entered.IsZero() {
		r.state.StageRuntime = append(r.state.StageRuntime, StageRuntime{r.state.Stage, now.Sub(r.entered).Milliseconds(), completed})
	}
}

func (r *Run) Enter(stage string) {
	if stage == "" || r.state.Stage == stage {
		return
	}
	now := time.Now()
	r.EndStage(now, true)
	if r.diagnostic != nil {
		if r.state.Stage != "" && !r.entered.IsZero() {
			fmt.Fprintf(r.diagnostic, "Video stage completed: stage=%s elapsed=%s\n", r.state.Stage, now.Sub(r.entered).Round(time.Second))
		}
		fmt.Fprintln(r.diagnostic, "Video stage started:", stage)
	}
	r.state.Stage, r.entered = stage, now
	r.emit(event{Type: "stage", Stage: stage})
}

func (r *Run) Finish(blocker string, failed bool) error {
	if r.diagnostic != nil {
		fmt.Fprintf(r.diagnostic, "Video run ended: status=%s stage=%s elapsed=%s error=%t\n", r.state.Status, r.state.Stage, time.Since(r.started).Round(time.Second), failed)
	}
	r.emit(event{Type: "end", Stage: r.state.Stage, Status: r.state.Status, Blocker: blocker})
	return r.eventsErr
}

// Observe reads the producer's opt-in stdout. Never inspect stderr or the
// command's ordinary result for progress. Unknown, oversized and unrelated
// records are discarded. Callback errors stop the consumer and its child.
func Observe(reader io.Reader, source string, stage func(string) error) (blocker string, err error) {
	in := bufio.NewReaderSize(reader, 1024)
	last := ""
	for {
		raw, prefix, err := in.ReadLine()
		if err == io.EOF {
			return blocker, nil
		}
		if err != nil {
			return blocker, err
		}
		if prefix {
			for prefix && err == nil {
				_, prefix, err = in.ReadLine()
			}
			if err != nil && !errors.Is(err, io.EOF) {
				return blocker, err
			}
			continue
		}
		text := string(raw)
		if !strings.HasPrefix(text, `{"schema":"`+EventSchema+`",`) {
			continue
		}
		var e event
		if json.Unmarshal(raw, &e) != nil || e.Schema != EventSchema || e.Source != source {
			continue
		}
		switch e.Type {
		case "stage":
			if at := phase(e.Stage); at != "" && at != last && stage != nil {
				if err := stage(at); err != nil {
					return blocker, err
				}
				last = at
			}
		case "end":
			switch {
			case e.Blocker == BlockReview:
				blocker = e.Blocker
			case e.Blocker == BlockDecision && e.Status == DecisionIncomplete:
				blocker = e.Blocker
			}
			// The caller drains conventional stdout after the terminal event.
			_, err := io.Copy(io.Discard, in)
			return blocker, err
		}
	}
}
