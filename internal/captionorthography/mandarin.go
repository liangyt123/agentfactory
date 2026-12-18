package captionorthography

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
)

// Stored as groups of Chinese characters with the same Mandarin syllable and tone.
//
//go:embed mandarin.txt.gz
var mandarinGroups []byte

var readingGroups = func() map[rune]int {
	r, err := gzip.NewReader(bytes.NewReader(mandarinGroups))
	if err != nil {
		panic(err)
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		panic(err)
	}
	groups := map[rune]int{}
	for i, s := range strings.Split(string(data), "\n") {
		for _, c := range s {
			groups[c] = i + 1
		}
	}
	return groups
}()

// SameMandarinReading is a guard, not proof of the actual spelling or meaning.
func SameMandarinReading(a, b rune) bool {
	return readingGroups[a] != 0 && readingGroups[a] == readingGroups[b]
}
