package config

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// fullCaseFold returns the full Unicode case folding of s: every
// rune with a full-fold mapping (see fullCaseFoldMappings in
// casefold_data.go) expands to that mapping, and every other rune
// maps through the simple lowercase mapping. The generated table
// is complete for Unicode 16.0.0, including single-rune mappings
// for already-lowercase letters (such as U+1C80 folding to U+0432)
// that a lowercase-only fallback would miss. Volumes with full
// case folding (such as ext4 directories created with the +F
// casefold feature) equate ß with ss, so absent names must be
// compared under this folding, not under simple lowercasing.
// Invalid UTF-8 falls back to strings.ToLower so distinct raw
// byte names keep the simple-fold behavior.
func fullCaseFold(s string) string {
	return foldCaseWith(s, fullCaseFoldMappings)
}

// simpleCaseFold returns the simple Unicode case folding of s:
// every rune with a simple-fold mapping (see
// simpleCaseFoldMappings in casefold_data.go) maps to that rune,
// and every other rune maps through the simple lowercase mapping.
// Simple-fold volumes (such as APFS case-insensitive directories)
// apply the C and S case-fold mappings, which differ from plain
// lowercasing for already-lowercase letters (such as U+1C80 and
// the micro sign), so absent names must be compared under this
// folding. Invalid UTF-8 falls back to strings.ToLower.
func simpleCaseFold(s string) string {
	return foldCaseWith(s, simpleCaseFoldMappings)
}

func foldCaseWith(s string, mappings map[rune]string) string {
	if !utf8.ValidString(s) {
		return strings.ToLower(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if fold, ok := mappings[r]; ok {
			b.WriteString(fold)
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// isDefaultIgnorable reports whether r is a Default_Ignorable_Code_Point
// in Unicode 16.0.0 (see defaultIgnorableRanges in casefold_data.go).
// Full-folding volumes remove these code points when comparing
// names, so a spelling carrying one (such as U+FE0F VARIATION
// SELECTOR-16) aliases the spelling without it.
func isDefaultIgnorable(r rune) bool {
	for _, rng := range defaultIgnorableRanges {
		if r >= rng[0] && r <= rng[1] {
			return true
		}
	}
	return false
}
