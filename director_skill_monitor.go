package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// A durable operator-approved inbox, not a second scheduler. Each job is
// dispatched to the existing finite StepHarbor skill DAG. No automatic source
// of fresh reference evidence or production approval is implied.
type directorMonitorJob struct {
	Mode  string          `json:"mode"`
	Suite json.RawMessage `json:"suite"`
}
type directorMonitorClaim struct {
	JobSHA    string `json:"job_sha256"`
	PriorHead string `json:"prior_head"`
}
type directorMonitorBinding struct {
	Catalog     string `json:"catalog"`
	Inbox       string `json:"inbox"`
	Provider    string `json:"provider"`
	ProviderSHA string `json:"provider_sha256"`
	Python      string `json:"python"`
	Font        string `json:"font,omitempty"`
	FontSHA     string `json:"font_sha256,omitempty"`
}
type directorMonitorResult struct {
	JobSHA             string          `json:"job_sha256"`
	Decision           string          `json:"decision"`
	CatalogSHA         string          `json:"catalog_sha256"`
	Active             string          `json:"active"`
	ProductionApproved bool            `json:"production_approved"`
	Result             json.RawMessage `json:"result"`
}

var directorMonitorID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}\.json$`)
var directorMonitorHash = regexp.MustCompile(`^[a-f0-9]{64}$`)

func directorMonitorRead(path string, dst any) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, directorStateLimit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > directorStateLimit {
		return nil, errors.New("monitor record too large")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err = d.Decode(dst); err != nil {
		return nil, err
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, errors.New("trailing monitor record")
	}
	return raw, nil
}
func directorMonitorHead(root string) (string, error) {
	var h struct {
		SHA string `json:"sha256"`
	}
	_, err := directorMonitorRead(filepath.Join(root, "head.json"), &h)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !directorMonitorHash.MatchString(h.SHA) {
		return "", errors.New("invalid catalog head")
	}
	return h.SHA, nil
}
func directorMonitorWrite(path string, v any) error {
	// The monitor lock serializes writers. Never overwrite immutable records.
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return fmt.Errorf("record already exists or inaccessible: %s", path)
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(raw) > directorStateLimit {
		return errors.New("monitor record too large")
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".monitor-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	// link creates a new name atomically, without replacing an existing file.
	if err = os.Link(f.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
func runDirectorSkillMonitor(args []string) error {
	fs := flag.NewFlagSet("director-skill-monitor", flag.ContinueOnError)
	inbox := fs.String("inbox", "", "trusted private directory of approved job JSON files")
	root := fs.String("state", "", "private persistent monitor state directory")
	catalog := fs.String("catalog", "", "private technical skill catalog")
	provider := fs.String("provider", "", "absolute trusted provider")
	python := fs.String("python", "", "absolute trusted Python executable")
	font := fs.String("font", "", "absolute trusted font for joint qualification jobs")
	budget := fs.Int("max-jobs", 1, "maximum unfinished jobs to consume this invocation (1..8)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *inbox == "" || *root == "" || *catalog == "" || !filepath.IsAbs(*provider) || !filepath.IsAbs(*python) || *budget < 1 || *budget > 8 {
		return errors.New("require -inbox -state -catalog absolute -provider -python and max-jobs 1..8")
	}
	abs := func(p string) (string, error) { return filepath.Abs(p) }
	in, e := abs(*inbox)
	if e != nil {
		return e
	}
	out, e := abs(*root)
	if e != nil {
		return e
	}
	cat, e := abs(*catalog)
	if e != nil {
		return e
	}
	if in == out || in == cat || out == cat || directorContained(in, out) || directorContained(in, cat) || directorContained(out, in) || directorContained(cat, in) || directorContained(out, cat) || directorContained(cat, out) {
		return errors.New("inbox, monitor and catalog must be separate directories")
	}
	if e = os.MkdirAll(out, 0700); e != nil {
		return e
	}
	if e = os.MkdirAll(cat, 0700); e != nil {
		return e
	}
	in, e = filepath.EvalSymlinks(in)
	if e != nil {
		return e
	}
	out, e = filepath.EvalSymlinks(out)
	if e != nil {
		return e
	}
	cat, e = filepath.EvalSymlinks(cat)
	if e != nil {
		return e
	}
	if in == out || in == cat || out == cat || directorContained(in, out) || directorContained(in, cat) || directorContained(out, in) || directorContained(cat, in) || directorContained(out, cat) || directorContained(cat, out) {
		return errors.New("resolved paths must be separate")
	}
	prov, e := filepath.EvalSymlinks(*provider)
	if e != nil {
		return e
	}
	py, e := filepath.EvalSymlinks(*python)
	if e != nil {
		return e
	}
	hash, e := directorProviderDigest(prov)
	if e != nil {
		return e
	}
	lock, e := os.OpenFile(filepath.Join(out, "monitor.lock"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer func() { lock.Close(); os.Remove(lock.Name()) }()
	binding := directorMonitorBinding{Catalog: cat, Inbox: in, Provider: prov, ProviderSHA: hash, Python: py}
	if *font != "" {
		if !filepath.IsAbs(*font) {
			return errors.New("font must be absolute")
		}
		binding.Font, e = filepath.EvalSymlinks(*font)
		if e != nil {
			return e
		}
		binding.FontSHA, e = jointFileHash(binding.Font)
		if e != nil {
			return e
		}
	}
	bp := filepath.Join(out, "binding.json")
	var stored directorMonitorBinding
	if _, e = directorMonitorRead(bp, &stored); os.IsNotExist(e) {
		if e = directorMonitorWrite(bp, binding); e != nil {
			return e
		}
	} else if e != nil {
		return e
	} else if stored != binding {
		return errors.New("monitor binding changed; operator review required")
	}
	runner := func(args []string, w io.Writer, expected *string) error {
		if binding.Font != "" {
			if h, err := jointFileHash(binding.Font); err != nil || h != binding.FontSHA {
				return errors.New("monitor font changed")
			}
			args = append(args, "-font", binding.Font)
		}
		return runDirectorSkillTo(args, w, expected)
	}
	results, e := directorMonitorDrain(in, out, cat, prov, py, *budget, runner)
	if e != nil {
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(results)
}

type directorMonitorRunner func([]string, io.Writer, *string) error

func directorMonitorDrain(in, out, cat, prov, py string, budget int, run directorMonitorRunner) ([]directorMonitorResult, error) {
	entries, e := os.ReadDir(in)
	if e != nil {
		return nil, e
	}
	if len(entries) > 4096 {
		return nil, errors.New("inbox limit exceeded")
	}
	// Recover the unfinished claim first, even if a new earlier filename appears.
	// Claimed inbox records must be retained verbatim; removal is a blocker.
	claims, e := os.ReadDir(out)
	if e != nil {
		return nil, e
	}
	pending := ""
	for _, entry := range claims {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name() + ".json"
		if !directorMonitorID.MatchString(name) {
			return nil, errors.New("invalid monitor state directory")
		}
		var claim directorMonitorClaim
		if _, e := directorMonitorRead(filepath.Join(out, entry.Name(), "claim.json"), &claim); os.IsNotExist(e) {
			continue
		} else if e != nil {
			return nil, e
		}
		var job directorMonitorJob
		raw, e := directorMonitorRead(filepath.Join(in, name), &job)
		if e != nil {
			return nil, fmt.Errorf("claimed job unavailable: %s: %w", name, e)
		}
		h := sha256.Sum256(raw)
		if hex.EncodeToString(h[:]) != claim.JobSHA {
			return nil, errors.New("approved job changed after claim")
		}
		if _, e := os.Stat(filepath.Join(out, entry.Name(), "result.json")); os.IsNotExist(e) {
			if pending != "" {
				return nil, errors.New("multiple unfinished claims; operator review required")
			}
			pending = name
		} else if e != nil {
			return nil, e
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Name() == pending && entries[j].Name() != pending })
	results := []directorMonitorResult{}
	consumed := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		if !entry.Type().IsRegular() || !directorMonitorID.MatchString(name) {
			return results, errors.New("invalid job filename/type")
		}
		var job directorMonitorJob
		raw, e := directorMonitorRead(filepath.Join(in, name), &job)
		if e != nil {
			return results, e
		}
		if (job.Mode != "qualify" && job.Mode != "regression") || len(job.Suite) == 0 || job.Suite[0] != '{' {
			return results, errors.New("invalid job mode/suite")
		}
		hash := sha256.Sum256(raw)
		key := hex.EncodeToString(hash[:])
		dir := filepath.Join(out, strings.TrimSuffix(name, ".json"))
		if e = os.MkdirAll(dir, 0700); e != nil {
			return results, e
		}
		claimPath := filepath.Join(dir, "claim.json")
		resultPath := filepath.Join(dir, "result.json")
		suitePath := filepath.Join(dir, "suite.json")
		renderPath := filepath.Join(dir, "dag")
		var claim directorMonitorClaim
		_, e = directorMonitorRead(claimPath, &claim)
		fresh := os.IsNotExist(e)
		if e != nil && !fresh {
			return results, e
		}
		if !fresh && claim.JobSHA != key {
			return results, errors.New("approved job changed after claim")
		}
		var done directorMonitorResult
		if _, e = directorMonitorRead(resultPath, &done); e == nil {
			if fresh || done.JobSHA != key || done.ProductionApproved || !directorMonitorHash.MatchString(done.CatalogSHA) {
				return results, errors.New("invalid completed job")
			}
			continue
		} else if !os.IsNotExist(e) {
			return results, e
		}
		if consumed >= budget {
			break
		}
		consumed++
		if fresh {
			prior, e := directorMonitorHead(cat)
			if e != nil {
				return results, e
			}
			claim = directorMonitorClaim{JobSHA: key, PriorHead: prior}
			if e = directorMonitorWrite(claimPath, claim); e != nil {
				return results, e
			}
		}
		var suite json.RawMessage
		if _, e = directorMonitorRead(suitePath, &suite); os.IsNotExist(e) {
			if e = directorMonitorWrite(suitePath, job.Suite); e != nil {
				return results, e
			}
		} else if e != nil {
			return results, e
		} else {
			var a, b bytes.Buffer
			if json.Compact(&a, suite) != nil || json.Compact(&b, job.Suite) != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
				return results, errors.New("frozen suite changed")
			}
		}
		argv := []string{"-catalog", cat, "-suite", suitePath, "-output", renderPath, "-provider", prov, "-python", py}
		if job.Mode == "regression" {
			argv = append(argv, "-rollback-test")
		}
		if st, e := os.Stat(renderPath); e == nil && st.IsDir() {
			argv = append(argv, "-resume")
		} else if !os.IsNotExist(e) {
			return results, errors.New("invalid DAG output")
		}
		var buf bytes.Buffer
		if e = run(argv, &buf, &claim.PriorHead); e != nil {
			return results, fmt.Errorf("job %s blocked: %w", name, e)
		}
		var state map[string]json.RawMessage
		if buf.Len() > directorStateLimit || json.Unmarshal(buf.Bytes(), &state) != nil || string(state["terminal"]) != "true" || string(state["promotion_allowed"]) != "false" {
			return results, errors.New("DAG did not return terminal technical decision")
		}
		decision := directorString(state, "decision")
		switch decision {
		case "promote", "rollback", "retain_active", "retain_active_development":
		default:
			return results, errors.New("unexpected technical decision")
		}
		head := directorString(state, "catalog_sha256")
		if !directorMonitorHash.MatchString(head) {
			return results, errors.New("missing catalog evidence")
		}
		done = directorMonitorResult{JobSHA: key, Decision: decision, CatalogSHA: head, Active: directorString(state, "active"), Result: json.RawMessage(bytes.TrimSpace(buf.Bytes()))}
		if e = directorMonitorWrite(resultPath, done); e != nil {
			return results, e
		}
		results = append(results, done)
	}
	return results, nil
}
