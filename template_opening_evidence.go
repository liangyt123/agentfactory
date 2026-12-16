package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"time"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const openingEvidenceSchema = "agentfactory.template-opening-evidence/v1"
const openingEvidenceFrames = 750
const openingEvidenceInstruction = `Inspect only the ordered frame samples for each candidate. Return exactly one JSON object {"observations":[...]}; give one item for every candidate in the supplied order. Each item has "id", "transition", "before", "after", and "subject_continuity". "transition" is one of "cut", "sampled_change", "no_clear_change", "unknown"; use "cut" only when adjacent before/after images visibly change and there is no intermediate image between them. For "before" and "after" describe the stable earliest and latest context images for the entire group, not just the two adjacent images in the middle. If a context endpoint is itself ambiguous, use unknown for that endpoint. Use one of "presenter_full", "subject_full", "subject_with_presenter", "other", "unknown"; for "subject_continuity" use "same_visible_subject", "changed_visible_subject", "unknown". A before/after comparison does not prove motion between non-adjacent frames, audio, words, author intent or named narrative roles. The candidate label is a measurement hint, not evidence that a cut occurred. Never infer unshown states or add facts, timestamps, prose, or labels from on-screen text. A single anchor has one frame: before and after must repeat the same observed layout, and transition and subject_continuity must both be "unknown". In change groups, use the labeled immediately-before and immediately-after images for a proposed cut, and consult earlier/later context: a flash or return to essentially the same view is not proof of a cut. If the visible images cannot distinguish these mechanisms, return "unknown".`

type openingSample struct {
	Frame int          `json:"frame_30fps"`
	Image artifact.Ref `json:"image"`
}
type openingCandidate struct {
	ID      string          `json:"id"`
	Kind    string          `json:"candidate_hint"`
	Samples []openingSample `json:"samples"`
}
type openingRequest struct {
	Schema     string             `json:"schema"`
	SourceSHA  string             `json:"reference_sha256"`
	Frames     int                `json:"measured_frames_30fps"`
	Candidates []openingCandidate `json:"candidates"`
	RequestSHA string             `json:"request_sha256"`
}
type openingObservation struct {
	ID                string `json:"id"`
	Transition        string `json:"transition"`
	Before            string `json:"before"`
	After             string `json:"after"`
	SubjectContinuity string `json:"subject_continuity"`
}
type openingReceipt struct {
	Schema     string `json:"schema"`
	RequestSHA string `json:"request_sha256"`
	Result     struct {
		Observations []openingObservation `json:"observations"`
	} `json:"result"`
}
type openingDelta struct {
	Adjacent int
	Layout   int
}
type openingPick struct {
	at   int
	kind string
}

