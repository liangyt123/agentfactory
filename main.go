package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxSource = 8 << 20

type Object struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Locator string `json:"locator"`
	Text    string `json:"text"`
}
type Inventory struct {
	Sources map[string]string `json:"source_sha256"`
	Objects []Object          `json:"objects"`
}
type Segment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}
type Transcript struct {
	Segments []Segment `json:"segments"`
}
type Claim struct {
	ID        string     `json:"id"`
	Statement string     `json:"statement"`
	Origin    string     `json:"origin"`
	Evidence  []Evidence `json:"evidence"`
}
type Evidence struct {
	ObjectID string `json:"object_id"`
	Quote    string `json:"quote"`
}
type Disposition struct {
	ObjectID string `json:"object_id"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
}
type Candidate struct {
	Claims   []Claim       `json:"claims"`
	Coverage []Disposition `json:"coverage"`
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func readSource(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSource+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSource || !utf8.Valid(b) {
		return nil, errors.New("invalid or oversized UTF-8 source")
	}
	return b, nil
}

var stamp = regexp.MustCompile(`^([0-9]{2,}):([0-5][0-9]):([0-5][0-9]),([0-9]{3})$`)

func millis(s string) (int64, error) {
	m := stamp.FindStringSubmatch(s)
	if m == nil {
		return 0, fmt.Errorf("invalid timestamp %q", s)
	}
	h, e := strconv.ParseInt(m[1], 10, 32)
	if e != nil {
		return 0, e
	}
	n, _ := strconv.ParseInt(m[2], 10, 64)
	sec, _ := strconv.ParseInt(m[3], 10, 64)
	ms, _ := strconv.ParseInt(m[4], 10, 64)
	return ((h*60+n)*60+sec)*1000 + ms, nil
}
func parseSRT(b []byte) ([]Segment, error) {
	s := strings.TrimPrefix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\ufeff")
	blocks := regexp.MustCompile(`\n[ \t]*\n+`).Split(strings.TrimSpace(s), -1)
	out := make([]Segment, 0, len(blocks))
	var last int64
	for i, block := range blocks {
		lines := strings.Split(block, "\n")
		if len(lines) < 3 || strings.TrimSpace(lines[0]) != strconv.Itoa(i+1) {
			return nil, fmt.Errorf("invalid SRT cue %d", i+1)
		}
		times := strings.Split(lines[1], " --> ")
		if len(times) != 2 {
			return nil, fmt.Errorf("invalid cue range %d", i+1)
		}
		a, e := millis(times[0])
		if e != nil {
			return nil, e
		}
		z, e := millis(times[1])
		if e != nil {
			return nil, e
		}
		if a < last || z <= a {
			return nil, fmt.Errorf("overlap or invalid range at cue %d", i+1)
		}
		last = z
		out = append(out, Segment{float64(a) / 1000, float64(z) / 1000, strings.Join(lines[2:], "\n")})
	}
	return out, nil
}

// URL references are lexical inventory entries, not downloaded or trusted assets.
var urlPattern = regexp.MustCompile(`https?://[^\s<>"\x27)\]]+`)

func inventory(srt, transcript, doc []byte) (Inventory, error) {
	inv := Inventory{Sources: map[string]string{}}
	add := func(source, kind, loc, text string) {
		inv.Objects = append(inv.Objects, Object{digest([]byte(inv.Sources[source] + "\x00" + source + "\x00" + kind + "\x00" + loc)), kind, source + ":" + loc, text})
	}
	if (len(srt) == 0) != (len(transcript) == 0) {
		return inv, errors.New("SRT and JSON must be supplied together")
	}
	if len(srt) > 0 {
		inv.Sources["srt"] = digest(srt)
		inv.Sources["json"] = digest(transcript)
		cues, e := parseSRT(srt)
		if e != nil {
			return inv, e
		}
		var tr Transcript
		if e = json.Unmarshal(transcript, &tr); e != nil {
			return inv, e
		}
		if len(cues) != len(tr.Segments) {
			return inv, errors.New("subtitle count mismatch")
		}
		for i, c := range cues {
			j := tr.Segments[i]
			if c != j {
				return inv, fmt.Errorf("SRT/JSON mismatch at cue %d", i+1)
			}
			add("srt", "cue", fmt.Sprintf("%d@%.3f-%.3f", i+1, c.Start, c.End), c.Text)
		}
	}
	if len(doc) > 0 {
		inv.Sources["document"] = digest(doc)
		for i, line := range strings.Split(string(doc), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			loc := strconv.Itoa(i + 1)
			kind := "line"
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				kind = "heading"
			}
			add("document", kind, loc, line)
			for _, m := range urlPattern.FindAllStringIndex(line, -1) {
				add("document", "url", fmt.Sprintf("%s:%d", loc, m[0]), line[m[0]:m[1]])
			}
		}
	}
	if len(inv.Objects) == 0 {
		return inv, errors.New("no source objects")
	}
	return inv, nil
}

