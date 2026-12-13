package config

import (
	"sort"
	"unicode/utf8"
)

// Hangul syllable decomposition constants (Unicode Standard, Hangul
// Syllables): syllables decompose algorithmically into leading and
// vowel jamo, plus a trailing jamo when present.
const (
	hangulSyllableBase  = 0xAC00
	hangulSyllableLast  = 0xD7A3
	hangulJamoLeadBase  = 0x1100
	hangulJamoVowelBase = 0x1161
	hangulJamoTailBase  = 0x11A7
	hangulVowelCount    = 21
	hangulTailCount     = 28
)

// decomposeFold returns the compatibility (NFKD) decomposition of
// s with combining marks in canonical order, so canonically and
// compatibility equivalent spellings (composed versus decomposed,
// ligatures versus letters) fold to one string. It uses only the
// standard library: the generated table in normalize_data.go holds
// every decomposition mapping and combining class, and Hangul
// syllables follow the algorithmic decomposition. Compatibility
// decompositions are folded fail-closed: normalization-insensitive
// filesystems vary in which compatibility classes they equate (some
// equate ligatures, wide and superscript forms), and equating a
// pair a volume actually distinguishes only rejects a job pair
// unnecessarily, while missing one it does equate can overwrite
// output. Default-ignorable code points are dropped, as the Linux
// kernel's utf8_casefold removes them on full-folding volumes.
// Invalid UTF-8 is returned unchanged so distinct raw byte names
// never falsely collide through this fold.
func decomposeFold(s string) string {
	if !utf8.ValidString(s) {
		return s
	}
	decomposed := make([]rune, 0, len(s))
	for _, r := range s {
		decomposed = appendDecomposed(decomposed, r)
	}
	return string(reorderCombiningMarks(decomposed))
}

func appendDecomposed(dst []rune, r rune) []rune {
	if isDefaultIgnorable(r) {
		return dst
	}
	if r >= hangulSyllableBase && r <= hangulSyllableLast {
		syllable := r - hangulSyllableBase
		lead := hangulJamoLeadBase + syllable/(hangulVowelCount*hangulTailCount)
		vowel := hangulJamoVowelBase + (syllable/hangulTailCount)%hangulVowelCount
		dst = append(dst, lead, vowel)
		if tail := syllable % hangulTailCount; tail != 0 {
			dst = append(dst, hangulJamoTailBase+tail)
		}
		return dst
	}
	if seq, ok := compatibilityDecomposition[r]; ok {
		for _, sub := range seq {
			dst = appendDecomposed(dst, sub)
		}
		return dst
	}
	return append(dst, r)
}

// reorderCombiningMarks stable-sorts each run of combining marks
// following a starter by canonical combining class, mirroring the
// canonical ordering algorithm: canonically equivalent sequences
// (the same marks in a different input order) yield one sequence.
func reorderCombiningMarks(runes []rune) []rune {
	ordered := make([]rune, 0, len(runes))
	var marks []rune
	flush := func() {
		sort.SliceStable(marks, func(i, j int) bool {
			return canonicalCombiningClass[marks[i]] < canonicalCombiningClass[marks[j]]
		})
		ordered = append(ordered, marks...)
		marks = marks[:0]
	}
	for _, r := range runes {
		if canonicalCombiningClass[r] == 0 {
			flush()
			ordered = append(ordered, r)
			continue
		}
		marks = append(marks, r)
	}
	flush()
	return ordered
}
