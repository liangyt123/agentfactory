package videoingest

import (
	"fmt"
	"strings"
	"testing"
)

func TestPhoneUnderlineUsesWholeChromaCells(t *testing.T) {
	f := SemanticFocus{Enter: 3}
	for step, width := range []int{40, 76, 112, 152} {
		svg := f.SVG(int64(step))
		if !strings.Contains(svg, fmt.Sprintf(`M8 126h%d"`, width)) || !strings.Contains(svg, `stroke-width="8"`) {
			t.Fatalf("step %d: %s", step, svg)
		}
	}
}

func TestIntegratedDiagramFocusKeepsTheSamePhoneStrokeAndClearsTheArtwork(t *testing.T) {
	f := &SemanticFocus{MaterialOnly: true, Integrated: true}
	r := PrivateImageRange{CenteredExhibit: true, Focus: f}
	box := r.FocusBox()
	image, _ := CenteredExhibitBoxes()
	// The stroke must occupy at least three physical phone pixels.
	// The opaque housing begins below the verified full image.
	if box.H*integratedFocusStroke < 2*3*144 || box.Y+box.H*114/144 != image.Y+image.H {
		t.Fatalf("focus loses its phone chroma or covers verified artwork: %v vs %v", box, image)
	}
}
