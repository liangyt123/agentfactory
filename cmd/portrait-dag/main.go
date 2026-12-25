// Command portrait-dag owns the portrait workflow. The private worker remains in
// the caller's process so host callbacks, media and credentials never enter jobs.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/liangyt123/agentfactory/fineedit"
	"github.com/liangyt123/agentfactory/internal/dagwait"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
	"github.com/liangyt123/stepharbor/src/worker"
)

type request struct {
	Mode    string
	Retries int
}
type receipt struct {
	ID     string
	Stop   bool
	Status string
}
type response struct {
	receipt
	Frames   int64
	Tokens   []videoingest.CutToken
	Quiet    []videoingest.CutRange
	Captions []fineedit.Cue
	Audio    string
	AudioSHA string
	Joins    []int64
}

func stages(req request) ([]string, error) {
	if req.Retries < 0 || req.Retries > 5 {
		return nil, errors.New("invalid retry limit")
	}
	names := []string{"runtime"}
	switch req.Mode {
	case "learn":
		return append(names, "template"), nil
	case "voice", "production", "resumeVoice":
		names = append(names, "source", "roughcut", "splice", "finecut", "voice")
		if req.Mode == "voice" {
			return names, nil
		}
	case "diagnostic", "resume":
	default:
		return nil, errors.New("unknown production mode")
	}
	names = append(names, "template")
	if req.Mode != "resume" {
		names = append(names, "director")
	}
	if req.Mode == "resume" || req.Mode == "resumeVoice" {
		names = append(names, "restore")
	} else {
		names = append(names, "assets", "mix", "encode", "inspect")
	}
	for i := 0; i <= req.Retries; i++ {
		if i > 0 {
			names = append(names, "repair", "assets", "mix", "encode", "inspect")
		}
		names = append(names, "precheck", "review", "export")
	}
	return names, nil
}

// The Go core consumes actual word boundaries and the post-splice clock.
// Only the human/host may decide whether a proposed deletion is warranted.
func editorial(ctx context.Context, stage string, in response) (any, error) {
	switch stage {
	case "roughcut":
		if len(in.Tokens) == 0 || len(in.Tokens) > 50000 || len(in.Quiet) > 10000 || in.Frames <= 0 || in.Frames > 54000 {
			return nil, errors.New("invalid source bounds")
		}
		var last int64
		for i, t := range in.Tokens {
			if t.Index != i || t.StartMS < last || t.EndMS < t.StartMS || t.EndMS > (in.Frames*1000+29)/30+34 || t.Text == "" || t.Score < 0 || t.Score > 1 {
				return nil, errors.New("invalid ASR clock")
			}
			last = t.EndMS
		}
		policy := videoingest.DefaultRoughCutPolicy()
		policy.RecallRetakeSequences = true
		return videoingest.RoughCutCandidates(in.Tokens, in.Quiet, policy, (in.Frames*1000+29)/30)
	case "finecut":
		if in.Frames <= 0 || in.Frames > 54000 {
			return nil, errors.New("invalid edit clock")
		}
		var observations []videoingest.SeamObservation
		if len(in.Joins) > 0 {
			edl := videoingest.RoughCutEDL{FPS: 30, OutputFrames: in.Frames}
			var start int64
			for _, end := range append(in.Joins, in.Frames) {
				if end <= start || end > in.Frames {
					return nil, errors.New("invalid seam order")
				}
				edl.Keep = append(edl.Keep, videoingest.TimelineSpan{Output: videoingest.FrameRange{Start: start, End: end}})
				start = end
			}
			var err error
			observations, err = videoingest.CheckRoughCutSeams(ctx, in.Audio, videoingest.FFmpegToolchain{}, videoingest.RoughCutReceipt{VideoSHA256: in.AudioSHA, EDL: edl})
			if err != nil {
				return nil, err
			}
		}
		if in.Frames < 30 {
			return map[string]any{"seams": observations, "cards": []fineedit.Cue{}, "reason": "subsecond"}, nil
		}
		cards, err := fineedit.Plan(in.Frames, in.Captions)
		if err != nil {
			return nil, err
		}
		score, err := fineedit.Assess(in.Frames, in.Captions, cards)
		return map[string]any{"cards": cards, "assessment": score, "seams": observations}, err
	}
	return nil, nil
}

