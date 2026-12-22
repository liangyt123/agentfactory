package videoingest

import (
	"context"
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestPaddleBinding(t *testing.T) {
	b := [][]byte{[]byte("jpeg")}
	row := func(text, box string, score float64) []byte {
		return []byte(fmt.Sprintf(`[{"sha256":"%x","text":%q,"confidence":%v,"box":%s}]`, sha256.Sum256(b[0]), text, score, box))
	}
	valid := row("字幕", "[1,2,30,40]", .95)
	for _, raw := range [][]byte{valid, row("", "[0,0,0,0]", 0)} {
		if _, e := validatePaddle(raw, b); e != nil {
			t.Fatal(e)
		}
	}
	for _, raw := range [][]byte{[]byte("[]"), row("字幕", "[1,2,3,4]", 1.2), row("x", "[1,2,1,1]", 1), row("", "[0,1,0,0]", 0)} {
		if _, e := validatePaddle(raw, b); e == nil {
			t.Fatal("accepted invalid result")
		}
	}
	if _, e := validatePaddle(valid, [][]byte{[]byte("different")}); e == nil {
		t.Fatal("accepted wrong sample")
	}
	if _, e := (PaddleOCR{}).Batch(context.Background(), b); e == nil {
		t.Fatal("missing provider accepted")
	}
}
