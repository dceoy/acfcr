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
		wantReason   Reason
	}{
		{
			name:       "missing file",
			path:       filepath.Join(dir, "does-not-exist.json"),
			kind:       KindJSON,
			wantReason: ReasonMissingOutput,
		},
		{
			name:       "directory instead of file",
			path:       dir,
			kind:       KindJSON,
			wantReason: ReasonMissingOutput,
		},
		{
			name:       "empty file",
			path:       write("empty.json", "   \n\t "),
			kind:       KindJSON,
			wantReason: ReasonMissingOutput,
		},
		{
			name:       "valid text",
			path:       write("ok.txt", "hello world\n"),
			kind:       KindText,
			wantReason: ReasonOK,
		},
		{
			name:       "whitespace-only text",
			path:       write("ws.txt", " \n "),
			kind:       KindText,
			wantReason: ReasonMissingOutput,
		},
		{
			name:       "valid json object",
			path:       write("ok.json", `{"a":1,"b":null}`),
			kind:       KindJSON,
			wantReason: ReasonOK,
		},
		{
			name:         "valid json with required keys including null value",
			path:         write("req.json", `{"a":null,"b":[]}`),
			kind:         KindJSON,
			requiredKeys: []string{"a", "b"},
			wantReason:   ReasonOK,
		},
		{
			name:       "invalid json syntax",
			path:       write("bad.json", `{"a":1`),
			kind:       KindJSON,
			wantReason: ReasonInvalidJSON,
		},
		{
			name:       "json with trailing garbage",
			path:       write("trailing.json", `{"a":1} extra`),
			kind:       KindJSON,
			wantReason: ReasonInvalidJSON,
		},
		{
			name:         "json array when required keys specified",
			path:         write("arr.json", `[1,2,3]`),
			kind:         KindJSON,
			requiredKeys: []string{"a"},
			wantReason:   ReasonMissingRequiredKeys,
		},
		{
			name:         "json missing required key",
			path:         write("missing_key.json", `{"a":1}`),
			kind:         KindJSON,
			requiredKeys: []string{"a", "b"},
			wantReason:   ReasonMissingRequiredKeys,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if reason := Output(tt.path, tt.kind, tt.requiredKeys); reason != tt.wantReason {
				t.Errorf("Output() = %q, want %q", reason, tt.wantReason)
			}
		})
	}

	// Cover readFile error path portably.
	validPath := write("readable.json", `{"ok":true}`)
	origReadFile := readFile
	t.Cleanup(func() { readFile = origReadFile })
	readFile = func(string) ([]byte, error) { return nil, errors.New("read boom") }
	if reason := Output(validPath, KindJSON, nil); reason != ReasonMissingOutput {
		t.Errorf("Output() with failing readFile = %q, want missing_output", reason)
	}
}
