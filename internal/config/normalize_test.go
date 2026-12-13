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
		{name: "cherokee capital a folds to itself", in: "\u13a0.json", want: "\u13a0.json"},
		{name: "cherokee small a folds to capital a", in: "\uab70.json", want: "\u13a0.json"},
		{name: "cherokee capital ye folds to itself", in: "\u13f0.json", want: "\u13f0.json"},
		{name: "cherokee small ye folds to capital ye", in: "\u13f8.json", want: "\u13f0.json"},
		{name: "deseret capital folds to small", in: "\U00010400.json", want: "\U00010428.json"},
		{name: "deseret small folds to itself", in: "\U00010428.json", want: "\U00010428.json"},
		{name: "osage capital folds to small", in: "\U000104b0.json", want: "\U000104d8.json"},
		{name: "osage small folds to itself", in: "\U000104d8.json", want: "\U000104d8.json"},
		{name: "warang citi capital folds to small", in: "\U000118a0.json", want: "\U000118c0.json"},
		{name: "warang citi small folds to itself", in: "\U000118c0.json", want: "\U000118c0.json"},
		{name: "old hungarian capital folds to small", in: "\U00010c80.json", want: "\U00010cc0.json"},
		{name: "medefaidrin capital folds to small", in: "\U00016e40.json", want: "\U00016e60.json"},
		{name: "vithkuqi capital folds to small", in: "\U00010570.json", want: "\U00010597.json"},
		{name: "vithkuqi titlecase digraph folds to small", in: "\U0001057c.json", want: "\U000105a3.json"},
		{name: "garay capital folds to small", in: "\U00010d50.json", want: "\U00010d70.json"},
		{name: "garay small folds to itself", in: "\U00010d70.json", want: "\U00010d70.json"},
		{name: "cyrillic capital tje folds to small", in: "\u1c89.json", want: "\u1c8a.json"},
		{name: "latin capital rams horn folds to small", in: "\ua7cb.json", want: "\u0264.json"},
		{name: "kelvin sign folds to k", in: "\u212a.json", want: "k.json"},
		{name: "unmapped cjk folds to itself", in: "\u4e2d.json", want: "\u4e2d.json"},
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
		{name: "cherokee capital a folds to itself", in: "\u13a0.json", want: "\u13a0.json"},
		{name: "cherokee small a folds to capital a", in: "\uab70.json", want: "\u13a0.json"},
		{name: "dotted capital i folds to itself", in: "\u0130.json", want: "\u0130.json"},
		{name: "deseret capital folds to small", in: "\U00010400.json", want: "\U00010428.json"},
		{name: "osage capital folds to small", in: "\U000104b0.json", want: "\U000104d8.json"},
		{name: "warang citi capital folds to small", in: "\U000118a0.json", want: "\U000118c0.json"},
		{name: "old hungarian capital folds to small", in: "\U00010c80.json", want: "\U00010cc0.json"},
		{name: "medefaidrin capital folds to small", in: "\U00016e40.json", want: "\U00016e60.json"},
		{name: "vithkuqi capital folds to small", in: "\U00010570.json", want: "\U00010597.json"},
		{name: "garay capital folds to small", in: "\U00010d50.json", want: "\U00010d70.json"},
		{name: "cyrillic capital tje folds to small", in: "\u1c89.json", want: "\u1c8a.json"},
		{name: "latin capital rams horn folds to small", in: "\ua7cb.json", want: "\u0264.json"},
		{name: "unmapped cjk folds to itself", in: "\u4e2d.json", want: "\u4e2d.json"},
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
