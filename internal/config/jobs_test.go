package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadJobsFileAndValidate(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "p1.txt")
	p2 := filepath.Join(dir, "p2.txt")
	if err := os.WriteFile(p1, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	jobsPath := filepath.Join(dir, "jobs.json")
	content := `[{"prompt_file":` + `"` + filepath.ToSlash(p1) + `"` + `,"out_file":"` + filepath.ToSlash(filepath.Join(dir, "o1.json")) + `"},` +
		`{"prompt_file":` + `"` + filepath.ToSlash(p2) + `"` + `,"out_file":"` + filepath.ToSlash(filepath.Join(dir, "o2.json")) + `"}]`
	if err := os.WriteFile(jobsPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	jobs, err := LoadJobsFile(jobsPath)
	if err != nil {
		t.Fatalf("LoadJobsFile() error = %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("len(jobs) = %d, want 2", len(jobs))
	}
	if err := ValidateJobs(jobs); err != nil {
		t.Fatalf("ValidateJobs() error = %v", err)
	}

	// Read error (missing file).
	if _, err := LoadJobsFile(filepath.Join(dir, "missing.json")); err == nil || !strings.Contains(err.Error(), "read jobs file") {
		t.Errorf("LoadJobsFile(missing) err = %v, want read jobs file error", err)
	}

	// Invalid jobs file.
	badJobs := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badJobs, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadJobsFile(badJobs); err == nil || !strings.Contains(err.Error(), "invalid jobs file") {
		t.Errorf("LoadJobsFile(bad) err = %v, want invalid jobs file error", err)
	}
}

func TestParseJobsErrors(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr string
	}{
		{name: "bad json", input: `[`, wantErr: "decode JSON"},
		{name: "unknown field", input: `[{"prompt_file":"a","out_file":"b","x":1}]`, wantErr: "decode JSON"},
		{name: "empty array", input: `[]`, wantErr: "non-empty array"},
		{name: "missing prompt_file", input: `[{"prompt_file":" ","out_file":"b"}]`, wantErr: "prompt_file is required"},
		{name: "missing out_file", input: `[{"prompt_file":"a","out_file":""}]`, wantErr: "out_file is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseJobs(strings.NewReader(tt.input))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ParseJobs() err = %v, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateJobsErrors(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "p1.txt")
	if err := os.WriteFile(p1, []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}
	out1 := filepath.Join(dir, "out.json")

	tests := []struct {
		name    string
		jobs    []Job
		wantErr string
	}{
		{
			name:    "empty slice",
			jobs:    nil,
			wantErr: "jobs must be non-empty",
		},
		{
			name:    "empty prompt_file",
			jobs:    []Job{{PromptFile: "", OutFile: out1}},
			wantErr: "prompt_file is required",
		},
		{
			name:    "empty out_file",
			jobs:    []Job{{PromptFile: p1, OutFile: ""}},
			wantErr: "out_file is required",
		},
		{
			name:    "duplicate out_file",
			jobs:    []Job{{PromptFile: p1, OutFile: out1}, {PromptFile: p1, OutFile: filepath.Join(dir, ".", "out.json")}},
			wantErr: "duplicates",
		},
		{
			name:    "missing prompt_file",
			jobs:    []Job{{PromptFile: filepath.Join(dir, "missing.txt"), OutFile: out1}},
			wantErr: "prompt_file",
		},
		{
			name:    "directory prompt_file",
			jobs:    []Job{{PromptFile: dir, OutFile: out1}},
			wantErr: "prompt_file",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateJobs(tt.jobs)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("ValidateJobs() err = %v, want substring %q", err, tt.wantErr)
			}
		})
	}

	// Cover filepathAbs error path.
	origAbs := filepathAbs
	t.Cleanup(func() { filepathAbs = origAbs })
	filepathAbs = func(string) (string, error) { return "", errors.New("abs failed") }
	if err := ValidateJobs([]Job{{PromptFile: p1, OutFile: out1}}); err == nil || !strings.Contains(err.Error(), "abs failed") {
		t.Errorf("ValidateJobs() with failing filepathAbs err = %v, want abs failed", err)
	}
}

func TestValidateJobsSymlinkedParentDuplicates(t *testing.T) {
	dir := t.TempDir()
	prompt := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(prompt, []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}
	realDir := filepath.Join(dir, "real")
	if err := os.Mkdir(realDir, 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(realDir, link); err != nil {
		t.Fatal(err)
	}

	// Output file does not exist yet; the symlinked parent aliases it.
	jobs := []Job{
		{PromptFile: prompt, OutFile: filepath.Join(realDir, "out.json")},
		{PromptFile: prompt, OutFile: filepath.Join(link, "out.json")},
	}
	if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
		t.Errorf("ValidateJobs(symlinked parent) err = %v, want duplicates error", err)
	}

	// An existing output file reached through a symlink also duplicates.
	target := filepath.Join(realDir, "target.json")
	if err := os.WriteFile(target, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	linkFile := filepath.Join(dir, "alias.json")
	if err := os.Symlink(target, linkFile); err != nil {
		t.Fatal(err)
	}
	jobs = []Job{
		{PromptFile: prompt, OutFile: target},
		{PromptFile: prompt, OutFile: linkFile},
	}
	if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
		t.Errorf("ValidateJobs(symlinked file) err = %v, want duplicates error", err)
	}
}

func TestCanonicalPathEvalSymlinksFailure(t *testing.T) {
	origEval := evalSymlinks
	t.Cleanup(func() { evalSymlinks = origEval })
	evalSymlinks = func(string) (string, error) { return "", errors.New("eval failed") }

	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "out.json")
	got, err := CanonicalPath(path)
	if err != nil {
		t.Fatalf("CanonicalPath() error = %v, want fallback to absolute path", err)
	}
	want, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("CanonicalPath() = %q, want %q", got, want)
	}
}
