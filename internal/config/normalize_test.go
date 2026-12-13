package config

import "testing"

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
		{name: "compatibility ligature kept", in: "\ufb01.json", want: "\ufb01.json"},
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
