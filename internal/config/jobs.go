package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// filepathAbs is injectable in tests to cover filepath.Abs failure paths.
var filepathAbs = filepath.Abs

// Job describes a single prompt-to-output unit of work.
type Job struct {
	PromptFile string `json:"prompt_file"`
	OutFile    string `json:"out_file"`
}

// LoadJobsFile reads, strictly parses, and validates a batch jobs JSON file.
func LoadJobsFile(path string) ([]Job, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- jobs file path is explicitly supplied by the user
	if err != nil {
		return nil, fmt.Errorf("read jobs file %q: %w", path, err)
	}
	jobs, err := ParseJobs(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid jobs file %q: %w", path, err)
	}
	return jobs, nil
}

// ParseJobs strictly decodes a JSON array of jobs and validates required fields.
func ParseJobs(r io.Reader) ([]Job, error) {
	var jobs []Job
	if err := decodeStrict(r, &jobs); err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return nil, errors.New("jobs must be a non-empty array")
	}
	for i, j := range jobs {
		if strings.TrimSpace(j.PromptFile) == "" {
			return nil, fmt.Errorf("jobs[%d].prompt_file is required", i)
		}
		if strings.TrimSpace(j.OutFile) == "" {
			return nil, fmt.Errorf("jobs[%d].out_file is required", i)
		}
	}
	return jobs, nil
}

// ValidateJobs verifies that all jobs have distinct resolved out_file paths and
// existing, readable, non-directory prompt_file paths.
func ValidateJobs(jobs []Job) error {
	if len(jobs) == 0 {
		return errors.New("jobs must be non-empty")
	}
	seenOut := make(map[string]int, len(jobs))
	for i, j := range jobs {
		if strings.TrimSpace(j.PromptFile) == "" {
			return fmt.Errorf("jobs[%d].prompt_file is required", i)
		}
		if strings.TrimSpace(j.OutFile) == "" {
			return fmt.Errorf("jobs[%d].out_file is required", i)
		}
		absOut, err := filepathAbs(j.OutFile)
		if err != nil {
			return fmt.Errorf("jobs[%d].out_file %q: %w", i, j.OutFile, err)
		}
		if prev, dup := seenOut[absOut]; dup {
			return fmt.Errorf("jobs[%d].out_file %q duplicates jobs[%d].out_file", i, j.OutFile, prev)
		}
		seenOut[absOut] = i

		if err := checkReadableFile(j.PromptFile); err != nil {
			return fmt.Errorf("jobs[%d].prompt_file %q: %w", i, j.PromptFile, err)
		}
	}
	return nil
}

func checkReadableFile(path string) error {
	f, err := os.Open(path) // #nosec G304 -- prompt file path is explicitly supplied by the user
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var buf [1]byte
	if _, err := f.Read(buf[:]); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}
