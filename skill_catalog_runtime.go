package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const maxSkillRuntimeRequestBytes = 128 << 10

type skillCatalogSnapshot struct {
	Ref        artifact.Ref
	Catalog    skillCatalog
	Generation uint64
	LoadedAt   time.Time
}

type skillCatalogRuntime struct {
	store      artifact.Store
	headPath   string
	reloadMu   sync.Mutex
	current    atomic.Pointer[skillCatalogSnapshot]
	generation uint64
}

type skillRuntimePin struct {
	Catalog artifact.Ref `json:"catalog"`
	SkillID string       `json:"skill_id"`
	Recipe  artifact.Ref `json:"recipe"`
	Version int          `json:"version"`
}

type skillRuntimeSkill struct {
	ID      string       `json:"id"`
	Recipe  artifact.Ref `json:"recipe"`
	Version int          `json:"version"`
}

type skillRuntimeStatus struct {
	Catalog    artifact.Ref       `json:"catalog"`
	Generation uint64             `json:"generation"`
	LoadedAt   time.Time          `json:"loaded_at"`
	Skills     []skillRuntimeSkill `json:"skills"`
}

type skillRuntimeRequest struct {
	Operation string            `json:"operation"`
	Goal      string            `json:"goal,omitempty"`
	Spec      *compositionSpec  `json:"spec,omitempty"`
	PlanRef   *artifact.Ref     `json:"plan_ref,omitempty"`
	Inputs    productionValues  `json:"inputs,omitempty"`
}

type skillRuntimeResponse struct {
	OK        bool                `json:"ok"`
	Operation string              `json:"operation"`
	Error     string              `json:"error,omitempty"`
	Changed   bool                `json:"changed,omitempty"`
	Status    *skillRuntimeStatus `json:"status,omitempty"`
	Catalog   *artifact.Ref       `json:"catalog,omitempty"`
	PlanRef   *artifact.Ref       `json:"plan_ref,omitempty"`
	RunRef    *artifact.Ref       `json:"run_ref,omitempty"`
}

// newSkillCatalogRuntime loads and validates the first immutable catalog
// snapshot before a long-lived runtime can accept work.
func newSkillCatalogRuntime(ctx context.Context, store artifact.Store, headPath string) (*skillCatalogRuntime, error) {
	if ctx == nil || store == nil || headPath == "" {
		return nil, errors.New("skill runtime requires context, artifact store and catalog head path")
	}
	runtime := &skillCatalogRuntime{store: store, headPath: headPath}
	if _, err := runtime.Reload(ctx); err != nil {
		return nil, err
	}
	return runtime, nil
}

func readSkillCatalogHead(path string) (*artifact.Ref, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ref artifact.Ref
	if len(raw) == 0 || len(raw) > 4096 || json.Unmarshal(raw, &ref) != nil || ref.Validate() != nil {
		return nil, errors.New("invalid local catalog head")
	}
	return &ref, nil
}

