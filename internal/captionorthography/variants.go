// Package captionorthography folds only unambiguous, reciprocal orthographic
// variants. It is not a phonetic or semantic equivalence table.
package captionorthography

import (
	_ "embed"
	"strings"
)

// reciprocal.txt: Unicode 15.1.0 Unihan_Variants, reciprocal single-valued
// kSimplifiedVariant / kTraditionalVariant pairs (ignoring an identity entry
// on the reverse side), sorted by traditional scalar.
// © 2023 Unicode, Inc. Distributed under the Unicode Data Files and Software License.
//
//go:embed reciprocal.txt
var pairs string
var variants = func() map[rune]rune {
	m := map[rune]rune{}
	for _, line := range strings.Fields(pairs) {
		p := []rune(line)
		for i := 0; i < len(p); i += 2 {
			m[p[i]] = p[i+1]
		}
	}
	return m
}()

func Fold(r rune) rune {
	if s, ok := variants[r]; ok {
		return s
	}
	return r
}