func run(ctx context.Context, input io.Reader, output io.Writer) error {
	dec, enc := json.NewDecoder(input), json.NewEncoder(output)
	dec.DisallowUnknownFields()
	var req request
	if err := dec.Decode(&req); err != nil {
		return err
	}
	names, err := stages(req)
	if err != nil {
		return err
	}
	var nodes []workflow.Node
	registry := workflow.NewRegistry()
	var previous response
	var executionErr error
	for i, name := range names {
		id := fmt.Sprintf("p%02d-%s", i, name)
		node := workflow.Node{ID: id, Capability: "portrait." + id, CapabilityVersion: "1", Input: json.RawMessage("{}")}
		if i > 0 {
			node.DependsOn = []string{nodes[i-1].ID}
		}
		nodes = append(nodes, node)
		err = registry.Register(workflow.Capability{
			Name: node.Capability, Version: "1", Description: "Source-bound portrait " + name,
			InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			Validate: func(raw json.RawMessage) error {
				if string(raw) != "{}" {
					return errors.New("unexpected input")
				}
				return nil
			},
			Execute: func(task context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (result json.RawMessage, failure error) {
				// A task retry cannot replay a partially consumed host exchange.
				if executionErr != nil {
					return nil, executionErr
				}
				defer func() {
					if failure != nil {
						executionErr = failure
					}
				}()
				if i > 0 {
					var prior receipt
					if len(parents) != 1 || json.Unmarshal(parents[0].Value.Output, &prior) != nil || prior.ID != previous.ID {
						return nil, errors.New("missing parent receipt")
					}
					if prior.Stop {
						return json.Marshal(prior)
					}
				}
				if err := task.Err(); err != nil {
					return nil, err
				}
				payload, err := editorial(task, name, previous)
				if err != nil {
					executionErr = err
					return nil, err
				}
				if err = enc.Encode(map[string]any{"id": id, "stage": name, "editorial": payload}); err != nil {
					return nil, err
				}
				var reply response
				if err = dec.Decode(&reply); err != nil {
					return nil, err
				}
				if reply.ID != id || (reply.Stop && reply.Status == "") {
					return nil, errors.New("out of order receipt")
				}
				previous = reply
				return json.Marshal(reply.receipt)
			},
		})
		if err != nil {
			return err
		}
	}
	app, completion, err := dagwait.Open(ctx, stepharbor.Config{Storage: memory.Storage(), RecordCodec: record.RecordOptions{}, Workers: 1, ConfigureWorker: func(_ stepharbor.WorkerInfo, c *worker.Config) error { c.Timeout = 45 * time.Minute; return nil }})
	if err != nil {
		return err
	}
	defer app.Close()
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, "portrait-production", "1", dag.Limits{MaxNodes: len(nodes), MaxParallel: 1}, registry)
	if err != nil {
		return err
	}
	compiled, err := binding.Compile(workflow.Definition{ID: "portrait-production", Version: "1", Nodes: nodes})
	if err != nil {
		return err
	}
	if err = app.Start(ctx); err != nil {
		return err
	}
	graph, err := completion.Run(ctx, binding.Handle, "portrait-run", compiled.Nodes)
	if err != nil {
		return errors.Join(executionErr, err)
	}
	var terminal receipt
	if json.Unmarshal(graph.Values[nodes[len(nodes)-1].ID].Output, &terminal) != nil || !terminal.Stop || terminal != previous.receipt {
		return errors.Join(executionErr, errors.New("missing terminal receipt"))
	}
	return enc.Encode(map[string]any{"done": terminal.ID, "status": terminal.Status})
}

func main() {
	if err := run(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
