package config

import (
	"strings"
	"testing"
)

func TestDecomposeFold(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "composed e-acute", in: "caf\u00e9.json", want: "cafe\u0301.json"},
		{name: "already decomposed", in: "cafe\u0301.json", want: "cafe\u0301.json"},
		{name: "uppercase composed", in: "\u00c9.json", want: "E\u0301.json"},
		{name: "recursive decomposition", in: "\u212b.json", want: "A\u030a.json"},
		{name: "hangul with trailing jamo", in: "\uac01.json", want: "\u1100\u1161\u11a8.json"},
		{name: "hangul without trailing jamo", in: "\uac00.json", want: "\u1100\u1161.json"},
		{name: "marks reordered by class", in: "a\u0315\u0300", want: "a\u0300\u0315"},
		{name: "leading marks reordered", in: "\u0315\u0300a", want: "\u0300\u0315a"},
		{name: "compatibility ligature decomposes", in: "\ufb01.json", want: "fi.json"},
		{name: "compatibility superscript decomposes", in: "\u00b2.json", want: "2.json"},
		{name: "default ignorable variation selector dropped", in: "\u2764\ufe0f.json", want: "\u2764.json"},
		{name: "default ignorable soft hyphen dropped", in: "a\u00ad.json", want: "a.json"},
		{name: "plain ascii", in: "out.json", want: "out.json"},
		{name: "empty", in: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := decomposeFold(tt.in); got != tt.want {
				t.Errorf("decomposeFold(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
	t.Run("invalid UTF-8 unchanged", func(t *testing.T) {
		in := string([]byte{0xff, '.', 'j'})
		if got := decomposeFold(in); got != in {
			t.Errorf("decomposeFold(invalid) = %q, want unchanged %q", got, in)
		}
	})
}

func TestFullCaseFold(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "sharp s expands to ss", in: "Stra\u00dfe.json", want: "strasse.json"},
		{name: "uppercase SS stays ss", in: "STRASSE.json", want: "strasse.json"},
		{name: "capital sharp s folds to ss", in: "STRA\u1e9eE.json", want: "strasse.json"},
		{name: "ligature expands", in: "\ufb03.json", want: "ffi.json"},
		{name: "dotted capital I expands", in: "\u0130.json", want: "i\u0307.json"},
		{name: "final sigma folds to sigma", in: "\u03c2.json", want: "\u03c3.json"},
		{name: "sigma folds to sigma", in: "\u03a3.json", want: "\u03c3.json"},
		{name: "micro sign folds to mu", in: "\u00b5.json", want: "\u03bc.json"},
		{name: "long s folds to s", in: "\u017f.json", want: "s.json"},
		{name: "greek ypogegrammeni expands", in: "\u1fbc.json", want: "\u03b1\u03b9.json"},
		{name: "cyrillic rounded ve folds to ve", in: "\u1c80.json", want: "\u0432.json"},
		{name: "cyrillic capital ve folds to ve", in: "\u0412.json", want: "\u0432.json"},
		{name: "plain ascii", in: "OUT.json", want: "out.json"},
		{name: "empty", in: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fullCaseFold(tt.in); got != tt.want {
				t.Errorf("fullCaseFold(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
	t.Run("invalid UTF-8 uses simple fold", func(t *testing.T) {
		in := string([]byte{0xff, 'A', '.', 'j'})
		if got := fullCaseFold(in); got != strings.ToLower(in) {
			t.Errorf("fullCaseFold(invalid) = %q, want %q", got, strings.ToLower(in))
		}
	})
}

func TestSimpleCaseFold(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "cyrillic rounded ve folds to ve", in: "\u1c80.json", want: "\u0432.json"},
		{name: "micro sign folds to mu", in: "\u00b5.json", want: "\u03bc.json"},
		{name: "final sigma folds to sigma", in: "\u03c2.json", want: "\u03c3.json"},
		{name: "capital sigma folds to sigma", in: "\u03a3.json", want: "\u03c3.json"},
		{name: "sharp s stays distinct from ss", in: "Stra\u00dfe.json", want: "stra\u00dfe.json"},
		{name: "ligature stays distinct from letters", in: "\ufb01.json", want: "\ufb01.json"},
		{name: "plain ascii", in: "OUT.json", want: "out.json"},
		{name: "empty", in: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := simpleCaseFold(tt.in); got != tt.want {
				t.Errorf("simpleCaseFold(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
	t.Run("invalid UTF-8 uses simple fold", func(t *testing.T) {
		in := string([]byte{0xff, 'A', '.', 'j'})
		if got := simpleCaseFold(in); got != strings.ToLower(in) {
			t.Errorf("simpleCaseFold(invalid) = %q, want %q", got, strings.ToLower(in))
		}
	})
}
