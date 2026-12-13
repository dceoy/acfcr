package validate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoverFromStdout(t *testing.T) {
	tests := []struct {
		name         string
		stdout       string
		kind         string
		requiredKeys []string
		wantOK       bool
		wantContent  string
	}{
		{
			name:   "empty stdout",
			stdout: "   \n ",
			kind:   KindJSON,
			wantOK: false,
		},
		{
			name:        "text mode",
			stdout:      "plain reply text\n",
			kind:        KindText,
			wantOK:      true,
			wantContent: "plain reply text\n",
		},
		{
			name:        "direct json fast path",
			stdout:      `  {"result":"ok"}  `,
			kind:        KindJSON,
			wantOK:      true,
			wantContent: `{"result":"ok"}`,
		},
		{
			name: "fenced json block",
			stdout: "Here is the output:\n```json\n" +
				`{"status":"done","items":[]}` +
				"\n```\nThanks!",
			kind:         KindJSON,
			requiredKeys: []string{"status", "items"},
			wantOK:       true,
			wantContent:  `{"status":"done","items":[]}`,
		},
		{
			name:         "multiple fenced blocks skips one missing required keys",
			stdout:       "```\n{\"debug\":1}\n```\n```json\n{\"plan\":\"go\"}\n```",
			kind:         KindJSON,
			requiredKeys: []string{"plan"},
			wantOK:       true,
			wantContent:  `{"plan":"go"}`,
		},
		{
			name:         "prose with stray braces and balanced json",
			stdout:       `Note: {not json} and preliminary {"log":"init"} then final {"plan":"ready","score":10} done.`,
			kind:         KindJSON,
			requiredKeys: []string{"plan", "score"},
			wantOK:       true,
			wantContent:  `{"plan":"ready","score":10}`,
		},
		{
			name:        "balanced json array in prose",
			stdout:      `Items: [1, 2, 3] end`,
			kind:        KindJSON,
			wantOK:      true,
			wantContent: `[1, 2, 3]`,
		},
		{
			name:         "nested diagnostic skipped whole, payload recovered",
			stdout:       `{"debug":{"plan":"draft"}} {"plan":"final"}`,
			kind:         KindJSON,
			requiredKeys: []string{"plan"},
			wantOK:       true,
			wantContent:  `{"plan":"final"}`,
		},
		{
			name:         "nested diagnostic only is not recovered",
			stdout:       `{"debug":{"plan":"draft"}}`,
			kind:         KindJSON,
			requiredKeys: []string{"plan"},
			wantOK:       false,
		},
		{
			name:         "no valid json matching required keys",
			stdout:       `{"only":"a"} and {broken`,
			kind:         KindJSON,
			requiredKeys: []string{"missing"},
			wantOK:       false,
		},
		{
			name:   "unclosed fence and no json",
			stdout: "```json\nnot json at all",
			kind:   KindJSON,
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outPath := filepath.Join(t.TempDir(), "sub", "out.json")
			got := RecoverFromStdout([]byte(tt.stdout), outPath, tt.kind, tt.requiredKeys)
			if got != tt.wantOK {
				t.Fatalf("RecoverFromStdout() = %v, want %v", got, tt.wantOK)
			}
			if !tt.wantOK {
				if _, err := os.Stat(outPath); !os.IsNotExist(err) {
					t.Errorf("expected no output file on failed recovery, stat err = %v", err)
				}
				return
			}
			data, err := os.ReadFile(outPath) // #nosec G304 -- test temp path
			if err != nil {
				t.Fatalf("ReadFile(outPath) error = %v", err)
			}
			if string(data) != tt.wantContent {
				t.Errorf("recovered content = %q, want %q", string(data), tt.wantContent)
			}
		})
	}
}

type failingWriteCloser struct {
	writeErr error
	closeErr error
}

func (f *failingWriteCloser) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}
	return len(p), nil
}

func (f *failingWriteCloser) Close() error {
	return f.closeErr
}

func TestWriteFileAtomicErrors(t *testing.T) {
	dir := t.TempDir()

	// MkdirAll fails when a parent component is a regular file.
	regularFile := filepath.Join(dir, "file")
	if err := os.WriteFile(regularFile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(filepath.Join(regularFile, "sub", "out.json"), []byte("{}")); err == nil {
		t.Error("WriteFileAtomic() with regular file parent succeeded, want error")
	}

	// Rename fails when target is an existing non-empty directory.
	targetDir := filepath.Join(dir, "existing-dir")
	if err := os.MkdirAll(targetDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "child"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(targetDir, []byte("{}")); err == nil {
		t.Error("WriteFileAtomic() targeting non-empty dir succeeded, want error")
	}

	// writeAndClose error paths.
	if err := writeAndClose(&failingWriteCloser{writeErr: errors.New("write err")}, []byte("a")); err == nil {
		t.Error("writeAndClose() with writeErr succeeded, want error")
	}
	if err := writeAndClose(&failingWriteCloser{closeErr: errors.New("close err")}, []byte("a")); err == nil {
		t.Error("writeAndClose() with closeErr succeeded, want error")
	}

	// createTemp error path and writeAndClose error inside WriteFileAtomic.
	origCreateTemp := createTemp
	t.Cleanup(func() { createTemp = origCreateTemp })

	createTemp = func(string, string) (*os.File, error) {
		return nil, errors.New("temp fail")
	}
	if err := WriteFileAtomic(filepath.Join(dir, "out.json"), []byte("{}")); err == nil {
		t.Error("WriteFileAtomic() with failing createTemp succeeded, want error")
	}

	// Force writeAndClose to fail inside WriteFileAtomic by returning a closed *os.File.
	createTemp = func(d, pattern string) (*os.File, error) {
		f, err := os.CreateTemp(d, pattern)
		if err != nil {
			return nil, err
		}
		_ = f.Close()
		return f, nil
	}
	if err := WriteFileAtomic(filepath.Join(dir, "out2.json"), []byte("{}")); err == nil {
		t.Error("WriteFileAtomic() with closed temp file succeeded, want error")
	}
}
