package videoingest

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
)

func TestPresenterTimelineRejectsTableLeadInsideReveal(t *testing.T) {
	p := EditingPlan{Frames: 680, LedgerContinuity: true,
		SceneProgram: &SceneProgram{Scenes: []Scene{
			{StartFrame: 0, EndFrame: 517, Presenter: FullScenePresenter()},
			{StartFrame: 517, EndFrame: 612, Presenter: FullScenePresenter()},
			{StartFrame: 612, EndFrame: 680, Presenter: FullScenePresenter()},
		}},
		RhetoricalPresentation: []RhetoricalPresentation{{Exclusion: 297, Turn: 393, Return: 411, Exit: 438, Push: 6, Scale: 124, PresenterOnly: true}},
		SourceTables:           []SourceTable{{Open: 438, LeadUntil: 490, LedgerPalette: &templaterules.Palette{}, Rows: []SourceTableRow{{Asset: 1, Reveal: 517, Until: 612}}}},
	}

	// The foreground ends and the lead may open on the very same
	// boundary; the first number and the gap do not own separate cameras.
	if err := p.ValidatePresenterOnlyRhetoric(); err != nil {
		t.Fatal(err)
	}
	if err := p.validatePresenterOwnership(); err != nil {
		t.Fatal(err)
	}
	track := buildPresenterTimeline(p)
	if len(track.tables) != 2 || track.tables[0].at != 438 || track.tables[1].at != 517 || !track.tables[1].resetTilt ||
		len(track.scenes[1].before) != 0 || len(track.scenes[2].before) != 1 {
		t.Fatalf("expected one owner at the shared ledger cut and a new scene owner at table exit: %+v", track.tables)
	}
	if len(track.reveals) != 2 || track.reveals[0].at != 393 || track.reveals[0].push != 6 || track.reveals[0].scale != 124 || track.reveals[1].at != 411 {
		t.Fatalf("camera timing changed: %+v", track.reveals)
	}
	p.SourceTables[0].Open--
	if err := p.ValidatePresenterOnlyRhetoric(); err == nil || !strings.Contains(err.Error(), "including lead") {
		t.Fatalf("table can start under the answer if only the numeric rows are checked: %v", err)
	}
	p.SourceTables[0].Open++
	// A competing tween entirely in the gap [490,517) still conflicts
	// with the table: a temporarily empty overlay does not give up the camera.
	p.SceneProgram.Scenes = append([]Scene{
		{StartFrame: 0, EndFrame: 490, Presenter: FullScenePresenter()},
		{StartFrame: 490, EndFrame: 517, Presenter: FullScenePresenter(), PresenterMotion: []SceneKey{{At: 0}, {At: 10}}},
	}, p.SceneProgram.Scenes[1:]...)
	if err := p.validatePresenterOwnership(); err == nil || !strings.Contains(err.Error(), "presenter motion") {
		t.Fatalf("overlapping camera motion was not rejected: %v", err)
	}
}
