package config

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// fullCaseFoldMappings holds the Unicode full case-fold mappings
// (CaseFolding.txt status C and F) whose folded form differs from the
// simple (single-rune) lowercase mapping that unicode.ToLower and
// strings.ToLower apply. It covers, among others, ß -> ss, the Latin
// ligatures, final sigma, the micro sign, long s, dotted capital I,
// and the Greek letters with ypogegrammeni.
var fullCaseFoldMappings = map[rune]string{
	'\u00df': "ss",           // ß
	'\u1e9e': "ss",           // ẞ capital sharp s
	'\u0130': "i\u0307",      // İ
	'\u0149': "\u02bcn",      // ŉ
	'\u017f': "s",            // ſ long s
	'\u00b5': "\u03bc",       // µ micro sign -> μ
	'\u03c2': "\u03c3",       // ς final sigma -> σ
	'\u01f0': "j\u030c",      // ǰ
	'\u0587': "\u0575\u0582", // և Armenian ligature ech yiwn
	'\u1e96': "h\u0331",      // ẖ
	'\u1e97': "t\u0308",      // ẗ
	'\u1e98': "w\u030a",      // ẘ
	'\u1e99': "y\u030a",      // ẙ
	'\u1e9a': "a\u02be",      // ẚ
	'\u1e9b': "s\u0307",      // ẛ
	'\u03d0': "\u03b2",       // ϐ beta symbol
	'\u03d1': "\u03b8",       // ϑ theta symbol
	'\u03d5': "\u03c6",       // ϕ phi symbol
	'\u03d6': "\u03c0",       // ϖ pi symbol
	'\u03f0': "\u03ba",       // ϰ kappa symbol
	'\u03f1': "\u03c1",       // ϱ rho symbol
	'\u03f4': "\u03b8",       // ϴ theta symbol (capital)
	'\u03f5': "\u03b5",       // ϵ lunate epsilon
	'\u1fbe': "\u03b9",       // ι ypogegrammeni
	'\ufb00': "ff",           // ﬀ
	'\ufb01': "fi",           // ﬁ
	'\ufb02': "fl",           // ﬂ
	'\ufb03': "ffi",          // ﬃ
	'\ufb04': "ffl",          // ﬄ
	'\ufb05': "st",           // ﬅ
	'\ufb06': "st",           // ﬆ
	'\ufb13': "\u0574\u0576", // ﬓ Armenian ligature men now
	'\ufb14': "\u0574\u0565", // ﬔ men ech
	'\ufb15': "\u0574\u056b", // ﬕ men ini
	'\ufb16': "\u057e\u0576", // ﬖ vewn now
	'\ufb17': "\u0574\u058d", // ﬗ men xeh
	// Greek capitals with ypogegrammeni (titlecase digraphs): fold to
	// the lowercase letter with ypogegrammeni plus iota.
	'\u1f88': "\u1f80\u03b9", '\u1f89': "\u1f81\u03b9",
	'\u1f8a': "\u1f82\u03b9", '\u1f8b': "\u1f83\u03b9",
	'\u1f8c': "\u1f84\u03b9", '\u1f8d': "\u1f85\u03b9",
	'\u1f8e': "\u1f86\u03b9", '\u1f8f': "\u1f87\u03b9",
	'\u1f98': "\u1f90\u03b9", '\u1f99': "\u1f91\u03b9",
	'\u1f9a': "\u1f92\u03b9", '\u1f9b': "\u1f93\u03b9",
	'\u1f9c': "\u1f94\u03b9", '\u1f9d': "\u1f95\u03b9",
	'\u1f9e': "\u1f96\u03b9", '\u1f9f': "\u1f97\u03b9",
	'\u1fa8': "\u1fa0\u03b9", '\u1fa9': "\u1fa1\u03b9",
	'\u1faa': "\u1fa2\u03b9", '\u1fab': "\u1fa3\u03b9",
	'\u1fac': "\u1fa4\u03b9", '\u1fad': "\u1fa5\u03b9",
	'\u1fae': "\u1fa6\u03b9", '\u1faf': "\u1fa7\u03b9",
	'\u1fbc': "\u1fb3\u03b9", // ᾼ
	'\u1fcc': "\u1fc3\u03b9", // ῌ
	'\u1ffc': "\u1ff3\u03b9", // ῼ
}

// fullCaseFold returns the full Unicode case folding of s: every
// rune with a full-fold mapping (see fullCaseFoldMappings) expands
// to that mapping, and every other rune maps through the simple
// lowercase mapping. Volumes with full case folding (such as ext4
// directories created with the +F casefold feature) equate ß with
// ss, so absent names must be compared under this folding, not under
// simple lowercasing. Invalid UTF-8 falls back to strings.ToLower so
// distinct raw byte names keep the simple-fold behavior.
func fullCaseFold(s string) string {
	if !utf8.ValidString(s) {
		return strings.ToLower(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if fold, ok := fullCaseFoldMappings[r]; ok {
			b.WriteString(fold)
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}
