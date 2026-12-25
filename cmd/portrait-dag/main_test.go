package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/fineedit"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestDispatchAndStop(t *testing.T) {
	const prefix = "runtime source roughcut splice finecut voice template director assets mix encode inspect precheck review export"
	for _, tc := range []struct {
		stop  int
		order string
	}{
		{0, "runtime"},
		{2, "runtime source roughcut"},
		{12, prefix[:len(prefix)-len(" review export")]},
		{22, prefix + " repair assets mix encode inspect precheck review export"},
	} {
		t.Run(fmt.Sprint(tc.stop), func(t *testing.T) {
			var in, out bytes.Buffer
			enc := json.NewEncoder(&in)
			enc.Encode(request{Mode: "production", Retries: 2})
			names := strings.Fields(tc.order)
			for i, name := range names {
				r := response{receipt: receipt{ID: fmt.Sprintf("p%02d-%s", i, name), Stop: i == tc.stop, Status: "test"}}
				if name == "source" {
					r.Frames = 300
					for j, word := range []string{"先看", "产业", "真相", "产业真相", "为什么", "闪迪"} {
						r.Tokens = append(r.Tokens, videoingest.CutToken{Index: j, Text: word, StartMS: int64(j) * 400, EndMS: int64(j)*400 + 360, Score: 1})
					}
				}
				if name == "splice" {
					r.Frames = 300
					r.Captions = []fineedit.Cue{{Start: 90, End: 130, Text: "但这不是危机的结论"}}
				}
				if name == "review" && i == 13 || name == "export" && i == 14 {
					r.Status = "skipped"
				}
				if err := enc.Encode(r); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := run(ctx, &in, &out); err != nil {
				t.Fatal(err)
			}
			dec := json.NewDecoder(&out)
			for _, name := range names {
				var p struct {
					Stage     string
					Editorial json.RawMessage
				}
				if err := dec.Decode(&p); err != nil || p.Stage != name {
					t.Fatal(err, p.Stage, name)
				}
				if name == "roughcut" && !bytes.Contains(p.Editorial, []byte("retake")) {
					t.Fatal(string(p.Editorial))
				}
				if name == "finecut" && !bytes.Contains(p.Editorial, []byte("但这不是危机的结论")) {
					t.Fatal(string(p.Editorial))
				}
			}
			var end struct{ Done string }
			if dec.Decode(&end) != nil || end.Done != fmt.Sprintf("p%02d-%s", tc.stop, names[tc.stop]) || dec.More() {
				t.Fatal(end)
			}
		})
	}
}

func TestRejectForeignReceipt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	err := run(ctx, strings.NewReader(`{"mode":"production"} {"id":"p10-inspect","stop":true,"status":"approved"}`), &out)
	if err == nil || ctx.Err() != nil || bytes.Contains(out.Bytes(), []byte("done")) {
		t.Fatal(err, out.String())
	}
}
