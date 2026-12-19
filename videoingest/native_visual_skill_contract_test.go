package videoingest

import (
	"bytes"
	"image"
	"image/jpeg"
	"io"
	"os"
	"slices"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"go.yaml.in/yaml/v3"
)

type nativeVisualSkillFixtures struct {
	Schema   string `yaml:"schema"`
	Scope    string `yaml:"scope"`
	Dummy    bool   `yaml:"examples_are_synthetic"`
	Geometry []struct {
		ID    string `yaml:"id"`
		Clear int    `yaml:"speaker_clear_to_y"`
		Table struct {
			Y int `yaml:"top_y"`
			H int `yaml:"height"`
		} `yaml:"table"`
		Accept bool `yaml:"accept"`
	} `yaml:"ledger_geometry"`
	Windows []struct {
		ID     string `yaml:"id"`
		Lead   int64  `yaml:"lead_from"`
		Onset  int64  `yaml:"approved_fact_onset"`
		First  int64  `yaml:"actual_first_row"`
		Exit   int64  `yaml:"exclusive_cue_exit"`
		Last   int64  `yaml:"actual_last_row"`
		Accept bool   `yaml:"accept"`
	} `yaml:"cue_windows"`
	Materials []struct {
		ID       string `yaml:"id"`
		Subject  string `yaml:"subject_pixels"`
		Exterior string `yaml:"exterior"`
		Accept   bool   `yaml:"accept"`
	} `yaml:"material_proof"`
	Witness struct {
		Resolution struct {
			Width, Height int
		} `yaml:"resolution"`
		Checkpoints []string `yaml:"checkpoints"`
		Animations  string   `yaml:"animations"`
		NeedsReal   bool     `yaml:"needs_real_licensed_input"`
		Detection   bool     `yaml:"claims_automatic_face_or_foreground_detection"`
	} `yaml:"decoded_witness"`
}

func readNativeVisualSkillFixtures(t *testing.T) nativeVisualSkillFixtures {
	t.Helper()
	path := "../.agents/skills/agentfactory-video-storyboard/references/native-visual-contract.yaml"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d := yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	var s nativeVisualSkillFixtures
	if err := d.Decode(&s); err != nil {
		t.Fatal(err)
	}
	var extra any
	if d.Decode(&extra) != io.EOF || s.Schema != "agentfactory.native-visual-skill-fixtures/v1" ||
		s.Scope != "native_phone_presenter_and_document_layout" || !s.Dummy || !s.Witness.NeedsReal || s.Witness.Detection ||
		s.Witness.Resolution.Width != 360 || s.Witness.Resolution.Height != 640 ||
		s.Witness.Animations != "ordered_interval" || !slices.Equal(s.Witness.Checkpoints, []string{"lead_before", "lead_on", "row_before", "row_on", "stable_hold", "exit_after"}) {
		t.Fatal("the director's machine fixtures no longer describe bounded native phone evidence")
	}
	return s
}

func TestNativeSkillsValidateDeclaredPresenterAndCueWindows(t *testing.T) {
	assertions := readNativeVisualSkillFixtures(t)
	if len(assertions.Geometry) != 3 || len(assertions.Windows) != 3 {
		t.Fatal("must keep explicit positive and failure cases")
	}
	real := (TableState{Asset: 1, Ledger: true}).Box()
	for _, c := range assertions.Geometry {
		t.Run(c.ID, func(t *testing.T) {
			layout := SceneBox{X: real.X, W: real.W, H: c.Table.H, Y: c.Table.Y}
			if c.Accept && (layout != real || c.Clear != ledgerForegroundClear) {
				t.Fatal("Skill positive case diverges from the actual compositor")
			}
			if got := validateLedgerPlacement(layout, c.Clear) == nil; got != c.Accept {
				t.Fatalf("presenter/caption occlusion: got %t want %t", got, c.Accept)
			}
		})
	}
	raw := new(bytes.Buffer)
	if err := jpeg.Encode(raw, image.NewGray(image.Rect(0, 0, 576, 300)), nil); err != nil {
		t.Fatal(err)
	}
	j := raw.Bytes()
	ev := SourceEvidenceScene{Job: EvidenceActual, Title: "Water use", Source: "District bulletin", Period: "Q2",
		Metric: "Reservoir", Value: "24%", Context: "district reported result", Crop: j, CropSHA: fineassets.Digest(j)}
	for _, c := range assertions.Windows {
		t.Run(c.ID, func(t *testing.T) {
			p := EditingPlan{Frames: 160, Assets: []fineassets.Placement{{JPEG: j}}, PrivateImageRanges: []PrivateImageRange{
				{Start: c.Onset, End: c.Exit, Asset: 1, EvidenceScene: &ev},
			}, SourceTables: []SourceTable{{Title: "Water use", Open: c.Lead,
				Rows: []SourceTableRow{{Asset: 1, Reveal: c.First, Until: c.Last + 1}}}}}
			states, err := p.TableStates()
			if (err == nil) != c.Accept {
				t.Fatalf("incorrect reveal or stale exit acceptance: %v", err)
			}
			if c.Accept && (len(states) != 2 || states[0].End != c.Onset || states[0].Asset != 0 || states[1].Start != c.Onset || states[1].End != c.Exit) {
				t.Fatalf("wrong measured lead or exact value lifetime: %v", states)
			}
		})
	}
}
