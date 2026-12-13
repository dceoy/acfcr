package validate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOutput(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	tests := []struct {
		name         string
		path         string
		kind         string
		requiredKeys []string
		wantOK       bool
		wantReason   Reason
	}{
		{
			name:       "missing file",
			path:       filepath.Join(dir, "does-not-exist.json"),
			kind:       KindJSON,
			wantOK:     false,
			wantReason: ReasonMissingOutput,
		},
		{
			name:       "directory instead of file",
			path:       dir,
			kind:       KindJSON,
			wantOK:     false,
			wantReason: ReasonMissingOutput,
		},
		{
			name:       "empty file",
			path:       write("empty.json", "   \n\t "),
			kind:       KindJSON,
			wantOK:     false,
			wantReason: ReasonMissingOutput,
		},
		{
			name:       "valid text",
			path:       write("ok.txt", "hello world\n"),
			kind:       KindText,
			wantOK:     true,
			wantReason: ReasonOK,
		},
		{
			name:       "whitespace-only text",
			path:       write("ws.txt", " \n "),
			kind:       KindText,
			wantOK:     false,
			wantReason: ReasonMissingOutput,
		},
		{
			name:       "valid json object",
			path:       write("ok.json", `{"a":1,"b":null}`),
			kind:       KindJSON,
			wantOK:     true,
			wantReason: ReasonOK,
		},
		{
			name:         "valid json with required keys including null value",
			path:         write("req.json", `{"a":null,"b":[]}`),
			kind:         KindJSON,
			requiredKeys: []string{"a", "b"},
			wantOK:       true,
			wantReason:   ReasonOK,
		},
		{
			name:       "invalid json syntax",
			path:       write("bad.json", `{"a":1`),
			kind:       KindJSON,
			wantOK:     false,
			wantReason: ReasonInvalidJSON,
		},
		{
			name:       "json with trailing garbage",
			path:       write("trailing.json", `{"a":1} extra`),
			kind:       KindJSON,
			wantOK:     false,
			wantReason: ReasonInvalidJSON,
		},
		{
			name:         "json array when required keys specified",
			path:         write("arr.json", `[1,2,3]`),
			kind:         KindJSON,
			requiredKeys: []string{"a"},
			wantOK:       false,
			wantReason:   ReasonMissingRequiredKeys,
		},
		{
			name:         "json missing required key",
			path:         write("missing_key.json", `{"a":1}`),
			kind:         KindJSON,
			requiredKeys: []string{"a", "b"},
			wantOK:       false,
			wantReason:   ReasonMissingRequiredKeys,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, reason := Output(tt.path, tt.kind, tt.requiredKeys)
			if ok != tt.wantOK || reason != tt.wantReason {
				t.Errorf("Output() = (%v, %q), want (%v, %q)", ok, reason, tt.wantOK, tt.wantReason)
			}
		})
	}

	// Cover readFile error path portably.
	validPath := write("readable.json", `{"ok":true}`)
	origReadFile := readFile
	t.Cleanup(func() { readFile = origReadFile })
	readFile = func(string) ([]byte, error) { return nil, errors.New("read boom") }
	if ok, reason := Output(validPath, KindJSON, nil); ok || reason != ReasonMissingOutput {
		t.Errorf("Output() with failing readFile = (%v, %q), want (false, missing_output)", ok, reason)
	}
}