// Scan only the opening. The low-resolution first pass selects candidates;
// separately sampled high-resolution stills are the visual evidence.
func measureOpening(ctx context.Context, path string) ([]openingDelta, error) {
	const width, height = 48, 68
	cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe", "-threads", "1", "-i", path, "-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", "fps=30,scale=48:80,crop=48:68:0:0,format=gray", "-frames:v", strconv.Itoa(openingEvidenceFrames), "-threads", "1", "-f", "rawvideo", "pipe:1")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	var out []openingDelta
	prev, cur := make([]byte, width*height), make([]byte, width*height)
	var readErr error
	for {
		n, e := io.ReadFull(pipe, cur)
		if e == io.EOF && n == 0 {
			break
		}
		if e != nil || len(out) >= openingEvidenceFrames {
			readErr = errors.New("incomplete or over-budget opening scan")
			_ = pipe.Close()
			break
		}
		if len(out) == 0 {
			out = append(out, openingDelta{})
		} else {
			sum := 0
			tiles := [4]int{}
			for i, a := range cur {
				d := int(a) - int(prev[i])
				sum += absOpening(d)
				tiles[(i/width)/(height/2)*2+(i%width)/(width/2)] += d
			}
			grid := 0
			for _, v := range tiles {
				grid += absOpening(v)
			}
			out = append(out, openingDelta{sum * 100 / len(cur), grid * 100 / len(cur)})
		}
		prev, cur = cur, prev
	}
	if err = errors.Join(readErr, cmd.Wait()); err != nil {
		return nil, err
	}
	if len(out) < 30 {
		return nil, errors.New("reference opening needs at least one second")
	}
	return out, nil
}
func absOpening(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func openingCandidates(d []openingDelta) []openingPick {
	if len(d) < 30 {
		return nil
	}
	picks := []openingPick{{0, "anchor"}, {len(d) - 1, "anchor"}}
	take := func(kind string, limit, floor, spacing int, score func(int) int) {
		type pair struct{ i, s int }
		var rank []pair
		for i := 2; i < len(d)-2; i++ {
			if s := score(i); s >= floor {
				rank = append(rank, pair{i, s})
			}
		}
		sort.SliceStable(rank, func(i, j int) bool { return rank[i].s > rank[j].s })
		for _, r := range rank {
			if limit == 0 {
				break
			}
			near := false
			for _, p := range picks {
				if p.kind != "anchor" && absOpening(p.at-r.i) < spacing {
					near = true
					break
				}
			}
			if near {
				continue
			}
			picks = append(picks, openingPick{r.i, kind})
			limit--
		}
	}
	take("cut_candidate", 5, 1100, 15, func(i int) int { return d[i].Adjacent + d[i].Layout/2 })
	take("layout_candidate", 2, 550, 13, func(i int) int { return d[i].Layout })
	take("motion_candidate", 2, 450, 17, func(i int) int {
		n, sum := 0, 0
		for j := max(1, i-3); j <= min(len(d)-1, i+3); j++ {
			sum += min(1800, d[j].Adjacent)
			n++
		}
		return sum / n
	})
	sort.Slice(picks, func(i, j int) bool { return picks[i].at < picks[j].at })
	return picks
}

func requestOpening(ctx context.Context, store artifact.Store, path string) (openingRequest, error) {
	r := openingRequest{Schema: openingEvidenceSchema}
	a, err := finevisual.OpeningMediaHash(path)
	if err != nil {
		return r, err
	}
	scan, err := measureOpening(ctx, path)
	if err != nil {
		return r, err
	}
	r.SourceSHA, r.Frames = a, len(scan)
	picks := openingCandidates(scan)
	chosen := make(map[int]bool)
	offsets := func(p openingPick) []int {
		if p.kind == "anchor" {
			return []int{p.at}
		}
		return []int{max(0, p.at-12), p.at - 1, p.at, min(r.Frames-1, p.at+12)}
	}
	for _, p := range picks {
		for _, n := range offsets(p) {
			chosen[n] = true
		}
	}
	var numbers []int
	for n := range chosen {
		numbers = append(numbers, n)
	}
	sort.Ints(numbers)
	jpgs, e := finevisual.OpeningFrameJPEGs(ctx, path, numbers)
	if e != nil {
		return r, e
	}
	images := map[int]artifact.Ref{}
	for i, p := range picks {
		candidate := openingCandidate{ID: fmt.Sprintf("o%02d", i+1), Kind: p.kind}
		for _, at := range offsets(p) {
			ref, ok := images[at]
			if !ok {
				jpg, ok := jpgs[at]
				if !ok {
					return r, errors.New("missing exact opening frame")
				}
				ref, e = store.Put(ctx, bytes.NewReader(jpg), "image/jpeg")
				if e != nil {
					return r, e
				}
				images[at] = ref
			}
			candidate.Samples = append(candidate.Samples, openingSample{at, ref})
		}
		r.Candidates = append(r.Candidates, candidate)
	}

	b, err := finevisual.OpeningMediaHash(path)
	if err != nil || a != b {
		return openingRequest{}, errors.New("reference changed during opening evidence extraction")
	}
	r.RequestSHA, err = openingRequestDigest(r)
	return r, err
}
func openingRequestDigest(r openingRequest) (string, error) {
	r.RequestSHA = ""
	b, e := json.Marshal(r)
	if e != nil {
		return "", e
	}
	// Bind the immutable wire instruction to the exact source and candidate data.
	return digest(append(append(b, 0), openingEvidenceInstruction...)), nil
}

func verifyOpening(ctx context.Context, store artifact.Store, r openingRequest, receipt openingReceipt) error {
	h, e := openingRequestDigest(r)
	if e != nil || r.Schema != openingEvidenceSchema || !shaDigest(r.SourceSHA) || r.RequestSHA != h || receipt.RequestSHA != h || receipt.Schema != openingEvidenceSchema {
		return errors.New("opening evidence receipt is not bound to the measured reference request")
	}
	if r.Frames < 30 || r.Frames > openingEvidenceFrames || len(r.Candidates) < 2 || len(r.Candidates) > 11 || len(receipt.Result.Observations) != len(r.Candidates) {
		return errors.New("opening observation coverage outside budget")
	}
	prior := -1
	for i, c := range r.Candidates {
		o := receipt.Result.Observations[i]
		if c.ID != fmt.Sprintf("o%02d", i+1) || o.ID != c.ID || !enumOpening(c.Kind, "anchor", "cut_candidate", "layout_candidate", "motion_candidate") ||
			!enumOpening(o.Transition, "cut", "sampled_change", "no_clear_change", "unknown") || !enumOpening(o.SubjectContinuity, "same_visible_subject", "changed_visible_subject", "unknown") ||
			!enumOpening(o.Before, "presenter_full", "subject_full", "subject_with_presenter", "other", "unknown") || !enumOpening(o.After, "presenter_full", "subject_full", "subject_with_presenter", "other", "unknown") {
			return errors.New("opening observation includes an unsupported or out-of-order visual statement")
		}
		if i == 0 || i == len(r.Candidates)-1 {
			expected := 0
			if i != 0 {
				expected = r.Frames - 1
			}
			if c.Kind != "anchor" || len(c.Samples) != 1 || c.Samples[0].Frame != expected || o.Transition != "unknown" || o.SubjectContinuity != "unknown" || o.Before != o.After {
				return errors.New("single opening anchor cannot establish change or continuity")
			}
		} else if c.Kind == "anchor" || len(c.Samples) != 4 || c.Samples[2].Frame != c.Samples[1].Frame+1 || c.Samples[0].Frame != max(0, c.Samples[2].Frame-12) || c.Samples[3].Frame != min(r.Frames-1, c.Samples[2].Frame+12) {
			return errors.New("opening change requires ordered adjacent and settled evidence")
		}
		center := c.Samples[min(2, len(c.Samples)-1)].Frame
		if center <= prior {
			return errors.New("opening candidates are not temporally ordered")
		}
		prior = center
		if o.Transition == "cut" && c.Samples[1].Image.SHA256 == c.Samples[2].Image.SHA256 {
			return errors.New("identical adjacent images cannot support a cut")
		}
		if o.SubjectContinuity != "unknown" && (o.Before == "unknown" || o.After == "unknown") {
			return errors.New("continuity requires both observed endpoints")
		}
		for _, s := range c.Samples {
			if s.Frame < 0 || s.Frame >= r.Frames || s.Image.MediaType != "image/jpeg" || s.Image.Size < 1 || s.Image.Size > 512<<10 {
				return errors.New("opening visual evidence outside budget")
			}
			b, e := readProductionBlob(ctx, store, s.Image, 512<<10)
			if e != nil || digest(b) != s.Image.SHA256 {
				return errors.New("opening visual evidence missing or changed")
			}
			cfg, fmt, e := image.DecodeConfig(bytes.NewReader(b))
			if e != nil || fmt != "jpeg" || cfg.Width != finevisual.Width || cfg.Height != finevisual.Height {
				return errors.New("opening sample not the expected measured JPEG")
			}
		}
	}
	return nil
}
func shaDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func enumOpening(s string, valid ...string) bool {
	for _, v := range valid {
		if v == s {
			return true
		}
	}
	return false
}

type openingPublicCandidate struct {
	ID          string   `json:"id"`
	Kind        string   `json:"candidate_hint"`
	SampleCount int      `json:"sample_count"`
	SampleRoles []string `json:"sample_roles"`
}
type openingPublicPrompt struct {
	Instruction string                   `json:"instruction"`
	Candidates  []openingPublicCandidate `json:"candidates"`
}

func publicOpeningPrompt(req openingRequest) openingPublicPrompt {
	model := openingPublicPrompt{Instruction: openingEvidenceInstruction}
	for _, c := range req.Candidates {
		roles := []string{"anchor"}
		if c.Kind != "anchor" {
			roles = []string{"earlier_context", "immediately_before", "immediately_after", "later_context"}
		}
		model.Candidates = append(model.Candidates, openingPublicCandidate{c.ID, c.Kind, len(c.Samples), roles})
	}
	return model
}

type openingEnvelope struct {
	openingRequest
	Prompt openingPublicPrompt `json:"prompt"`
}

func runOpeningEvidence(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-opening-evidence", flag.ContinueOnError)
	template := f.String("template", "", "local reference video")
	cas := f.String("artifacts", "", "private CAS")
	request := f.String("request", "", "previous private request envelope")
	response := f.String("response", "", "offline visual receipt")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || *cas == "" || *template == "" || (*request == "") != (*response == "") {
		return errors.New("provide local template and private CAS; replay also requires both saved request and response")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	current, e := requestOpening(ctx, store, *template)
	if e != nil {
		return e
	}
	if *request == "" {
		return json.NewEncoder(w).Encode(openingEnvelope{current, publicOpeningPrompt(current)})
	}
	var req openingEnvelope
	if err = readNarrativeFile(*request, 64<<10, &req); err != nil {
		return err
	}
	if !sameRecipeJSON(req.openingRequest, current) || !sameRecipeJSON(req.Prompt, publicOpeningPrompt(current)) {
		return errors.New("opening evidence request does not match locally remeasured source and fixed prompt")
	}
	var rec openingReceipt
	if err = readNarrativeFile(*response, 32<<10, &rec); err != nil {
		return err
	}
	if err = verifyOpening(ctx, store, req.openingRequest, rec); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(struct {
		Schema       string               `json:"schema"`
		SourceSHA    string               `json:"reference_sha256"`
		RequestSHA   string               `json:"request_sha256"`
		Observations []openingObservation `json:"observations"`
		Narration    string               `json:"narration"`
	}{openingEvidenceSchema, req.SourceSHA, req.RequestSHA, rec.Result.Observations, "unknown"})
}