// Reload atomically publishes a fully loaded catalog snapshot. A malformed
// head or incomplete active Recipe never replaces the last known-good snapshot.
func (r *skillCatalogRuntime) Reload(ctx context.Context) (bool, error) {
	if r == nil || ctx == nil {
		return false, errors.New("skill runtime and context are required")
	}
	r.reloadMu.Lock()
	defer r.reloadMu.Unlock()

	head, err := readSkillCatalogHead(r.headPath)
	if err != nil {
		return false, err
	}
	if head == nil {
		return false, errors.New("skill runtime requires a registered catalog")
	}
	if current := r.current.Load(); current != nil && current.Ref == *head {
		return false, nil
	}

	catalog, ref, err := loadSkillCatalog(ctx, r.store, r.headPath)
	if err != nil {
		return false, err
	}
	if ref == nil || *ref != *head {
		return false, errors.New("catalog head changed during reload; retry")
	}
	for id, entry := range catalog.Skills {
		recipe, err := catalogRecipe(ctx, r.store, entry.Active)
		if err != nil {
			return false, fmt.Errorf("active skill %s failed validation: %w", id, err)
		}
		if recipe.ID != id {
			return false, fmt.Errorf("active Recipe identity differs from catalog key %s", id)
		}
		version := 0
		for _, revision := range entry.History {
			if revision.Recipe == entry.Active {
				version = revision.Version
				break
			}
		}
		if version != recipe.Version {
			return false, fmt.Errorf("active skill %s version differs from its catalog history", id)
		}
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.generation++
	snapshot := &skillCatalogSnapshot{
		Ref: *ref, Catalog: catalog, Generation: r.generation, LoadedAt: time.Now().UTC(),
	}
	r.current.Store(snapshot)
	return true, nil
}

func (r *skillCatalogRuntime) snapshot() (*skillCatalogSnapshot, error) {
	if r == nil {
		return nil, errors.New("skill runtime is required")
	}
	snapshot := r.current.Load()
	if snapshot == nil {
		return nil, errors.New("skill runtime has no valid catalog snapshot")
	}
	return snapshot, nil
}

// PinSkill resolves the current active Recipe once. The returned refs remain
// stable even if a later catalog reload promotes or rolls back the skill.
func (r *skillCatalogRuntime) PinSkill(ctx context.Context, id string) (skillRuntimePin, error) {
	var out skillRuntimePin
	if _, err := r.Reload(ctx); err != nil {
		return out, err
	}
	snapshot, err := r.snapshot()
	if err != nil {
		return out, err
	}
	entry, ok := snapshot.Catalog.Skills[id]
	if !ok {
		return out, errors.New("skill is not registered in the active catalog")
	}
	recipe, err := catalogRecipe(ctx, r.store, entry.Active)
	if err != nil {
		return out, err
	}
	if recipe.ID != id {
		return out, errors.New("active Recipe identity differs from catalog key")
	}
	return skillRuntimePin{Catalog: snapshot.Ref, SkillID: id, Recipe: entry.Active, Version: recipe.Version}, nil
}

// PinComposition captures exactly one catalog snapshot for a new run. The
// resulting immutable plan is unaffected by subsequent hot reloads.
func (r *skillCatalogRuntime) PinComposition(ctx context.Context, spec compositionSpec, goal string, resources productionResources) (pinnedComposition, error) {
	var out pinnedComposition
	if _, err := r.Reload(ctx); err != nil {
		return out, err
	}
	snapshot, err := r.snapshot()
	if err != nil {
		return out, err
	}
	return pinComposition(ctx, r.store, snapshot.Ref, snapshot.Catalog, spec, goal, resources)
}

func (r *skillCatalogRuntime) Status() (skillRuntimeStatus, error) {
	var out skillRuntimeStatus
	snapshot, err := r.snapshot()
	if err != nil {
		return out, err
	}
	out = skillRuntimeStatus{
		Catalog: snapshot.Ref, Generation: snapshot.Generation, LoadedAt: snapshot.LoadedAt,
		Skills: make([]skillRuntimeSkill, 0, len(snapshot.Catalog.Skills)),
	}
	for id, entry := range snapshot.Catalog.Skills {
		version := 0
		for _, revision := range entry.History {
			if revision.Recipe == entry.Active {
				version = revision.Version
				break
			}
		}
		out.Skills = append(out.Skills, skillRuntimeSkill{ID: id, Recipe: entry.Active, Version: version})
	}
	sort.Slice(out.Skills, func(i, j int) bool { return out.Skills[i].ID < out.Skills[j].ID })
	return out, nil
}

// Watch observes atomic catalog-head replacements. Errors are reported but do
// not discard the active snapshot. New planning requests still call Reload
// synchronously and fail closed if the on-disk head is invalid.
func (r *skillCatalogRuntime) Watch(ctx context.Context, interval time.Duration, onChange func(skillRuntimeStatus), onError func(error)) error {
	if r == nil || ctx == nil || interval < 100*time.Millisecond || interval > time.Minute {
		return errors.New("skill runtime polling interval must be between 100ms and 1m")
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				changed, err := r.Reload(ctx)
				if err != nil {
					if onError != nil {
						onError(err)
					}
					continue
				}
				if changed && onChange != nil {
					if status, err := r.Status(); err == nil {
						onChange(status)
					}
				}
			}
		}
	}()
	return nil
}

func decodeSkillRuntimeRequest(raw []byte) (skillRuntimeRequest, error) {
	var request skillRuntimeRequest
	if len(raw) == 0 || len(raw) > maxSkillRuntimeRequestBytes {
		return request, errors.New("empty or oversized skill runtime request")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return request, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return request, errors.New("trailing skill runtime request data")
	}
	if request.Operation == "" {
		return request, errors.New("skill runtime operation is required")
	}
	return request, nil
}

func skillRuntimeError(operation string, err error) skillRuntimeResponse {
	return skillRuntimeResponse{OK: false, Operation: operation, Error: err.Error()}
}

