package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestApprovedProjectOrdering(t *testing.T) {
	for _, fail := range []bool{false, true} {
		var stages []string
		err := approvedStages(context.Background(), strings.Repeat("a", 64), func(ctx context.Context, s string) error {
			stages = append(stages, s)
			if fail && s == "render" {
				return errors.New("failed render")
			}
			return nil
		})
		want := "validate render verify"
		if fail {
			want = "validate render"
		}
		if (err != nil) != fail || strings.Join(stages, " ") != want {
			t.Fatalf("%v: %v", stages, err)
		}
	}
}