// check validates bookkeeping only. It cannot certify meaning or experiments.
func check(inv Inventory, c Candidate) error {
	objects := map[string]string{}
	for _, o := range inv.Objects {
		objects[o.ID] = o.Text
	}
	covered := map[string]bool{}
	ids := map[string]bool{}
	linked := map[string]bool{}
	for _, claim := range c.Claims {
		if strings.TrimSpace(claim.ID) == "" || ids[claim.ID] || strings.TrimSpace(claim.Statement) == "" {
			return errors.New("invalid or duplicate claim")
		}
		ids[claim.ID] = true
		switch claim.Origin {
		case "source", "inferred", "unknown":
		default:
			return errors.New("invalid origin")
		}
		if claim.Origin == "source" && len(claim.Evidence) == 0 {
			return errors.New("source claim lacks evidence")
		}
		for _, e := range claim.Evidence {
			t, ok := objects[e.ObjectID]
			if !ok || strings.TrimSpace(e.Quote) == "" || !strings.Contains(t, e.Quote) {
				return errors.New("invalid evidence quote")
			}
			linked[e.ObjectID] = true
		}
	}
	for _, d := range c.Coverage {
		if _, ok := objects[d.ObjectID]; !ok || covered[d.ObjectID] {
			return errors.New("unknown or duplicate coverage object")
		}
		covered[d.ObjectID] = true
		switch d.Status {
		case "extracted":
			if !linked[d.ObjectID] {
				return errors.New("extracted object has no claim evidence")
			}
		case "irrelevant", "conflict", "unknown":
			if strings.TrimSpace(d.Reason) == "" {
				return errors.New("coverage reason required")
			}
		default:
			return errors.New("invalid coverage status")
		}
	}
	if len(covered) != len(objects) {
		return fmt.Errorf("coverage incomplete: %d/%d", len(covered), len(objects))
	}
	return nil
}
func run() error {
	srt := flag.String("srt", "", "SRT file")
	tr := flag.String("json", "", "matching timestamp JSON")
	doc := flag.String("doc", "", "Markdown document")
	candidate := flag.String("candidate", "", "optional candidate JSON to check")
	learning := learningFlags()
	research := researchFlags()
	reviewFrom := flag.String("review-research-from", "", "explicitly authorize model review of a research report")
	reviewBudget := flag.Int("review-max-calls", 0, "maximum model calls for research review")
	recipeFrom := flag.String("compile-recipe-from", "", "compile a versioned Recipe from a learning report")
	recipeReview := flag.String("recipe-review-from", "", "optional evidence review report used by Recipe compiler")
	recipePrevious := flag.String("recipe-previous", "", "previous Recipe artifact reference for an explicit new version")
	productionRecipe := flag.String("production-from-recipe", "", "learned Recipe artifact reference for a new product request")
	productionRequest := flag.String("production-request", "", "UTF-8 text file containing the new product request")
	productionPlanOnly := flag.Bool("production-plan", false, "validate inputs and report the production model-call budget without calling a model")
	produce := flag.Bool("produce", false, "explicitly invoke one model call to generate a candidate production DAG")
	flag.Parse()
	if *productionRecipe != "" || *productionRequest != "" || *productionPlanOnly || *produce {
		if *srt != "" || *tr != "" || *doc != "" || *candidate != "" || learning.learn || learning.plan ||
			research.from != "" || research.execute || research.budget != 0 || *reviewFrom != "" ||
			*reviewBudget != 0 || *recipeFrom != "" || *recipeReview != "" || *recipePrevious != "" {
			return errors.New("production planning is a separate operation")
		}
		if *productionPlanOnly == *produce {
			return errors.New("choose exactly one of -production-plan or -produce")
		}
		if *produce && learning.maxCalls != 1 {
			return errors.New("use -produce -max-calls 1 to explicitly budget the production model call")
		}
		if *productionPlanOnly && learning.maxCalls != 0 {
			return errors.New("-production-plan does not invoke a model; omit -max-calls")
		}
		return runProduction(*productionRecipe, *productionRequest, learning.artifactDir, *productionPlanOnly, learning.maxCalls)
	}
	if *recipeFrom != "" || *recipeReview != "" || *recipePrevious != "" {
		if *srt != "" || *tr != "" || *doc != "" || *candidate != "" || learning.learn || learning.plan || learning.maxCalls != 0 || research.from != "" || research.execute || research.budget != 0 || *reviewFrom != "" || *reviewBudget != 0 {
			return errors.New("Recipe compilation is a separate operation")
		}
		return runRecipeCompile(*recipeFrom, *recipeReview, *recipePrevious, learning.artifactDir)
	}
	if *reviewFrom != "" || *reviewBudget != 0 {
		if *srt != "" || *tr != "" || *doc != "" || *candidate != "" || learning.learn || learning.plan || learning.maxCalls != 0 || research.from != "" || research.execute || research.budget != 0 {
			return errors.New("research review is a separate operation")
		}
		return runResearchReview(*reviewFrom, learning.artifactDir, *reviewBudget)
	}
	if research.from != "" || research.execute || research.budget != 0 {
		if *srt != "" || *tr != "" || *doc != "" || *candidate != "" || learning.learn || learning.plan || learning.maxCalls != 0 {
			return errors.New("research and source learning are separate operations")
		}
		return research.run(learning.artifactDir)
	}
	if *candidate != "" && (learning.learn || learning.plan) {
		return errors.New("candidate checking and learning are separate operations")
	}
	var data [3][]byte
	for i, p := range []string{*srt, *tr, *doc} {
		if p != "" {
			b, e := readSource(p)
			if e != nil {
				return e
			}
			data[i] = b
		}
	}
	inv, e := inventory(data[0], data[1], data[2])
	if e != nil {
		return e
	}
	if learning.learn || learning.plan {
		return learning.run(inv, data)
	}
	if *candidate != "" {
		b, e := readSource(*candidate)
		if e != nil {
			return e
		}
		var c Candidate
		d := json.NewDecoder(strings.NewReader(string(b)))
		d.DisallowUnknownFields()
		if e = d.Decode(&c); e != nil {
			return e
		}
		if d.Decode(new(any)) != io.EOF {
			return errors.New("trailing candidate data")
		}
		if e = check(inv, c); e != nil {
			return e
		}
		fmt.Fprintln(os.Stderr, "bookkeeping passed; semantic and experimental validation not performed")
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(inv)
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