func (r *skillCatalogRuntime) handle(ctx context.Context, request skillRuntimeRequest) skillRuntimeResponse {
	switch request.Operation {
	case "status":
		if request.Goal != "" || request.Spec != nil || request.PlanRef != nil || request.Inputs != nil {
			return skillRuntimeError(request.Operation, errors.New("status accepts no additional fields"))
		}
		status, err := r.Status()
		if err != nil {
			return skillRuntimeError(request.Operation, err)
		}
		return skillRuntimeResponse{OK: true, Operation: request.Operation, Status: &status, Catalog: &status.Catalog}
	case "reload":
		if request.Goal != "" || request.Spec != nil || request.PlanRef != nil || request.Inputs != nil {
			return skillRuntimeError(request.Operation, errors.New("reload accepts no additional fields"))
		}
		changed, err := r.Reload(ctx)
		if err != nil {
			return skillRuntimeError(request.Operation, err)
		}
		status, err := r.Status()
		if err != nil {
			return skillRuntimeError(request.Operation, err)
		}
		return skillRuntimeResponse{OK: true, Operation: request.Operation, Changed: changed, Status: &status, Catalog: &status.Catalog}
	case "plan":
		if request.Spec == nil || request.PlanRef != nil || request.Inputs != nil {
			return skillRuntimeError(request.Operation, errors.New("plan requires spec and goal, and does not accept plan_ref or inputs"))
		}
		plan, err := r.PinComposition(ctx, *request.Spec, request.Goal, productionResources{})
		if err != nil {
			return skillRuntimeError(request.Operation, err)
		}
		ref, err := saveJSON(ctx, r.store, plan)
		if err != nil {
			return skillRuntimeError(request.Operation, err)
		}
		return skillRuntimeResponse{OK: true, Operation: request.Operation, Catalog: &plan.Catalog, PlanRef: &ref}
	case "run":
		if request.PlanRef == nil || request.PlanRef.Validate() != nil || request.Inputs == nil ||
			request.Goal != "" || request.Spec != nil {
			return skillRuntimeError(request.Operation, errors.New("run requires a valid plan_ref and inputs, and does not accept goal or spec"))
		}
		result, runErr := executePinnedComposition(ctx, r.store, *request.PlanRef, request.Inputs, productionResources{}, false)
		ref, err := saveJSON(ctx, r.store, result)
		if err != nil {
			return skillRuntimeError(request.Operation, err)
		}
		response := skillRuntimeResponse{OK: runErr == nil, Operation: request.Operation, RunRef: &ref}
		if runErr != nil {
			response.Error = runErr.Error()
		}
		return response
	default:
		return skillRuntimeError(request.Operation, errors.New("unknown skill runtime operation"))
	}
}

func runSkillRuntime(args []string) error {
	return runSkillRuntimeIO(context.Background(), args, os.Stdin, os.Stdout, os.Stderr)
}

// runSkillRuntimeIO is a long-lived JSONL host. It reloads Skill data while
// retaining immutable per-run plans; compiled Go capabilities remain fixed
// until the process is restarted with a new binary.
func runSkillRuntimeIO(parent context.Context, args []string, input io.Reader, output, log io.Writer) error {
	if parent == nil || input == nil || output == nil || log == nil {
		return errors.New("skill runtime requires context and streams")
	}
	fs := flag.NewFlagSet("skill-runtime", flag.ContinueOnError)
	fs.SetOutput(log)
	head := fs.String("catalog", "data/skill-catalog.json", "local skill catalog head")
	artifactDir := fs.String("artifacts", "data/artifacts", "private artifact store")
	pollInterval := fs.Duration("poll-interval", 500*time.Millisecond, "catalog hot-reload interval (100ms..1m)")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *pollInterval < 100*time.Millisecond || *pollInterval > time.Minute {
		return errors.New("skill-runtime accepts no positional arguments and requires poll interval 100ms..1m")
	}
	store, err := artifact.NewFilesystem(*artifactDir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	runtime, err := newSkillCatalogRuntime(ctx, store, *head)
	if err != nil {
		return err
	}
	if status, err := runtime.Status(); err == nil {
		fmt.Fprintf(log, "agentfactory skill runtime loaded catalog=%s generation=%d poll=%s\n",
			status.Catalog.SHA256, status.Generation, pollInterval.String())
	}
	if err := runtime.Watch(ctx, *pollInterval, func(status skillRuntimeStatus) {
		fmt.Fprintf(log, "agentfactory skill catalog hot-reloaded catalog=%s generation=%d\n",
			status.Catalog.SHA256, status.Generation)
	}, func(err error) {
		fmt.Fprintf(log, "agentfactory skill catalog reload rejected; retaining last good snapshot: %v\n", err)
	}); err != nil {
		return err
	}

	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), maxSkillRuntimeRequestBytes+1)
	encoder := json.NewEncoder(output)
	for scanner.Scan() {
		raw := bytes.TrimSpace(scanner.Bytes())
		if len(raw) == 0 {
			continue
		}
		request, err := decodeSkillRuntimeRequest(raw)
		if err != nil {
			if err := encoder.Encode(skillRuntimeError("", err)); err != nil {
				return err
			}
			continue
		}
		requestCtx, requestCancel := context.WithTimeout(ctx, 30*time.Minute)
		response := runtime.handle(requestCtx, request)
		requestCancel()
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}
