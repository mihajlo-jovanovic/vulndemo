package query

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// stripDiacritics returns the input with all combining marks removed,
// mirroring Python's `unicodedata.normalize("NFKD", text)` followed by
// dropping characters in the Mn (Mark, Nonspacing) category.
//
// Used by ScoreNodes and FindNode so accented terms ("café") match
// unaccented labels ("cafe") and vice versa.
func stripDiacritics(s string) string {
	if s == "" {
		return s
	}
	t := norm.NFKD.String(s)
	var b strings.Builder
	b.Grow(len(t))
	for _, r := range t {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
